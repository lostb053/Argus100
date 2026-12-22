package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func findSmartctl() (string, error) {
	p := filepath.Join(os.Getenv("ProgramFiles"), "smartmontools", "bin", "smartctl.exe")
	if _, err := os.Stat(p); err == nil { //nolint:gosec // the standard install folder
		return p, nil
	}
	if p, err := exec.LookPath("smartctl.exe"); err == nil {
		return p, nil
	}
	return "", ErrNoSmartctl
}

// smartctl runs it without a console window. Its exit status only repeats what
// the JSON says, so just a failure to run it is an error.
func smartctl(ctx context.Context, exe string, args ...string) ([]byte, error) {
	out, err := hidden(ctx, exe, args...).Output()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || ctx.Err() != nil) {
		return nil, fmt.Errorf("smartctl: %w", err)
	}
	return out, nil
}

// ReadDrives implements DriveReader. Internal drives can be read without
// administrator rights. Most USB drives cannot, and come from the drive reader.
func (*Local) ReadDrives(ctx context.Context) ([]Drive, error) {
	exe, err := findSmartctl()
	if err != nil {
		return nil, err
	}
	drives, err := readWith(ctx, exe)
	if err != nil {
		return nil, err
	}
	if path, err := DriveReportFile(); err == nil {
		fillFromReport(drives, path, time.Now())
	}
	return drives, nil
}

// readWith asks smartctl for every drive it finds.
func readWith(ctx context.Context, exe string) ([]Drive, error) {
	out, err := smartctl(ctx, exe, "--scan", "-j")
	if err != nil {
		return nil, err
	}
	var scan struct {
		Devices []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(out, &scan); err != nil {
		return nil, fmt.Errorf("smartctl --scan: %w", err)
	}
	drives := make([]Drive, 0, len(scan.Devices))
	for _, dev := range scan.Devices {
		out, err := smartctl(ctx, exe, append(strings.Fields(smartArgs), "-d", dev.Type, dev.Name)...)
		if err != nil {
			return nil, err
		}
		drives = append(drives, parseSmart(strings.TrimPrefix(dev.Name, "/dev/"), out))
	}
	return drives, nil
}
