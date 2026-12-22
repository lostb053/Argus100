//go:build !windows

package window

import "errors"

func browse(string) error { return errors.New("only on Windows") }
