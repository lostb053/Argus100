//go:build !windows

package collect

// isRemoteDrive is Windows only; on Linux network filesystems are already left
// out because they are not physical partitions.
func isRemoteDrive(string) bool { return false }
