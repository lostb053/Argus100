package collect

import (
	"context"
	"os/exec"
)

// ReadDrives implements DriveReader.
func (*Local) ReadDrives(ctx context.Context) ([]Drive, error) {
	out, err := exec.CommandContext(ctx, "/bin/sh", "-c", linuxSmartScript).Output()
	if err != nil {
		return nil, err
	}
	return parseSmartOutput(string(out))
}
