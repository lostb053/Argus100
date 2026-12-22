package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// Windows lets only administrators open most USB drives. The agent does not run
// as one: a scheduled task runs a copy of it that does nothing but WriteDrives,
// and the agent reads the file that leaves behind. See package drivereader.

// maxReportAge is a little over two missed runs of the drive reader.
const maxReportAge = 70 * time.Minute

const needsAdminHint = errNeedsAdmin + ": allow it under Settings, External drives"

type driveReport struct {
	At     time.Time `json:"at"`
	Drives []Drive   `json:"drives"`
	Error  string    `json:"error,omitempty"`
}

func programFiles() (string, error) {
	// Not from the environment: what is found there runs with every right.
	return windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
}

// DriveReaderDir holds the drive reader and its report. Everyone can read
// Program Files, and only administrators can write to it.
func DriveReaderDir() (string, error) {
	pf, err := programFiles()
	return filepath.Join(pf, "argus-agent-drives"), err
}

// DriveReportFile is what WriteDrives leaves for the agent.
func DriveReportFile() (string, error) {
	dir, err := DriveReaderDir()
	return filepath.Join(dir, "drives.json"), err
}

// WriteDrives reads every drive and saves the result. It is all that ever runs
// with administrator rights, and only starts the smartctl in Program Files.
func WriteDrives(ctx context.Context) error {
	pf, err := programFiles()
	if err != nil {
		return err
	}
	path, err := DriveReportFile()
	if err != nil {
		return err
	}
	r := driveReport{}
	exe := filepath.Join(pf, "smartmontools", "bin", "smartctl.exe")
	if _, err := os.Stat(exe); err != nil {
		r.Error = ErrNoSmartctl.Error()
	} else if r.Drives, err = readWith(ctx, exe); err != nil {
		r.Error = err.Error()
	}
	r.At = time.Now()
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", b, 0o644); err != nil { //nolint:gosec // the agent, a normal user, reads it
		return err
	}
	return os.Rename(path+".new", path)
}

func readReport(path string, now time.Time) ([]Drive, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a fixed file in Program Files
	if err != nil {
		return nil, err
	}
	var r driveReport
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("drive reader: %w", err)
	}
	if r.Error != "" {
		return nil, errors.New("drive reader: " + r.Error)
	}
	if now.Sub(r.At) > maxReportAge {
		return nil, fmt.Errorf("drive reader: has not run since %s", r.At.Format("2 Jan 15:04"))
	}
	return r.Drives, nil
}

// fillFromReport replaces the drives this user may not open with what the
// drive reader found.
func fillFromReport(drives []Drive, path string, now time.Time) {
	var report []Drive
	var err error
	read := false
	for i := range drives {
		if drives[i].Error != errNeedsAdmin {
			continue
		}
		if !read {
			report, err = readReport(path, now)
			read = true
		}
		switch {
		case errors.Is(err, os.ErrNotExist):
			drives[i].Error = needsAdminHint
		case err != nil:
			drives[i].Error = err.Error()
		default:
			drives[i].Error = "plugged in after the drive reader last ran; it runs every half hour"
			for _, r := range report {
				if r.Device == drives[i].Device {
					drives[i] = r
				}
			}
		}
	}
}
