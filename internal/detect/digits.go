package detect

import (
	"image"
	"math"
	"sort"
	"strings"
	"sync"
)

// GlyphW × GlyphH is the grid every glyph is stretched onto before matching.
const GlyphW, GlyphH = 12, 20

// Glyph is one character found on screen.
type Glyph struct {
	box    box                      // image coordinates
	grid   [GlyphW * GlyphH]float32 // whiteness, zero-mean and unit-length (see glyphGrid)
	aspect float64                  // width / height of the bounding box
}

// Height is the glyph's height in pixels.
func (g Glyph) Height() int { return g.box.Y1 - g.box.Y0 + 1 }

// GlyphTemplate is one character of the HUD's font. The UID and the cooldown numbers share the font, so one set
// reads both.
type GlyphTemplate struct {
	R      string                   `json:"r"`      // the character: 0–9, or the I and D of the UID line's "ID"
	Grid   [GlyphW * GlyphH]float32 `json:"grid"`   // averaged, zero-mean and unit-length
	Aspect float64                  `json:"aspect"` // average width / height
}

// contrastMap tells the HUD's text pixels from the background in a rectangle of the image.
// The HUD's text is thin, slightly see-through white drawn over the live game, so no fixed brightness works: it
// peaks at 0.80 at 1440p and sits on tan ground or bluish stones. A text pixel is one clearly brighter than its
// surroundings (local contrast) and nearly colorless.
type contrastMap struct {
	x0, y0, w, h int       // the rectangle, in image pixels
	v, mean      []float32 // brightness and its local mean, row-major over the rectangle
	// onDark reads plain near-white instead: a cooldown number's white over the cooldown's own dark layer. It is
	// readNumber's fallback for when local contrast can't read a number.
	onDark bool
}

// glyphScratch holds Glyphs' buffers between calls: cooling icons have their number read several times a second.
type glyphScratch struct {
	v, mean    []float32
	integral   []float64
	mask, seen []bool
	stack      []int
}

var glyphPool = sync.Pool{New: func() any { return new(glyphScratch) }}

// grow returns s resized to n, zeroed, reusing its memory when it is big enough.
func grow[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	s = s[:n]
	clear(s)
	return s
}

// newContrastMap computes brightness and its local mean over a window about as tall as the text (a box filter
// through an integral image), so the mean is mostly background.
func newContrastMap(img *image.RGBA, x0, y0, w, h, win int, sc *glyphScratch) *contrastMap {
	sc.v, sc.mean, sc.integral = grow(sc.v, w*h), grow(sc.mean, w*h), grow(sc.integral, (w+1)*(h+1))
	m := &contrastMap{x0: x0, y0: y0, w: w, h: h, v: sc.v, mean: sc.mean}
	integral := sc.integral
	for y := range h {
		var row float64
		for x := range w {
			if inBounds(img, x0+x, y0+y) {
				m.v[y*w+x] = float32(brightness(img, x0+x, y0+y))
			}
			row += float64(m.v[y*w+x])
			integral[(y+1)*(w+1)+x+1] = integral[y*(w+1)+x+1] + row
		}
	}
	r := win / 2
	for y := range h {
		for x := range w {
			ax, ay, bx, by := max(0, x-r), max(0, y-r), min(w, x+r+1), min(h, y+r+1)
			sum := integral[by*(w+1)+bx] - integral[ay*(w+1)+bx] - integral[by*(w+1)+ax] + integral[ay*(w+1)+ax]
			m.mean[y*w+x] = float32(sum / float64((bx-ax)*(by-ay)))
		}
	}
	return m
}

// contrast is how much brighter the pixel at (x, y) is than its surroundings. (x, y) must be inside the rectangle.
func (m *contrastMap) contrast(x, y int) float64 {
	i := (y-m.y0)*m.w + (x - m.x0)
	return float64(m.v[i] - m.mean[i])
}

