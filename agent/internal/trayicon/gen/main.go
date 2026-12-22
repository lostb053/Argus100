// Command gen draws Argus's icon (the shapes in web/static/icon.svg) as the
// program's .ico and as the plain feather the tray icon is built on.
// Run it from internal/trayicon with "go generate".
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
)

type point struct{ x, y float64 }

// curve is a cubic Bézier segment: start, two control points, end.
type curve [4]point

var (
	outer = flatten(
		curve{{54, 26}, {72, 40}, {76, 56}, {70, 68}},
		curve{{70, 68}, {65, 78}, {43, 78}, {38, 68}},
		curve{{38, 68}, {32, 56}, {36, 40}, {54, 26}})
	inner = flatten(
		curve{{54, 40}, {64, 49}, {66, 58}, {62, 66}},
		curve{{62, 66}, {59, 72}, {49, 72}, {46, 66}},
		curve{{46, 66}, {42, 58}, {44, 49}, {54, 40}})
)

func flatten(curves ...curve) []point {
	const steps = 48
	var out []point
	for _, c := range curves {
		for i := range steps {
			t := float64(i) / steps
			u := 1 - t
			a, b, d, e := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
			out = append(out, point{
				a*c[0].x + b*c[1].x + d*c[2].x + e*c[3].x,
				a*c[0].y + b*c[1].y + d*c[2].y + e*c[3].y,
			})
		}
	}
	return out
}

// inside is the even-odd rule.
func inside(poly []point, p point) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[i], poly[j]
		if (a.y > p.y) != (b.y > p.y) && p.x < (b.x-a.x)*(p.y-a.y)/(b.y-a.y)+a.x {
			in = !in
		}
	}
	return in
}

func inEllipse(p point, cx, cy, rx, ry float64) bool {
	dx, dy := (p.x-cx)/rx, (p.y-cy)/ry
	return dx*dx+dy*dy <= 1
}

// inTile is the 72x72 rounded square with 16 corners.
func inTile(p point) bool {
	dx := math.Max(0, math.Abs(p.x-54)-20)
	dy := math.Max(0, math.Abs(p.y-54)-20)
	return math.Hypot(dx, dy) <= 16
}

type rgb [3]float64

func mix(a, b rgb, t float64) rgb {
	t = math.Min(1, math.Max(0, t))
	return rgb{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

var (
	sky   = rgb{0x4f, 0xc3, 0xf7}
	green = rgb{0x2e, 0xc4, 0xa0}
	night = rgb{0x0a, 0x0f, 0x14}
)

// at returns the colour at a point of the drawing, and whether anything is there.
func at(p point, tile bool) (rgb, bool) {
	switch {
	case inEllipse(p, 56, 57, 1.4, 1.4):
		return rgb{0xf2, 0xf6, 0xf8}, true
	case inEllipse(p, 54, 61, 3.6, 4.4):
		return night, true
	case inEllipse(p, 54, 60, 7, 8.5):
		return sky, true
	case inside(inner, p):
		return rgb{0x0f, 0x2e, 0x2a}, true
	case inside(outer, p):
		return mix(sky, green, (p.y-26)/50), true
	case tile && inTile(p):
		base := mix(rgb{0x16, 0x21, 0x2a}, night, (p.y-18)/72)
		glow := 0.3 * math.Max(0, 1-math.Hypot(p.x-54, p.y-56)/30)
		return mix(base, sky, glow), true
	}
	return rgb{}, false
}

// render draws the square of the given side starting at (x0, y0), averaging 8x8 samples per pixel.
func render(size int, x0, y0, side float64, tile bool) []byte {
	const n = 8
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	step := side / float64(size*n)
	for y := range size {
		for x := range size {
			var sum rgb
			hits := 0
			for sy := range n {
				for sx := range n {
					c, ok := at(point{x0 + (float64(x*n+sx)+0.5)*step, y0 + (float64(y*n+sy)+0.5)*step}, tile)
					if !ok {
						continue
					}
					hits++
					for i := range sum {
						sum[i] += c[i]
					}
				}
			}
			if hits == 0 {
				continue
			}
			ch := func(i int) uint8 { return uint8(math.Round(sum[i] / float64(hits))) }
			img.SetNRGBA(x, y, color.NRGBA{ch(0), ch(1), ch(2), uint8(math.Round(255 * float64(hits) / (n * n)))})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		log.Fatal(err)
	}
	return b.Bytes()
}

type entry struct {
	W, H, Colors, Reserved uint8
	Planes, BPP            uint16
	Size, Offset           uint32
}

func ico(sizes ...int) []byte {
	var head, body bytes.Buffer
	write := func(v any) {
		if err := binary.Write(&head, binary.LittleEndian, v); err != nil {
			log.Fatal(err)
		}
	}
	write([3]uint16{0, 1, uint16(len(sizes))}) //nolint:gosec // a handful of sizes
	for _, s := range sizes {
		p := render(s, 18, 18, 72, true)
		// 256 is written as 0.
		write(entry{uint8(s % 256), uint8(s % 256), 0, 0, 1, 32, uint32(len(p)), uint32(6 + 16*len(sizes) + body.Len())}) //nolint:gosec // small images
		body.Write(p)
	}
	return append(head.Bytes(), body.Bytes()...)
}

func main() {
	for name, data := range map[string][]byte{
		"feather.png": render(32, 28, 25, 52, false),
		filepath.Join("..", "..", "cmd", "argus-agent", "argus-agent.ico"): ico(256, 64, 48, 32, 24, 16),
	} {
		if err := os.WriteFile(name, data, 0o600); err != nil {
			log.Fatal(err)
		}
	}
}
