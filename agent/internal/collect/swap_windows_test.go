package collect

import (
	"encoding/binary"
	"testing"
)

func TestPageFiles(t *testing.T) {
	b := make([]byte, 64)
	put := func(at int, v ...uint32) {
		for i, x := range v {
			binary.LittleEndian.PutUint32(b[at+4*i:], x)
		}
	}
	put(0, 32, 1000, 10)
	put(32, 0, 500, 5)
	if total, used := pageFiles(b); total != 1500 || used != 15 {
		t.Errorf("two page files: %d, %d", total, used)
	}
	put(0, 4000, 1000, 10) // points outside
	if total, used := pageFiles(b); total != 1000 || used != 10 {
		t.Errorf("a bad offset: %d, %d", total, used)
	}
	if total, used := pageFiles(nil); total != 0 || used != 0 {
		t.Errorf("none: %d, %d", total, used)
	}
}

func TestSwap(t *testing.T) {
	total, used, err := swap(t.Context())
	if err != nil || used > total {
		t.Fatalf("total %d, used %d: %v", total, used, err)
	}
	t.Logf("%d of %d MB", used>>20, total>>20)
}
