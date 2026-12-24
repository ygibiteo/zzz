// Package overlay draws zzz's overlays (the self chip, the commander view and the debug boxes) into images. It is
// plain Go, so the drawings can be previewed on any OS (go run ./cmd/preview); the Windows layer only puts them on
// screen. Images are premultiplied RGBA, as layered windows want them (with red and blue swapped).
package overlay

import (
	"image"
	"image/color"
	"image/draw"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Sizes are designed for a 1440 px tall game and scaled by Scale.
const designHeight = 1440

// Scale is the overlay scale for a client area height and the member's size setting (100 = 100%). An unknown height
// counts as the design height, and the size never goes below 50%, so a bad input can't make the overlays vanish.
func Scale(clientHeight, sizePercent int) float64 {
	if clientHeight <= 0 {
		clientHeight = designHeight
	}
	return float64(clientHeight) / designHeight * float64(max(50, sizePercent)) / 100
}

// Colors. Text and marks are drawn opaque; the panel's own opacity comes from the member's setting.
var (
	panelColor = color.RGBA{18, 20, 24, 255}
	textColor  = color.RGBA{236, 238, 242, 255}
	dimText    = color.RGBA{150, 156, 166, 255}
	faintText  = color.RGBA{105, 110, 120, 255}
	readyColor = color.RGBA{64, 196, 110, 255}
	warnColor  = color.RGBA{238, 178, 64, 255}
	skillColor = color.RGBA{240, 140, 48, 255} // the guild skill's orange
	lineColor  = color.RGBA{60, 64, 72, 255}   // separators, and the borders of boxes not ready
	debugColor = color.RGBA{0, 220, 255, 255}
)

// faces is the Go font, regular and bold, at one pixel size.
type faces struct {
	regular, bold font.Face
}

// The fonts are parsed once; faces are cached by size in quarter pixels. faceMu guards faceCache.
var (
	fontsOnce sync.Once
	regular   *opentype.Font
	bold      *opentype.Font
	faceCache = map[int]faces{}
	faceMu    sync.Mutex
)

// facesFor returns the fonts at a pixel size, cached: the overlays redraw often at a few sizes. A face keeps
// scratch buffers, so only one goroutine may draw text at a time (the app's overlay worker).
func facesFor(px float64) faces {
	// The fonts are built into the binary and known to parse, so the errors are ignored.
	fontsOnce.Do(func() {
		regular, _ = opentype.Parse(goregular.TTF)
		bold, _ = opentype.Parse(gobold.TTF)
	})
	// Sizes are rounded to a quarter pixel, so scales that differ by a hair share one face.
	key := int(px*4 + 0.5)
	faceMu.Lock()
	defer faceMu.Unlock()
	if f, ok := faceCache[key]; ok {
		return f
	}
	opts := &opentype.FaceOptions{Size: float64(key) / 4, DPI: 72, Hinting: font.HintingFull}
	r, _ := opentype.NewFace(regular, opts)
	b, _ := opentype.NewFace(bold, opts)
	f := faces{regular: r, bold: b}
	faceCache[key] = f
	return f
}

// canvas is an image being drawn, with the scale its sizes are multiplied by.
type canvas struct {
	img   *image.RGBA
	scale float64
	f     faces
}

// newCanvas makes a transparent canvas of at least 1×1 pixels, with text at 13 design pixels.
func newCanvas(w, h int, scale float64) *canvas {
	return &canvas{img: image.NewRGBA(image.Rect(0, 0, max(1, w), max(1, h))), scale: scale, f: facesFor(13 * scale)}
}

// px scales a design size to pixels.
func (c *canvas) px(v float64) int { return int(v*c.scale + 0.5) }

// fill paints a rectangle in col, blended over what is already there.
func (c *canvas) fill(r image.Rectangle, col color.Color) {
	draw.Draw(c.img, r, image.NewUniform(col), image.Point{}, draw.Over)
}

// panel fills a rectangle with the panel color at an opacity (0–1), with clipped corners.
func (c *canvas) panel(r image.Rectangle, opacity float64) {
	// Premultiplied: each channel is scaled by the alpha. The panel replaces what's under it (draw.Src), so text
	// drawn before it would be lost: draw the panel first.
	a := uint8(255 * opacity)
	col := color.RGBA{uint8(int(panelColor.R) * int(a) / 255), uint8(int(panelColor.G) * int(a) / 255), uint8(int(panelColor.B) * int(a) / 255), a}
	// The corners are cut at 45°: the first and last k rows are inset by k minus their distance from the edge.
	k := max(1, c.px(4))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		inset := 0
		if d := min(y-r.Min.Y, r.Max.Y-1-y); d < k {
			inset = k - d
		}
		draw.Draw(c.img, image.Rect(r.Min.X+inset, y, r.Max.X-inset, y+1), image.NewUniform(col), image.Point{}, draw.Src)
	}
}

