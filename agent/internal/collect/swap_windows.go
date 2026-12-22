package collect

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// swap reads the page files' size and use. The usual way, through performance
// counters, costs more than everything else the agent collects here.
func swap(context.Context) (total, used uint64, err error) {
	buf := make([]byte, 4<<10)
	for {
		var n uint32
		err := windows.NtQuerySystemInformation(windows.SystemPageFileInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)), &n) //nolint:gosec // small
		if errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) && len(buf) < 1<<20 {
			buf = make([]byte, len(buf)*4)
			continue
		}
		if err != nil {
			return 0, 0, err
		}
		total, used = pageFiles(buf[:min(int(n), len(buf))])
		page := uint64(os.Getpagesize()) //nolint:gosec // positive
		return total * page, used * page, nil
	}
}

// pageFiles adds up SYSTEM_PAGEFILE_INFORMATION entries, in pages. Each starts
// with the offset of the next, its size and how much of it is used.
func pageFiles(b []byte) (total, used uint64) {
	for len(b) >= 12 {
		next := binary.LittleEndian.Uint32(b)
		total += uint64(binary.LittleEndian.Uint32(b[4:]))
		used += uint64(binary.LittleEndian.Uint32(b[8:]))
		if next == 0 || uint64(next) > uint64(len(b)) {
			break
		}
		b = b[next:]
	}
	return total, used
}
