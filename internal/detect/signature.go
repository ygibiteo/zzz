package detect

import (
	"image"
	"math"
	"sync"
)

// Grid is the signature resolution: a 24×24 brightness grid over the inner diamond. library.json is stored at this
// size, so changing it means rebuilding the library.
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

// Sample area-averages brightness (and near-white coverage) into the grid cells of the inner diamond. Each pixel
// goes to the cell its center falls in. It is the reference signature: looks are made with it, the Reader's quick
// signature is one call, and sumTable.sample must give exactly the same cells.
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
			// Bright and nearly gray is the cooldown number's color; visible leaves those cells out.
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
			// A cell under a pixel wide (a client area under about 640 px tall) can catch no pixel center; fall
			// back to the pixel under the cell center.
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
// half-diagonal: ±6% each way, 125 in all, so a few pixels' error in the icon's position or size doesn't cost the
// match. Each is an offset: CX and CY shift by shares of Half, Half scales it. The steps are symmetric around 0, so
// the middle one is the unshifted placement (see center).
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

// unit is a signature over every cell of the inner diamond, shifted to zero mean and scaled to length 1, so NCC
// over every cell is a dot product: ready icons and looks are compared this way, and looks never change.
type unit [Grid * Grid]float32

// toUnit turns a signature into a unit. Cells outside the diamond stay 0, so they add nothing to a dot product.
func toUnit(c *Cells) (u unit) {
	var mean float64
	n := 0
	for i := range c.Mean {
		if cellInside[i] {
			mean += float64(c.Mean[i])
			n++
		}
	}
	mean /= float64(n)
	var norm float64
	for i := range c.Mean {
		if cellInside[i] {
			v := float64(c.Mean[i]) - mean
			u[i] = float32(v)
			norm += v * v
		}
	}
	// A flat signature compares as 0 with anything, as in ncc.
	if norm == 0 {
		return unit{}
	}
	k := float32(1 / math.Sqrt(norm))
	for i := range u {
		u[i] *= k
	}
	return u
}

// dot of two units is their NCC over every cell of the inner diamond.
func dot(a, b *unit) float64 {
	var s float64
	for i := range a {
		s += float64(a[i] * b[i])
	}
	return s
}

// live is one HUD icon sampled at every placement, with the cells that can be compared.
type live struct {
	cells   []Cells // one per placement, in the order of placements
	units   []unit  // cells as units
	visible mask    // the cells a cooling icon is compared on (see visible)
}

// bestUnit is t's highest NCC with the icon over all placements, comparing every cell.
func (l *live) bestUnit(t *unit) float64 {
	v := -1.0
	for i := range l.units {
		v = max(v, dot(&l.units[i], t))
	}
	return v
}

// worstUnit is t's lowest NCC with the icon over all placements, comparing every cell: strongly negative when the
// icon is t inverted, as a dark icon is to its own lit look.
func (l *live) worstUnit(t *unit) float64 {
	v := 1.0
	for i := range l.units {
		v = min(v, dot(&l.units[i], t))
	}
	return v
}

// sampleLive samples the icon at every placement into cells and units (reused when they have room).
func sampleLive(img *image.RGBA, d Diamond, cells []Cells, units []unit) live {
	if cap(cells) < len(placements) {
		cells = make([]Cells, len(placements))
	}
	if cap(units) < len(placements) {
		units = make([]unit, len(placements))
	}
	l := live{cells: cells[:len(placements)], units: units[:len(placements)]}
	// One summed-area table for the region every placement can reach (±6% shift, up to 106% size), so each of the
	// 125 samples costs 4 lookups a cell instead of a pass over every pixel.
	reach := (0.06 + innerShare*1.06) * d.Half
	t := newSumTable(img, image.Rect(int(math.Floor(d.CX-reach))-1, int(math.Floor(d.CY-reach))-1,
		int(math.Ceil(d.CX+reach))+2, int(math.Ceil(d.CY+reach))+2))
	defer sumPool.Put(t)
	for i, p := range placements {
		l.cells[i] = t.sample(img, Diamond{CX: d.CX + p.CX*d.Half, CY: d.CY + p.CY*d.Half, Half: d.Half * p.Half})
		l.units[i] = toUnit(&l.cells[i])
	}
	return l
}

// sumPool keeps summed-area tables between reads, so their buffers aren't allocated again for every icon.
var sumPool = sync.Pool{New: func() any { return new(sumTable) }}

// sumTable holds running sums of brightness and of near-white pixels over a rectangle of the image (zero outside
// the image), so any box's sum is 4 lookups.
type sumTable struct {
	r            image.Rectangle
	w            int
	bright, wht  []float64 // (w+1)×(h+1), row 0 and column 0 zero
	inX0, inX1   int       // the part of r inside the image
	inY0, inY1   int
	xCell, yCell [Grid + 1]int // scratch: first pixel of each cell column and row
}