// stroke draws a rectangle's border, dashed or solid. A solid border runs each loop once, with one dash as long
// as the side.
func (c *canvas) stroke(r image.Rectangle, col color.Color, dashed bool) {
	w := max(1, c.px(1))
	// Dashes and gaps are the same length, at least 2 pixels so a small scale still shows a dashed line.
	dash := max(2, c.px(3))
	seg := func(x0, y0, x1, y1 int) {
		c.fill(image.Rect(x0, y0, x1, y1), col)
	}
	for x := r.Min.X; x < r.Max.X; x += dash * 2 {
		end := min(r.Max.X, x+dash)
		if !dashed {
			end = r.Max.X
		}
		seg(x, r.Min.Y, end, r.Min.Y+w)
		seg(x, r.Max.Y-w, end, r.Max.Y)
		if !dashed {
			break
		}
	}
	for y := r.Min.Y; y < r.Max.Y; y += dash * 2 {
		end := min(r.Max.Y, y+dash)
		if !dashed {
			end = r.Max.Y
		}
		seg(r.Min.X, y, r.Min.X+w, end)
		seg(r.Max.X-w, y, r.Max.X, end)
		if !dashed {
			break
		}
	}
}

// diamond fills a diamond centered at (cx, cy) with half-diagonal h.
func (c *canvas) diamond(cx, cy, h int, col color.Color) {
	for dy := -h; dy <= h; dy++ {
		w := h - abs(dy)
		c.fill(image.Rect(cx-w, cy+dy, cx+w+1, cy+dy+1), col)
	}
}

// outlineDiamond draws a diamond's outline, 1.5 design pixels thick.
func (c *canvas) outlineDiamond(cx, cy, h int, col color.Color) {
	t := max(1, c.px(1.5))
	for dy := -h; dy <= h; dy++ {
		w := h - abs(dy)
		c.fill(image.Rect(cx-w, cy+dy, cx-w+t, cy+dy+1), col)
		c.fill(image.Rect(cx+w-t+1, cy+dy, cx+w+1, cy+dy+1), col)
	}
}

// text draws s with its baseline at (x, y) and returns its width.
func (c *canvas) text(x, y int, s string, col color.Color, strong bool) int {
	face := c.f.regular
	if strong {
		face = c.f.bold
	}
	d := font.Drawer{Dst: c.img, Src: image.NewUniform(col), Face: face, Dot: fixed.P(x, y)}
	d.DrawString(s)
	return d.Dot.X.Round() - x
}

// measure is the width of s in pixels, as text would draw it.
func (c *canvas) measure(s string, strong bool) int {
	face := c.f.regular
	if strong {
		face = c.f.bold
	}
	return font.MeasureString(face, s).Round()
}

// fit shortens s with an ellipsis until it fits in w pixels.
func (c *canvas) fit(s string, w int, strong bool) string {
	if c.measure(s, strong) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 1 {
		r = r[:len(r)-1]
		if t := string(r) + "…"; c.measure(t, strong) <= w {
			return t
		}
	}
	return string(r)
}

// lineHeight is the text line height in pixels: the font's own height plus 3 design pixels between lines.
func (c *canvas) lineHeight() int {
	m := c.f.regular.Metrics()
	return (m.Ascent + m.Descent).Ceil() + c.px(3)
}

// ascent is how far text rises above its baseline, in pixels. Text is placed by its baseline, so the first line of
// a panel sits at the padding plus an ascent.
func (c *canvas) ascent() int { return c.f.regular.Metrics().Ascent.Ceil() }

// crop returns the drawn part of the canvas: its top-left w×h pixels, sharing the canvas's memory.
func (c *canvas) crop(w, h int) *image.RGBA {
	return c.img.SubImage(image.Rect(0, 0, max(1, w), max(1, h))).(*image.RGBA)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Swap turns premultiplied RGBA into premultiplied BGRA in place, the layout Windows' layered windows take.
func Swap(img *image.RGBA) {
	// Row by row, within Rect: a cropped image's Pix also holds the rest of its parent's rows.
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		row := img.Pix[img.PixOffset(img.Rect.Min.X, y) : img.PixOffset(img.Rect.Max.X-1, y)+4]
		for i := 0; i+3 < len(row); i += 4 {
			row[i], row[i+2] = row[i+2], row[i]
		}
	}
}
