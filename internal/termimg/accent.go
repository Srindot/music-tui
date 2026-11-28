package termimg

import (
	"image"
	"math"
)

// Accent is the picture's most striking colour, as "#rrggbb": the average of
// its vivid pixels, brightened enough to read on a dark background. Grey
// pictures give a soft white.
func Accent(img image.Image) string {
	b := img.Bounds()
	const grid = 24
	var sr, sg, sb, sw float64
	for gy := range grid {
		for gx := range grid {
			x := b.Min.X + (gx*b.Dx()+b.Dx()/2)/grid
			y := b.Min.Y + (gy*b.Dy()+b.Dy()/2)/grid
			r, g, bl, a := img.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			fr, fg, fb := float64(r)/65535, float64(g)/65535, float64(bl)/65535
			_, s, v := toHSV(fr, fg, fb)
			w := s*s*v + 0.001 // vivid and bright pixels count most
			sr, sg, sb, sw = sr+fr*w, sg+fg*w, sb+fb*w, sw+w
		}
	}
	if sw == 0 {
		return "#e0def4"
	}
	h, s, v := toHSV(sr/sw, sg/sw, sb/sw)
	if s > 0.12 { // a colour, not grey: make it readable and lively
		s = math.Max(s, 0.45)
		v = math.Max(v, 0.82)
	} else {
		v = math.Max(v, 0.85)
	}
	r, g, bl := fromHSV(h, s, v)
	return hex(r, g, bl)
}

func toHSV(r, g, b float64) (h, s, v float64) {
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	v, d := mx, mx-mn
	if mx > 0 {
		s = d / mx
	}
	switch {
	case d == 0:
	case mx == r:
		h = math.Mod((g-b)/d, 6)
	case mx == g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return
}

func fromHSV(h, s, v float64) (r, g, b float64) {
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := v - c
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return r + m, g + m, b + m
}

func hex(r, g, b float64) string {
	const digits = "0123456789abcdef"
	c := func(f float64) int { return int(math.Min(math.Max(f, 0), 1)*255 + 0.5) }
	R, G, B := c(r), c(g), c(b)
	return string([]byte{'#', digits[R>>4], digits[R&15], digits[G>>4], digits[G&15], digits[B>>4], digits[B&15]})
}
