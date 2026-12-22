//go:build !windows

package collect

import (
	"context"

	"github.com/shirou/gopsutil/v4/mem"
)

func swap(ctx context.Context) (total, used uint64, err error) {
	s, err := mem.SwapMemoryWithContext(ctx)
	if err != nil {
		return 0, 0, err
	}
	return s.Total, s.Used, nil
}
