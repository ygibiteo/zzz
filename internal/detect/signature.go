package detect

import (
	"image"
	"math"
)

// Grid is the signature resolution: a 24×24 brightness grid over the inner diamond.
const Grid = 24

// innerShare is how much of the diamond the signature covers. The rim and the key label are left out.
const innerShare = 0.8

// Diamond is a skill icon on screen: its center and half-diagonal in pixels.
type Diamond struct{ CX, CY, Half float64 }

// Cells holds the per-cell averages of a diamond: brightness, and the share of near-white pixels (a cooldown
// number drawn over the icon).
type Cells struct {
	Mean  [Grid * Grid]float32
	White [Grid * Grid]float32
}

// cellInside marks the grid cells whose centers fall inside the inner diamond. Every signature uses the same
// cells, whatever the resolution, so 1080p and 4K compare directly.
var cellInside = func() (in [Grid * Grid]bool) {
	for gy := range Grid {
		for gx := range Grid {
			u := (float64(gx)+0.5)/Grid*2 - 1
			v := (float64(gy)+0.5)/Grid*2 - 1
			in[gy*Grid+gx] = math.Abs(u)+math.Abs(v) <= 1
		}
	}
	return
}()

// Sample area-averages brightness (and near-white coverage) into the grid cells of the inner diamond.
func Sample(img *image.RGBA, d Diamond) Cells {
	inner := innerShare * d.Half
	var sum, white [Grid * Grid]float64
	var count [Grid * Grid]int
	for y := int(math.Floor(d.CY - inner)); y <= int(math.Ceil(d.CY+inner)); y++ {
		for x := int(math.Floor(d.CX - inner)); x <= int(math.Ceil(d.CX+inner)); x++ {
			if !inBounds(img, x, y) {
				continue
			}
			dx, dy := float64(x)+0.5-d.CX, float64(y)+0.5-d.CY
			gx := int((dx + inner) / (2 * inner) * Grid)
			gy := int((dy + inner) / (2 * inner) * Grid)
			if gx < 0 || gy < 0 || gx >= Grid || gy >= Grid {
				continue
			}
			i := gy*Grid + gx
			if !cellInside[i] {
				continue
			}
			v := brightness(img, x, y)
			sum[i] += v
			if v >= 0.82 && saturation(img, x, y) <= 0.15 {
				white[i]++
			}
			count[i]++
		}
	}
	var c Cells
	for i := range c.Mean {
		if !cellInside[i] {
			continue
		}
		if count[i] == 0 {
			// At 1080p a cell is under 2 px wide; fall back to the pixel under the cell center.
			gx, gy := i%Grid, i/Grid
			x := d.CX - inner + (float64(gx)+0.5)/Grid*2*inner
			y := d.CY - inner + (float64(gy)+0.5)/Grid*2*inner
			if !inBounds(img, int(x), int(y)) {
				continue
			}
			sum[i], count[i] = brightness(img, int(x), int(y)), 1
		}
		c.Mean[i] = float32(sum[i] / float64(count[i]))
		c.White[i] = float32(white[i] / float64(count[i]))
	}
	return c
}

// mask selects the grid cells to compare.
type mask [Grid * Grid]bool

// allCells is every cell of the inner diamond.
var allCells = mask(cellInside)

// ncc is the zero-mean normalized cross-correlation of two grids over the masked cells: 1 is identical,
// 0 unrelated, -1 inverted, independent of brightness and contrast. Fewer than 20 cells say nothing.
func ncc(a, b *Cells, use *mask) float64 {
	var ma, mb float64
	n := 0
	for i := range a.Mean {
		if use[i] {
			ma += float64(a.Mean[i])
			mb += float64(b.Mean[i])
			n++
		}
	}
	if n < 20 {
		return 0
	}
	ma /= float64(n)
	mb /= float64(n)
	var dot, na, nb float64
	for i := range a.Mean {
		if use[i] {
			x, y := float64(a.Mean[i])-ma, float64(b.Mean[i])-mb
			dot += x * y
			na += x * x
			nb += y * y
		}
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}

// placements are the small shifts and scale changes tried around the expected diamond, as shares of its
// half-diagonal: ±6% each way, 125 in all.
var placements = func() (out []Diamond) {
	steps := []float64{-0.06, -0.03, 0, 0.03, 0.06}
	for _, dx := range steps {
		for _, dy := range steps {
			for _, ds := range steps {
				out = append(out, Diamond{CX: dx, CY: dy, Half: 1 + ds})
			}
		}
	}
	return
}()

// live is one HUD icon sampled at every placement, with the cells that can be compared.
type live struct {
	cells   []Cells
	visible mask
}

func sampleLive(img *image.RGBA, d Diamond) live {
	l := live{cells: make([]Cells, len(placements))}
	for i, p := range placements {
		l.cells[i] = Sample(img, Diamond{CX: d.CX + p.CX*d.Half, CY: d.CY + p.CY*d.Half, Half: d.Half * p.Half})
	}
	return l
}

// center is the unshifted placement.
func (l *live) center() *Cells { return &l.cells[len(placements)/2] }

// best is the look's best score over all placements, over the given cells.
func (l *live) best(t *Cells, use *mask) float64 {
	v := -1.0
	for i := range l.cells {
		v = max(v, ncc(&l.cells[i], t, use))
	}
	return v
}

// worst is the look's lowest score over all placements: strongly negative when the icon is the look inverted.
func (l *live) worst(t *Cells, use *mask) float64 {
	v := 1.0
	for i := range l.cells {
		v = min(v, ncc(&l.cells[i], t, use))
	}
	return v
}

// usedShare is how much of the icon the mask compares (1 for every cell).
func usedShare(m *mask) float64 {
	n, used := 0, 0
	for i := range m {
		if cellInside[i] {
			n++
			if m[i] {
				used++
			}
		}
	}
	return float64(used) / float64(n)
}
