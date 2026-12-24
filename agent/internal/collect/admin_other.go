//go:build !windows

package collect

import (
	"context"
	"errors"
)

// AsAdmin always fails outside Windows.
func AsAdmin(context.Context, []string) error { return errors.New("only on Windows") }
