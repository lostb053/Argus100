package collect

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func names(list []Option) string {
	var out []string
	for _, o := range list {
		n := o.Name
		if o.Fits {
			n += "*"
		}
		if o.Runs {
			n += "+"
		}
		out = append(out, n)
	}
	return strings.Join(out, " ")
}

func TestLinuxOptions(t *testing.T) {
	const out = `@@services
jellyfin.service loaded active running Jellyfin Media Server
ssh.service loaded active running OpenBSD Secure Shell server
gone.service not-found inactive dead gone.service
backup.service loaded inactive dead Backs up Jellyfin
@@files
jellyfin.service enabled enabled
getty@.service enabled enabled
jellyfin-old.service disabled enabled
@@own
notes.service loaded active running Notes
@@containers
{"ID":"1","Names":"db","Image":"postgres","State":"running","Status":"Up"}
{"ID":"2","Names":"films-jellyfin-1","Image":"x/jellyfin","State":"exited","Status":"Exited"}
@@logs
100.5 /var/log/jellyfin/log_20260101.log
200.5 /var/log/jellyfin/log_20260102.log
99.5 /var/log/jellyfin.log
@@end`
	o, err := parseLinuxOptions(out, []string{"Jellyfin", "jellyfin"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(o.Services), "jellyfin.service*+ jellyfin-old.service* backup.service* notes.service+ ssh.service+"; got != want {
		t.Errorf("services\n%s\n%s", got, want)
	}
	if got, want := names(o.Containers), "films-jellyfin-1* db+"; got != want {
		t.Errorf("containers\n%s\n%s", got, want)
	}
	if !slices.Equal(o.Logs, []string{"/var/log/jellyfin.log", "/var/log/jellyfin"}) {
		t.Errorf("logs %q", o.Logs)
	}
	if i := slices.IndexFunc(o.Services, func(s Option) bool { return s.Name == "notes.service" }); !o.Services[i].Own {
		t.Error("the user's own service is not marked")
	}
}

func TestLinuxControlScripts(t *testing.T) {
	docker, system, own := Way{Kind: UnitDocker, Name: "films"}, Way{Kind: UnitSystemd, Name: "films.service"}, Way{Kind: UnitSystemd, Name: "films.service", Own: true}
	for _, c := range []struct {
		w          Way
		what, want string
	}{
		{docker, DoStop, "docker stop 'films'"}, {docker, DoStart, "docker start 'films'"},
		{system, DoStart, "$sudo systemctl restart 'films.service'"}, {system, DoStop, "$sudo systemctl stop 'films.service'"},
		{own, DoStart, "systemctl --user start 'films.service'"},
	} {
		if got, err := linuxControlScript(c.w, c.what); err != nil || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, %v", c.want, got, err)
		}
	}
	for _, w := range []Way{{Kind: UnitDocker, Name: "a; b"}, {Kind: UnitDocker, Name: "-f"}, {Kind: WayProgram, Name: "a"}} {
		_, err := linuxControlScript(w, DoStop)
		_, err2 := linuxRunsScript(w)
		_, err3 := linuxLogScript(Log{Kind: w.Kind, Name: w.Name})
		if err == nil || err2 == nil || err3 == nil {
			t.Errorf("%+v was accepted", w)
		}
	}
	if _, err := linuxControlScript(docker, "rm"); err == nil {
		t.Error("anything can be done")
	}
	if _, err := linuxLogScript(Log{Path: "relative"}); !errors.Is(err, ErrNoLog) {
		t.Errorf("got %v", err)
	}
}

func TestRuns(t *testing.T) {
	for out, want := range map[string]bool{"true\n": true, "false\n": false, "ActiveState=active\n": true, "ActiveState=failed": false} {
		if got, err := parseRuns(out); err != nil || got != want {
			t.Errorf("%q: %v, %v", out, got, err)
		}
	}
	if _, err := parseRuns("Error: No such object: films"); err == nil || !strings.Contains(err.Error(), "No such object") {
		t.Errorf("got %v", err)
	}
}

func TestReadable(t *testing.T) {
	if got := readable("\uFEFF\x1b[31mred\x1b[0m\r\n\ta\x00b \xff\n\n"); got != "red\n\tab \uFFFD" {
		t.Errorf("%q", got)
	}
	long := strings.Repeat("0123456789\n", logBytes/11+10)
	if got := readable(long); len(got) > logBytes || !strings.HasPrefix(got, "0123456789\n") {
		t.Errorf("%d bytes, starting with %q", len(got), got[:12])
	}
}

func TestUpdates(t *testing.T) {
	for program, want := range map[string]bool{"Films.exe": true, "Music.exe": false, "Film.exe": false} {
		if got := updates([]string{"Films.Update.exe", "Musicupdater", "x.exe"}[:1], program); got != want {
			t.Errorf("%s: %v", program, got)
		}
	}
}

// logs makes a folder with logs of different age, and returns it.
func logs(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, age := range map[string]time.Duration{"logs/app.log": time.Hour, "logs/app.1.log": time.Minute, "logs/note.md": 0, "day/logs/2026-01-01.txt": time.Hour, "day/logs/2026-01-02.txt": time.Minute, "readme.txt": 0} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		at := time.Now().Add(-age)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, []byte("in "+name), 0o600), os.Chtimes(p, at, at)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func run(t *testing.T, script string) (string, error) {
	t.Helper()
	b, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", script).Output() //nolint:gosec // the script under test
	return string(b), err
}

func TestLogFiles(t *testing.T) {
	dir := logs(t)
	l := &Local{}
	for path, want := range map[string]string{
		"logs/app.log": "in logs/app.log", "logs": "in logs/app.1.log", "logs/app*": "in logs/app.1.log", "day/logs": "in day/logs/2026-01-02.txt",
		"nothing": "", "logs/none*": "",
	} {
		got, err := l.Log(t.Context(), Log{Path: filepath.Join(dir, filepath.FromSlash(path))})
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q, %v", path, got, err)
		}
		if runtime.GOOS != "linux" {
			continue
		}
		// The same over SSH.
		if got, err := parseLog(run(t, linuxFileScript(filepath.Join(dir, path)))); got != want || (err == nil) != (want != "") {
			t.Errorf("script for %s: %q, %v", path, got, err)
		}
	}
	day := filepath.Join(dir, "day")
	folders := []string{dir, day, filepath.Join(dir, "logs", "app.log"), filepath.Join(dir, "none")}
	want := map[string][]string{dir: {filepath.Join(dir, "logs", "app.log")}, day: {filepath.Join(day, "logs")}, folders[2]: {folders[2]}}
	check := func(got map[string][]string, err error) {
		t.Helper()
		if err != nil || len(got) != len(want) {
			t.Fatalf("got %v, %v", got, err)
		}
		for f, w := range want {
			if !slices.Equal(got[f], w) {
				t.Errorf("in %s: %q, want %q", f, got[f], w)
			}
		}
	}
	check(l.LogsIn(t.Context(), folders))
	if runtime.GOOS == "linux" {
		out, err := run(t, linuxLogsInScript(folders))
		if err != nil {
			t.Fatal(err)
		}
		check(parseLogsIn(out, folders))
	}
}