// isText is the hard test that finds the glyphs: near-white on a cooldown's dark layer, otherwise clearly brighter
// than the surroundings and nearly colorless.
func (m *contrastMap) isText(img *image.RGBA, x, y int) bool {
	if m.onDark {
		return brightness(img, x, y) >= 0.8 && saturation(img, x, y) <= 0.15
	}
	return m.contrast(x, y) >= 0.15 && saturation(img, x, y) <= 0.25
}

// whiteness is the soft version used to draw the glyph grid, so anti-aliased edges count partly.
func (m *contrastMap) whiteness(img *image.RGBA, x, y int) float64 {
	if !inBounds(img, x, y) {
		return 0
	}
	if m.onDark {
		return clamp01((brightness(img, x, y)-0.5)/0.4) * clamp01((0.3-saturation(img, x, y))/0.15)
	}
	return clamp01((m.contrast(x, y)-0.05)/0.25) * clamp01((0.35-saturation(img, x, y))/0.15)
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// Glyphs finds text glyphs in the rectangle, left to right, and the text height. onDark reads near-white instead
// of local contrast. Pieces of one glyph that the threshold split apart are merged when they share at least half of
// the narrower piece's columns and touch vertically; blobs much shorter than the text (a colon's dots, specks) are
// dropped.
func Glyphs(img *image.RGBA, r image.Rectangle, onDark bool) ([]Glyph, float64) {
	gl, textHeight, _ := findGlyphs(img, r, onDark)
	return gl, textHeight
}

// findGlyphs is Glyphs, plus the dropped blobs small enough to be a dot (a decimal point, or a speck), in image
// coordinates.
func findGlyphs(img *image.RGBA, r image.Rectangle, onDark bool) ([]Glyph, float64, []box) {
	x0, y0, w, h := r.Min.X, r.Min.Y, r.Dx(), r.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, nil
	}
	sc := glyphPool.Get().(*glyphScratch)
	defer glyphPool.Put(sc)
	cm := newContrastMap(img, x0, y0, w, h, max(9, h/2), sc)
	cm.onDark = onDark
	sc.mask = grow(sc.mask, w*h)
	mask := sc.mask
	for y := range h {
		for x := range w {
			if inBounds(img, x0+x, y0+y) {
				mask[y*w+x] = cm.isText(img, x0+x, y0+y)
			}
		}
	}
	sc.seen = grow(sc.seen, w*h)
	var comps []box
	for _, c := range components(mask, w, h, true, sc.seen, &sc.stack) {
		// Blobs of one or two pixels are noise.
		if c.N >= 3 {
			comps = append(comps, c)
		}
	}
	sort.Slice(comps, func(i, j int) bool { return comps[i].X0 < comps[j].X0 })
	var merged []box
	for _, c := range comps {
		if n := len(merged); n > 0 {
			p := &merged[n-1]
			overlap := min(p.X1, c.X1) - max(p.X0, c.X0) + 1
			narrower := min(p.X1-p.X0, c.X1-c.X0) + 1
			// Pieces of one glyph share columns and touch vertically; a background speck above the text doesn't.
			verticalGap := max(c.Y0-p.Y1, p.Y0-c.Y1)
			if overlap*2 >= narrower && verticalGap <= 1 {
				p.X0, p.X1 = min(p.X0, c.X0), max(p.X1, c.X1)
				p.Y0, p.Y1 = min(p.Y0, c.Y0), max(p.Y1, c.Y1)
				p.N += c.N
				continue
			}
		}
		merged = append(merged, c)
	}

	// The text height is the median height of the blobs at least 40% as tall as the tallest, so dots and specks
	// don't pull it down.
	tallest := 0
	for _, c := range merged {
		tallest = max(tallest, c.Y1-c.Y0+1)
	}
	var heights []int
	for _, c := range merged {
		if ch := c.Y1 - c.Y0 + 1; ch >= tallest*4/10 {
			heights = append(heights, ch)
		}
	}
	if len(heights) == 0 {
		return nil, 0, nil
	}
	sort.Ints(heights)
	textHeight := float64(heights[len(heights)/2])

	// Characters are about the text's height: this drops a colon's dots, specks and anything much taller. Small,
	// squarish blobs are kept aside as dots.
	var out []Glyph
	var dots []box
	for _, c := range merged {
		ch, cw := float64(c.Y1-c.Y0+1), float64(c.X1-c.X0+1)
		b := box{X0: x0 + c.X0, Y0: y0 + c.Y0, X1: x0 + c.X1, Y1: y0 + c.Y1, N: c.N}
		if ch < 0.7*textHeight || ch > 1.4*textHeight {
			if ch <= 0.4*textHeight && cw <= 0.4*textHeight {
				dots = append(dots, b)
			}
			continue
		}
		out = append(out, Glyph{box: b, aspect: cw / ch, grid: glyphGrid(img, b, cm)})
	}
	return out, textHeight, dots
}

