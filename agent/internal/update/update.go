// Package update replaces the running program with a newer release.
//
// Nothing is looked up or downloaded unless someone asks for it.
package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed" // for the release key
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Variables so that a test build can use another server (-ldflags -X).
var (
	latestURL   = "https://api.github.com/repos/lostb053/Argus100/releases/latest"
	releasesURL = "https://api.github.com/repos/lostb053/Argus100/releases?per_page=50"
	downloadURL = "https://github.com/lostb053/Argus100/releases/download"
)

// releaseKey is the public half of the key that GitHub Actions signs the
// checksums of a release with. Whoever can only change the files of a release
// can't make an update of them. See docs/releasing.md.
//
//go:embed release.pub
var releaseKey []byte

const (
	sigFile    = sumsFile + ".sig"
	sumsFile   = "SHA256SUMS.txt"
	maxProgram = 200 << 20
)

// ErrCurrent means there is nothing newer.
var ErrCurrent = errors.New("this is already the latest version")

// Release is the latest release, compared with the running program.
type Release struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Newer   bool   `json:"newer"`
	Page    string `json:"page"`
	// Command is what to run instead when the agent may not replace its own
	// program, as on Linux, where only root can.
	Command string `json:"command,omitempty"`
}

// Updater knows which build this is.
type Updater struct {
	Version string
	// Asset is this build's file name in a release. Empty for a build that was
	// not made for one, which then can't update itself.
	Asset string
	// Built is when a build without a version number was made. Only releases
	// published later are newer than it.
	Built time.Time

	key                         []byte // PEM
	exe                         string
	latest, releases, downloads string
	client                      *http.Client
}

// New returns an updater for the running program.
func New(version, asset string) (*Updater, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return nil, err
	}
	return &Updater{Version: version, Asset: asset, key: releaseKey, exe: exe, latest: latestURL, releases: releasesURL, downloads: downloadURL, client: &http.Client{}}, nil
}

// CleanUp deletes the program an earlier update left behind: Windows does not
// allow that while it still runs.
func (u *Updater) CleanUp() { _ = os.Remove(u.exe + ".old") }