func TestRead(t *testing.T) {
	dir := logs(t)
	long := filepath.Join(dir, "long")
	if err := os.WriteFile(long, make([]byte, maxText+1), 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]error{filepath.Join(dir, "readme.txt"): nil, dir: errNoFile, filepath.Join(dir, "none"): errNoFile, long: errLongFile} {
		if b, err := (&Local{}).Read(t.Context(), path); !errors.Is(err, want) || err == nil && string(b) != "in readme.txt" {
			t.Errorf("%s: %q, %v", path, b, err)
		}
		if runtime.GOOS != "linux" {
			continue
		}
		out, err := run(t, linuxReadScript(path))
		if err != nil {
			t.Fatal(err)
		}
		if b, err := parseRead(out); !errors.Is(err, want) || err == nil && string(b) != "in readme.txt" {
			t.Errorf("script for %s: %q, %v", path, b, err)
		}
	}
}

func TestComposes(t *testing.T) {
	got := parseComposes("a=b,com.docker.compose.project.config_files=/opt/b.yaml,c=d\n\ncom.docker.compose.project.config_files=C:\\a.yaml\nx=y,com.docker.compose.project.config_files=/opt/b.yaml\n")
	if !slices.Equal(got, []string{"/opt/b.yaml", `C:\a.yaml`}) {
		t.Errorf("got %q", got)
	}
}

func TestNoJournal(t *testing.T) {
	const hint = "Hint: You are currently not seeing messages from other users and the system.\n      Users in groups 'adm' and 'systemd-journal' can see all messages.\n-- No entries --\n"
	text, err := parseLog(hint, nil)
	if _, err = journalHelp(text, err, "argus", "wait"); !errors.Is(err, errNoJournal) || !strings.HasSuffix(err.Error(), "\n\nsudo usermod -aG systemd-journal 'argus'") {
		t.Errorf("got %v", err)
	}
	if _, err := journalHelp("", ErrNoLog, "argus", "wait"); !errors.Is(err, ErrNoLog) || strings.Contains(err.Error(), "usermod") {
		t.Errorf("got %v", err)
	}
	if got, err := parseLog("12:00 the program said: "+hint, nil); err != nil || got == "" {
		t.Errorf("got %q, %v", got, err)
	}
}
