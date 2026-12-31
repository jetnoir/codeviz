// mkicon draws the codeviz icon: lines of source on the left, a tower of machine instructions on the right,
// threads between them. It writes PNGs at several sizes (each drawn at that size, not shrunk, so the small
// ones stay crisp). Usage: go run ./tools/mkicon <output folder>
package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
)

type rgba struct{ r, g, b, a float64 }

func hex(s string, a float64) rgba {
	v, _ := strconv.ParseUint(s, 16, 32)
	return rgba{float64(v>>16&255) / 255, float64(v>>8&255) / 255, float64(v&255) / 255, a}
}

type shape struct {
	in  func(x, y float64) bool
	col rgba
}

func rrect(x0, y0, x1, y1, r float64) func(x, y float64) bool {
	return func(x, y float64) bool {
		if x < x0 || x > x1 || y < y0 || y > y1 {
			return false
		}
		cx := math.Max(x0+r, math.Min(x, x1-r))
		cy := math.Max(y0+r, math.Min(y, y1-r))
		return math.Hypot(x-cx, y-cy) <= r
	}
}

func line(x0, y0, x1, y1, w float64) func(x, y float64) bool {
	dx, dy := x1-x0, y1-y0
	l2 := dx*dx + dy*dy
	return func(x, y float64) bool {
		t := math.Max(0, math.Min(1, ((x-x0)*dx+(y-y0)*dy)/l2))
		return math.Hypot(x-(x0+t*dx), y-(y0+t*dy)) <= w/2
	}
}

func design(size int) []shape {
	teal, tealD, grey, amber, red, blue, ink := hex("4fb3b9", 1), hex("13898f", 1), hex("8fa3ad", 1), hex("e0a81c", 1), hex("e3263f", 1), hex("2f7fc1", 1), hex("0d1416", 1)
	s := []shape{{rrect(.03, .03, .97, .97, .21), ink}}
	if size <= 32 { // small: three lines, four blocks, no threads
		for i, b := range []struct {
			len float64
			c   rgba
		}{{.30, teal}, {.20, amber}, {.34, teal}} {
			y := .30 + float64(i)*.19
			s = append(s, shape{rrect(.14, y, .14+b.len, y+.11, .03), b.c})
		}
		for i, c := range []rgba{tealD, red, grey, blue} {
			y := .72 - float64(i)*.18
			s = append(s, shape{rrect(.60, y, .86, y+.14, .03), c})
		}
		return s
	}
	bars := []struct {
		len float64
		c   rgba
	}{{.30, teal}, {.19, teal}, {.34, amber}, {.24, teal}, {.14, grey}}
	blocks := []rgba{tealD, grey, amber, red, tealD, blue, grey}
	by := func(i int) float64 { return .80 - float64(i)*.098 }
	ly := func(i int) float64 { return .30 + float64(i)*.115 }
	link := [][2]int{{0, 6}, {1, 4}, {2, 3}, {2, 2}, {3, 1}, {4, 0}}
	for _, l := range link { // threads first, so bars and blocks sit on top
		s = append(s, shape{line(.13+bars[l[0]].len, ly(l[0])+.035, .62, by(l[1])+.04, .012), hex("4fb3b9", .55)})
	}
	for i, b := range bars {
		s = append(s, shape{rrect(.13, ly(i), .13+b.len, ly(i)+.07, .022), b.c})
	}
	for i, c := range blocks {
		s = append(s, shape{rrect(.62, by(i), .87, by(i)+.08, .02), c})
	}
	return s
}

func render(size int) *image.NRGBA {
	const ss = 6 // samples per pixel edge
	shapes := design(size)
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var r, g, b, a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+.5)/ss) / float64(size)
					y := (float64(py) + (float64(sy)+.5)/ss) / float64(size)
					var cr, cg, cb, ca float64
					for _, s := range shapes {
						if s.in(x, y) {
							cr, cg, cb = s.col.r*s.col.a+cr*(1-s.col.a), s.col.g*s.col.a+cg*(1-s.col.a), s.col.b*s.col.a+cb*(1-s.col.a)
							ca = s.col.a + ca*(1-s.col.a)
						}
					}
					r, g, b, a = r+cr*ca, g+cg*ca, b+cb*ca, a+ca
				}
			}
			n := float64(ss * ss)
			if a > 0 {
				img.SetNRGBA(px, py, color.NRGBA{uint8(r/a*255 + .5), uint8(g/a*255 + .5), uint8(b/a*255 + .5), uint8(a/n*255 + .5)})
			}
		}
	}
	return img
}

func main() {
	out := "."
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	os.MkdirAll(out, 0o755)
	for _, size := range []int{256, 64, 48, 32, 24, 16} {
		f, err := os.Create(filepath.Join(out, "icon"+strconv.Itoa(size)+".png"))
		if err != nil {
			panic(err)
		}
		if err := png.Encode(f, render(size)); err != nil {
			panic(err)
		}
		f.Close()
	}
}