var semver = regexp.MustCompile(`^v?(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)

// newer reports whether latest comes after current.
func newer(current, latest string) bool {
	l := semver.FindStringSubmatch(latest)
	if l == nil {
		return false
	}
	c := semver.FindStringSubmatch(current)
	if c == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		a, _ := strconv.Atoi(c[i])
		b, _ := strconv.Atoi(l[i])
		if a != b {
			return b > a
		}
	}
	return false
}

// newer reports whether a release comes after this build.
func (u *Updater) newer(tag string, published time.Time) bool {
	if !semver.MatchString(u.Version) {
		return published.After(u.Built)
	}
	return newer(u.Version, tag)
}

// Check asks GitHub for the latest release.
func (u *Updater) Check(ctx context.Context) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	body, err := u.get(ctx, u.latest, 4<<20)
	if err != nil {
		return Release{}, fmt.Errorf("looking for the latest release: %w", err)
	}
	var in struct {
		Tag  string `json:"tag_name"`
		Page string `json:"html_url"`
		// Zero if missing.
		Published time.Time `json:"published_at"`
	}
	if err := json.Unmarshal(body, &in); err != nil || !semver.MatchString(in.Tag) {
		return Release{}, errors.New("the latest release has no version number")
	}
	r := Release{Current: u.Version, Latest: strings.TrimPrefix(in.Tag, "v"), Newer: u.newer(in.Tag, in.Published), Page: in.Page}
	if u.Asset == "" || !strings.HasPrefix(r.Page, "https://github.com/") {
		r.Page = "https://github.com/lostb053/Argus100/releases/latest"
	}
	if r.Newer && u.Asset != "" && !u.writable() {
		r.Command = "sudo " + u.exe + " -update"
	}
	return r, nil
}

// writable reports whether this process may put a new program beside its own.
func (u *Updater) writable() bool {
	f, err := os.CreateTemp(filepath.Dir(u.exe), ".argus-agent-*")
	if err != nil {
		return false
	}
	_ = f.Close()
	return os.Remove(f.Name()) == nil
}

// Apply downloads the latest release, checks it and puts it in place of this
// program. The caller then restarts. It returns the new version.
func (u *Updater) Apply(ctx context.Context) (string, error) {
	r, err := u.Check(ctx)
	switch {
	case err != nil:
		return "", err
	case !r.Newer:
		return "", ErrCurrent
	case u.Asset == "":
		return "", errors.New("this build was not made for a release; download the new one instead")
	case r.Command != "":
		return "", errors.New("the agent may not replace its own program; run: " + r.Command)
	}
	base := u.downloads + "/v" + r.Latest + "/"
	sums, err := u.get(ctx, base+sumsFile, 1<<20)
	if err != nil {
		return "", fmt.Errorf("downloading the checksums: %w", err)
	}
	sig, err := u.get(ctx, base+sigFile, 1<<10)
	if err != nil {
		return "", fmt.Errorf("downloading the signature: %w", err)
	}
	if err := signed(u.key, sums, sig); err != nil {
		return "", err
	}
	want, err := sumOf(sums, u.Asset)
	if err != nil {
		return "", err
	}
	program, err := u.get(ctx, base+u.Asset, maxProgram)
	if err != nil {
		return "", fmt.Errorf("downloading the update: %w", err)
	}
	if got := sha256.Sum256(program); !bytes.Equal(got[:], want) {
		return "", errors.New("the download is damaged: its checksum is wrong")
	}
	// Named .exe as well, or Windows won't start it for the check.
	fresh := strings.TrimSuffix(u.exe, ".exe") + ".new" + filepath.Ext(u.exe)
	if err := os.WriteFile(fresh, program, 0o755); err != nil { //nolint:gosec // a program has to be executable
		return "", err
	}
	if err := runs(ctx, fresh, r.Latest); err != nil {
		_ = os.Remove(fresh)
		return "", err
	}
	if err := u.swap(fresh); err != nil {
		_ = os.Remove(fresh)
		return "", err
	}
	return r.Latest, nil
}

// swap keeps the old program until the next start. A running program can't be
// overwritten or deleted on Windows, but it can be renamed.
func (u *Updater) swap(fresh string) error {
	old := u.exe + ".old"
	_ = os.Remove(old)
	if err := os.Rename(u.exe, old); err != nil {
		return err
	}
	if err := os.Rename(fresh, u.exe); err != nil {
		return errors.Join(err, os.Rename(old, u.exe))
	}
	return nil
}

// signed makes sure that sums are what was signed with the release key.
func signed(key, sums, sig []byte) error {
	block, _ := pem.Decode(key)
	if block == nil {
		return errors.New("this build doesn't know the key that releases are signed with, so it can't check the update")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return fmt.Errorf("the key that releases are signed with: %w", err)
	}
	if k, ok := parsed.(ed25519.PublicKey); !ok || !ed25519.Verify(k, sums, sig) {
		return errors.New("the release is not signed by Argus, so it was not installed")
	}
	return nil
}

// runs makes sure the program starts here before the old one goes, and that it
// is the version it should be: an old release is signed as well.
func runs(ctx context.Context, program, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, program, "-version").Output() //nolint:gosec // the release just checked
	if err != nil {
		return fmt.Errorf("the update does not start on this computer: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != version {
		return fmt.Errorf("the update says that it is version %s, not %s", got, version)
	}
	return nil
}

// sumOf finds name in the output of sha256sum.
func sumOf(sums []byte, name string) ([]byte, error) {
	for line := range strings.Lines(string(sums)) {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			if b, err := hex.DecodeString(f[0]); err == nil && len(b) == sha256.Size {
				return b, nil
			}
		}
	}
	return nil, errors.New("the release has no checksum for " + name)
}

func (u *Updater) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "argus-agent")
	res, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusNotFound {
		return nil, errors.New("there is no release yet, or it lacks this file")
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("the file is larger than expected")
	}
	return b, err
}