// glyphGrid stretches the glyph's box onto the grid, 3×3 samples per cell, so 13 px glyphs at 1080p and 27 px
// glyphs at 4K land on the same grid. The result is zero-mean and unit-length.
func glyphGrid(img *image.RGBA, c box, cm *contrastMap) (g [GlyphW * GlyphH]float32) {
	bw, bh := float64(c.X1-c.X0+1), float64(c.Y1-c.Y0+1)
	var mean float64
	for gy := range GlyphH {
		for gx := range GlyphW {
			var sum float64
			for sy := range 3 {
				for sx := range 3 {
					x := c.X0 + int((float64(gx)+(float64(sx)+0.5)/3)/GlyphW*bw)
					y := c.Y0 + int((float64(gy)+(float64(sy)+0.5)/3)/GlyphH*bh)
					sum += cm.whiteness(img, x, y)
				}
			}
			g[gy*GlyphW+gx] = float32(sum / 9)
			mean += sum / 9
		}
	}
	normalize(g[:], mean/float64(len(g)))
	return g
}

// normalize makes v zero-mean (mean is v's mean) and unit-length, so the dot product of two grids is their NCC.
func normalize(v []float32, mean float64) {
	var norm float64
	for i := range v {
		v[i] -= float32(mean)
		norm += float64(v[i]) * float64(v[i])
	}
	norm = math.Sqrt(norm)
	if norm == 0 {
		return
	}
	for i := range v {
		v[i] /= float32(norm)
	}
}

// BuildTemplates averages the glyphs of a line whose text is known, one template per character. labels has one
// character per glyph. The templates keep only averaged shapes, so the line (a UID) can't be read back from them.
func BuildTemplates(glyphs []Glyph, labels string) []GlyphTemplate {
	sums := map[string]*[GlyphW * GlyphH]float64{}
	aspects := map[string]float64{}
	counts := map[string]int{}
	for i, r := range []rune(labels) {
		if i >= len(glyphs) {
			break
		}
		k := string(r)
		if sums[k] == nil {
			sums[k] = new([GlyphW * GlyphH]float64)
		}
		for j, v := range glyphs[i].grid {
			sums[k][j] += float64(v)
		}
		aspects[k] += glyphs[i].aspect
		counts[k]++
	}
	var out []GlyphTemplate
	for k, s := range sums {
		t := GlyphTemplate{R: k, Aspect: aspects[k] / float64(counts[k])}
		var mean float64
		for j := range s {
			t.Grid[j] = float32(s[j] / float64(counts[k]))
			mean += float64(t.Grid[j])
		}
		normalize(t.Grid[:], mean/float64(len(t.Grid)))
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].R < out[j].R })
	return out
}

// classify returns the best template's character, its score and the runner-up's score. The score is NCC minus a
// penalty for a different width-to-height ratio, which keeps a "1" from matching a "7".
func classify(g Glyph, templates []GlyphTemplate) (string, float64, float64) {
	best, second := -2.0, -2.0
	var r string
	for _, t := range templates {
		var dot float32
		for k := range t.Grid {
			dot += t.Grid[k] * g.grid[k]
		}
		score := float64(dot) - 0.5*math.Abs(math.Log(g.aspect/t.Aspect))
		if score > best {
			best, second, r = score, best, t.R
		} else if score > second {
			second = score
		}
	}
	return r, best, second
}

