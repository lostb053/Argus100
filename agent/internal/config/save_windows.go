package config

import (
	"io/fs"
	"os"
)

// likeOld has nothing to do: a new file takes its rights from the folder.
func likeOld(*os.File, fs.FileInfo) error { return nil }
