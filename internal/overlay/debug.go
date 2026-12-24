package overlay

import (
	"fmt"
	"image"

	"github.com/ygibiteo/zzz/internal/detect"
)

// DebugInput is what the debug boxes show: where zzz samples and what it read there.
type DebugInput struct {
	Layout  detect.Layout // whose icon spots are outlined
	ClientW int           // the client area's size in pixels: the layout's positions are shares of it
	ClientH int
	Region  image.Rectangle // the drawn area, in client pixels: the window covers it
	Reading *detect.Reading // nil before the first reading: outlines only
	Lines   []string        // the tracker's conclusions
}

// Debug draws the sampled diamonds and their readings over the given region of the client area.
func Debug(in DebugInput, scale float64) *image.RGBA {
	r := in.Region
	c := newCanvas(r.Dx(), r.Dy(), scale)
	// label outlines one icon's spot and writes under it what was read there: the state, how much of the icon a
	// cooldown covers, and the number. Client pixels become canvas pixels by taking off the region's corner.
	label := func(p detect.Point, name string, st *detect.State) {
		cx := int(p.X*float64(in.ClientW)) - r.Min.X
		cy := int(p.Y*float64(in.ClientH)) - r.Min.Y
		h := int(in.Layout.Half * float64(in.ClientH))
		c.outlineDiamond(cx, cy, h, debugColor)
		text := name
		if st != nil {
			text += " " + string(st.Kind)
			if st.Kind == detect.Cooling {
				text += fmt.Sprintf(" %.0f%%", 100*st.Covered)
			}
			if st.Number != "" {
				text += " " + st.Number
			}
		}
		x := cx - c.measure(text, true)/2
		c.panel(image.Rect(x-c.px(3), cy+h+c.px(2), x+c.measure(text, true)+c.px(3), cy+h+c.lineHeight()+c.px(2)), 0.8)
		c.text(x, cy+h+c.px(2)+c.ascent(), text, debugColor, true)
	}
	var q, sp, g *detect.State
	if in.Reading != nil {
		q, sp = &in.Reading.Q.State, &in.Reading.Special.State
		if in.Reading.HasGuild {
			g = &in.Reading.Guild
		}
	}
	label(in.Layout.Q, "Q", q)
	label(in.Layout.Special, "Special", sp)
	// Simple mode's guild skill spot isn't measured, so there is nothing to outline.
	if in.Layout.HasGuild() {
		label(in.Layout.Guild, "Guild", g)
	}
	// The tracker's conclusions go in a box at the region's top-left corner.
	if len(in.Lines) > 0 {
		lines := make([]line, len(in.Lines))
		for i, s := range in.Lines {
			lines[i] = line{s, debugColor, false}
		}
		box := drawLines(lines, scale, 0.8)
		drawAt(c, box, image.Pt(c.px(4), c.px(4)))
	}
	return c.img
}

// drawAt copies src's visible pixels onto c with src's top-left corner at the given point. They replace what is
// there, so the box hides the outlines under it; pixels past c's edge are dropped.
func drawAt(c *canvas, src *image.RGBA, at image.Point) {
	b := src.Bounds()
	for y := range b.Dy() {
		for x := range b.Dx() {
			if p := src.RGBAAt(b.Min.X+x, b.Min.Y+y); p.A > 0 {
				c.img.SetRGBA(at.X+x, at.Y+y, p)
			}
		}
	}
}