// newSumTable fills a table from the pool; the caller puts it back.
func newSumTable(img *image.RGBA, r image.Rectangle) *sumTable {
	w, h := r.Dx(), r.Dy()
	t := sumPool.Get().(*sumTable)
	t.r, t.w = r, w
	t.bright, t.wht = grow(t.bright, (w+1)*(h+1)), grow(t.wht, (w+1)*(h+1))
	in := r.Intersect(img.Bounds())
	t.inX0, t.inX1, t.inY0, t.inY1 = in.Min.X, in.Max.X, in.Min.Y, in.Max.Y
	for y := range h {
		var rowB, rowW float64
		for x := range w {
			if px, py := r.Min.X+x, r.Min.Y+y; inBounds(img, px, py) {
				v := brightness(img, px, py)
				rowB += v
				if v >= 0.82 && saturation(img, px, py) <= 0.15 {
					rowW++
				}
			}
			// The entry above plus this row's running sum: everything above and to the left, this pixel included.
			i := (y+1)*(w+1) + x + 1
			t.bright[i] = t.bright[i-w-1] + rowB
			t.wht[i] = t.wht[i-w-1] + rowW
		}
	}
	return t
}

// box sums the table over pixels [x0,x1)×[y0,y1), clipped to the table.
func (t *sumTable) box(s []float64, x0, y0, x1, y1 int) float64 {
	x0, x1 = max(x0, t.r.Min.X)-t.r.Min.X, min(x1, t.r.Max.X)-t.r.Min.X
	y0, y1 = max(y0, t.r.Min.Y)-t.r.Min.Y, min(y1, t.r.Max.Y)-t.r.Min.Y
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	w := t.w + 1
	return s[y1*w+x1] - s[y0*w+x1] - s[y1*w+x0] + s[y0*w+x0]
}

// sample gives the same cells as Sample. Sample puts a pixel in the cell its center falls in, so each cell is a
// box of whole pixels; the cell edges are found by walking the same pixels Sample visits.
func (t *sumTable) sample(img *image.RGBA, d Diamond) Cells {
	inner := innerShare * d.Half
	// edges[g] is the first pixel of cell g, edges[Grid] the first one past the last cell.
	cells := func(lo, hi int, c float64, edges *[Grid + 1]int) {
		for i := range edges {
			edges[i] = hi + 1
		}
		for p := hi; p >= lo; p-- {
			if g := int((float64(p) + 0.5 - c + inner) / (2 * inner) * Grid); g >= 0 {
				edges[min(g, Grid)] = p
			}
		}
		// A cell no pixel falls in starts where the next one does, so it is empty.
		for g := Grid - 1; g >= 0; g-- {
			edges[g] = min(edges[g], edges[g+1])
		}
	}
	cells(int(math.Floor(d.CX-inner)), int(math.Ceil(d.CX+inner)), d.CX, &t.xCell)
	cells(int(math.Floor(d.CY-inner)), int(math.Ceil(d.CY+inner)), d.CY, &t.yCell)
	var c Cells
	for gy := range Grid {
		y0, y1 := t.yCell[gy], t.yCell[gy+1]
		for gx := range Grid {
			i := gy*Grid + gx
			if !cellInside[i] {
				continue
			}
			x0, x1 := t.xCell[gx], t.xCell[gx+1]
			// Sample counts only the cell's pixels inside the image.
			n := 0
			if w, h := min(x1, t.inX1)-max(x0, t.inX0), min(y1, t.inY1)-max(y0, t.inY0); w > 0 && h > 0 {
				n = w * h
			}
			if n == 0 {
				// As in Sample: the pixel under the cell center.
				x := d.CX - inner + (float64(gx)+0.5)/Grid*2*inner
				y := d.CY - inner + (float64(gy)+0.5)/Grid*2*inner
				if inBounds(img, int(x), int(y)) {
					c.Mean[i] = float32(brightness(img, int(x), int(y)))
				}
				continue
			}
			c.Mean[i] = float32(t.box(t.bright, x0, y0, x1, y1) / float64(n))
			c.White[i] = float32(t.box(t.wht, x0, y0, x1, y1) / float64(n))
		}
	}
	return c
}

// center is the unshifted placement: the middle of placements.
func (l *live) center() *Cells { return &l.cells[len(placements)/2] }

// best is the look's best score over all placements, over the given cells.
func (l *live) best(t *Cells, use *mask) float64 {
	v := -1.0
	for i := range l.cells {
		v = max(v, ncc(&l.cells[i], t, use))
	}
	return v
}

// usedShare is how much of the icon the mask compares (1 for every cell): a cooling icon's weight in Identify.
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
