// Package detect reads the Where Winds Meet skill cluster: which martial art is in hand, what state each icon is
// in, and the cooldown number on it. It is plain Go with no Windows calls, so it runs anywhere.
package detect

import (
	"image"
	"math"
)

func inBounds(img *image.RGBA, x, y int) bool {
	return image.Pt(x, y).In(img.Bounds())
}

// rgb returns the pixel's red, green and blue, 0–255. The pixel must be inside the image: callers check inBounds.
func rgb(img *image.RGBA, x, y int) (r, g, b uint8) {
	i := img.PixOffset(x, y)
	// The small cap is for speed, as in image.RGBA's own pixel methods (golang.org/issue/27857).
	p := img.Pix[i : i+3 : i+3]
	return p[0], p[1], p[2]
}

// brightness is HSV value: the largest channel, 0–1.
func brightness(img *image.RGBA, x, y int) float64 {
	r, g, b := rgb(img, x, y)
	return float64(max(r, g, b)) / 255
}

// saturation is HSV saturation, 0–1.
func saturation(img *image.RGBA, x, y int) float64 {
	r, g, b := rgb(img, x, y)
	hi := max(r, g, b)
	if hi == 0 {
		return 0
	}
	return float64(hi-min(r, g, b)) / float64(hi)
}

// hue is HSV hue in degrees, 0–360, and 0 for a gray. It takes the channels because ReadState already has them.
func hue(r, g, b uint8) float64 {
	rf, gf, bf := float64(r)/255, float64(g)/255, float64(b)/255
	hi, lo := max(rf, gf, bf), min(rf, gf, bf)
	if hi == lo {
		return 0
	}
	var h float64
	switch hi {
	case rf:
		h = math.Mod((gf-bf)/(hi-lo), 6)
	case gf:
		h = (bf-rf)/(hi-lo) + 2
	default:
		h = (rf-gf)/(hi-lo) + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h
}

// box is a connected blob of mask pixels with its inclusive bounding box.
type box struct {
	X0, Y0, X1, Y1 int
	N              int // the blob's pixel count
}

// components labels the connected regions of mask (w×h, row-major) and returns their boxes in mask coordinates.
// With eight, diagonal neighbors join too, so a thin text stroke's diagonal steps stay one blob. seen (zeroed, as
// long as mask) and stack are the caller's buffers.
func components(mask []bool, w, h int, eight bool, seen []bool, stackBuf *[]int) []box {
	var out []box
	// A flood fill with an explicit stack kept in the caller's buffer: no recursion, and no allocation for it once
	// the buffer has grown.
	stack := (*stackBuf)[:0]
	defer func() { *stackBuf = stack }()
	for start := range mask {
		if !mask[start] || seen[start] {
			continue
		}
		c := box{X0: w, Y0: h, X1: -1, Y1: -1}
		seen[start] = true
		stack = append(stack[:0], start)
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := i%w, i/w
			c.N++
			c.X0, c.X1 = min(c.X0, x), max(c.X1, x)
			c.Y0, c.Y1 = min(c.Y0, y), max(c.Y1, y)
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if (dx == 0 && dy == 0) || (!eight && dx != 0 && dy != 0) {
						continue
					}
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= w || ny >= h {
						continue
					}
					if j := ny*w + nx; mask[j] && !seen[j] {
						seen[j] = true
						stack = append(stack, j)
					}
				}
			}
		}
		out = append(out, c)
	}
	return out
}