// ReadLine classifies every glyph and puts a space where the gap is wider than 60% of the text height (digits sit
// about a third of the height apart, words about a full height). It also returns each glyph's score: one per glyph,
// none for the spaces.
func ReadLine(glyphs []Glyph, textHeight float64, templates []GlyphTemplate) (string, []float64) {
	var b strings.Builder
	var scores []float64
	for i, g := range glyphs {
		if i > 0 && float64(g.box.X0-glyphs[i-1].box.X1) > 0.6*textHeight {
			b.WriteRune(' ')
		}
		r, score, _ := classify(g, templates)
		b.WriteString(r)
		scores = append(scores, score)
	}
	return b.String(), scores
}

// readNumber reads the cooldown number on an icon: white glyphs across the middle (wide enough for two digits),
// not the corners, where charge badges sit. Every glyph must look like a digit, or there is no number. Under a
// second the HUD shows tenths ("0.7"), which come back with their decimal point.
//
// Local contrast reads first: on soft frames (a video's), near-white loses part of a digit and voids the number.
// Near-white is the fallback when contrast finds glyphs of a number's size but can't read them all.
func readNumber(img *image.RGBA, d Diamond, digits []GlyphTemplate) string {
	if len(digits) == 0 {
		return ""
	}
	r := image.Rect(int(d.CX-0.6*d.Half), int(d.CY-0.6*d.Half), int(d.CX+0.6*d.Half), int(d.CY+0.6*d.Half))
	number, sized := numberIn(img, r, d.Half, digits, false)
	if number == "" && sized > 0 {
		number, _ = numberIn(img, r, d.Half, digits, true)
	}
	return number
}

// numberIn reads the number in r one way (onDark: near-white; otherwise local contrast). It also returns how many
// glyphs had a cooldown number's size: with none, the other way has nothing to read either.
func numberIn(img *image.RGBA, r image.Rectangle, half float64, digits []GlyphTemplate, onDark bool) (string, int) {
	gl, _, dots := findGlyphs(img, r, onDark)
	// Only glyphs of a cooldown number's size count; others are something else on the icon. They are kept in gl's
	// own memory: a glyph is about 1 KB.
	sized := gl[:0]
	for _, g := range gl {
		if h := float64(g.Height()); h >= 0.3*half && h <= 0.95*half {
			sized = append(sized, g)
		}
	}
	number := ""
	for i, g := range sized {
		// One doubtful glyph voids the number: no number is safer than a wrong one.
		ch, score, _ := classify(g, digits)
		if ch < "0" || ch > "9" || len(ch) != 1 || score < 0.55 {
			return "", len(sized)
		}
		if i > 0 && decimalPoint(sized[i-1], g, dots) {
			number += "."
		}
		number += ch
	}
	return number, len(sized)
}

// decimalPoint reports whether a dot sits between glyphs a and b, in the lower half of their line and down to their
// baseline: the decimal point of tenths. Without it, "0.7" would read as 07, seven seconds.
func decimalPoint(a, b Glyph, dots []box) bool {
	h := a.Height()
	for _, d := range dots {
		if d.X0 > a.box.X1 && d.X1 < b.box.X0 && d.Y0 >= a.box.Y0+h/2 && d.Y1 >= a.box.Y1-h/4 && d.Y1 <= a.box.Y1+h/5 {
			return true
		}
	}
	return false
}

// CooldownGlyph is the tallest glyph in the middle of an icon: its cooldown number when it has one digit. The
// maintainer tool uses it to add a digit that no UID screenshot showed.
func CooldownGlyph(img *image.RGBA, d Diamond) (Glyph, bool) {
	r := image.Rect(int(d.CX-0.5*d.Half), int(d.CY-0.55*d.Half), int(d.CX+0.5*d.Half), int(d.CY+0.55*d.Half))
	gl, _ := Glyphs(img, r, true)
	best, ok := Glyph{}, false
	for _, g := range gl {
		if !ok || g.Height() > best.Height() {
			best, ok = g, true
		}
	}
	return best, ok
}
