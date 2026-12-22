// Package trayicon makes the tray icon for each health level as .ico bytes:
// Argus's feather with a status dot. It has no OS dependencies and is tested on
// every platform; only the tray that uses it is Windows specific.
package trayicon

//go:generate go run ./gen
//go:generate go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico ../../cmd/argus-agent/argus-agent.ico -o ../../cmd/argus-agent/rsrc_windows_amd64.syso

import (
	"bytes"
	_ "embed" // the feather
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	"github.com/lostb053/Argus100/agent/internal/health"
)

// Colours from Argus's palette.
var (
	seaGreen = color.RGBA{0x2e, 0xc4, 0xa0, 0xff}
	amber    = color.RGBA{0xf5, 0xb8, 0x41, 0xff}
	red      = color.RGBA{0xf2, 0x54, 0x5b, 0xff}
	slate    = color.RGBA{0x5c, 0x6d, 0x79, 0xff}
)

// feather is the mark from web/static/icon.svg without its background, 32x32.
//
//go:embed feather.png
var feather []byte

// ForLevel returns the icon for a health level.
func ForLevel(l health.Level) []byte {
	switch l {
	case health.OK:
		return ICO(seaGreen)
	case health.Warn:
		return ICO(amber)
	case health.Crit, health.Down:
		return ICO(red)
	default:
		return ICO(slate)
	}
}

const size = 32

// ICO puts a status-coloured dot on the feather's lower right corner and wraps
// it as a single-image .ico holding a PNG, which Windows supports since Vista.
func ICO(status color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	base, err := png.Decode(bytes.NewReader(feather))
	if err != nil {
		panic(err) // embedded at build time; broken means a broken build
	}
	draw.Draw(img, img.Bounds(), base, base.Bounds().Min, draw.Src)
	const cx, cy, r, gap = 24.0, 24.0, 7.5, 1.5
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			switch {
			case d <= r:
				img.SetRGBA(x, y, status)
			case d <= r+gap: // keeps the dot apart from the feather
				img.SetRGBA(x, y, color.RGBA{})
			}
		}
	}
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img) // cannot fail for an in-memory RGBA image

	var out bytes.Buffer
	// ICONDIR: reserved, type 1 (icon), one image.
	_ = binary.Write(&out, binary.LittleEndian, [3]uint16{0, 1, 1})
	// ICONDIRENTRY: width, height, palette size, reserved, planes, bits per pixel, data size, data offset.
	_ = binary.Write(&out, binary.LittleEndian, struct {
		W, H, Colors, Reserved uint8
		Planes, BPP            uint16
		Size, Offset           uint32
	}{size, size, 0, 0, 1, 32, uint32(pngBuf.Len()), 6 + 16}) //nolint:gosec // a 32x32 PNG is far below 4 GiB
	out.Write(pngBuf.Bytes())
	return out.Bytes()
}
