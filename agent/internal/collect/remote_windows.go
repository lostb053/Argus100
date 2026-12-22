package collect

import "golang.org/x/sys/windows"

// isRemoteDrive reports whether a drive letter is a mapped network share, such
// as a Samba share of another host, which that host reports itself.
func isRemoteDrive(mount string) bool {
	p, err := windows.UTF16PtrFromString(mount + `\`)
	if err != nil {
		return false
	}
	return windows.GetDriveType(p) == windows.DRIVE_REMOTE
}
