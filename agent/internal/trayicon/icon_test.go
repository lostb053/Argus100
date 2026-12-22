package trayicon

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"

	"github.com/lostb053/Argus100/agent/internal/health"
)

func TestICOStructure(t *testing.T) {
	ico := ForLevel(health.OK)
	if len(ico) < 22 {
		t.Fatalf("too short: %d bytes", len(ico))
	}
	if typ, count := binary.LittleEndian.Uint16(ico[2:]), binary.LittleEndian.Uint16(ico[4:]); typ != 1 || count != 1 {
		t.Fatalf("type %d count %d", typ, count)
	}
	size := binary.LittleEndian.Uint32(ico[14:])
	offset := binary.LittleEndian.Uint32(ico[18:])
	if offset != 22 || int(offset+size) != len(ico) {
		t.Fatalf("offset %d size %d total %d", offset, size, len(ico))
	}
	img, err := png.Decode(bytes.NewReader(ico[offset:]))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 32 || b.Dy() != 32 {
		t.Fatalf("bounds %v", b)
	}
}

func TestLevelsDiffer(t *testing.T) {
	ok, warn, down := ForLevel(health.OK), ForLevel(health.Warn), ForLevel(health.Down)
	if bytes.Equal(ok, warn) || bytes.Equal(warn, down) {
		t.Fatal("levels share an icon")
	}
	if !bytes.Equal(ForLevel(health.Crit), down) {
		t.Fatal("crit and down should both be red")
	}
}
