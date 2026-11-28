package termimg

import (
	"image"
	"image/color"
	"math"
)

// Circle cuts img to a circle: what's outside it turns transparent, with a
// soft edge.
func Circle(img image.Image) *image.NRGBA {
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	r := float64(min(b.Dx(), b.Dy())) / 2
	cx, cy := float64(b.Dx())/2, float64(b.Dy())/2
	for y := range b.Dy() {
		for x := range b.Dx() {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			a := math.Min(math.Max(r-d, 0), 1) // one pixel of edge
			if a == 0 {
				continue
			}
			rr, gg, bb, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			out.SetNRGBA(x, y, color.NRGBA{uint8(rr >> 8), uint8(gg >> 8), uint8(bb >> 8), uint8(a * 255)})
		}
	}
	return out
}
