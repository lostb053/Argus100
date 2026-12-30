//go:build !windows

package config

import (
	"io/fs"
	"os"
	"syscall"
)

// likeOld gives a new file the owner and the mode of the old one.
func likeOld(f *os.File, old fs.FileInfo) error {
	if st, ok := old.Sys().(*syscall.Stat_t); ok {
		if err := f.Chown(int(st.Uid), int(st.Gid)); err != nil {
			return err
		}
	}
	return f.Chmod(old.Mode().Perm())
}
