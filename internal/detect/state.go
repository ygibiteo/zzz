package detect

import (
	"image"
	"math"
	"sort"
	"sync"
)

// Kind is what an icon shows.
type Kind string

const (
	Ready       Kind = "ready"       // the whole face, lit
	Cooling     Kind = "cooling"     // a dark layer from the top down to a straight edge, often a number
	Unavailable Kind = "unavailable" // all dark, strokes light on dark: no Endurance, silenced, waiting for stacks
	None        Kind = "none"        // none of those: an unusual face, or no icon at all
)

// readyBrightness separates a ready face (0.64–0.92) from a cooling icon's dimmed one (0.40–0.46).
const readyBrightness = 0.55

// State is what one icon shows.
type State struct {
	Kind      Kind
	FaceShare float64 // share of the inner diamond with the icon's face color
	// Covered is, for a cooling icon, the share of the inner diamond's rows under the layer, top down: a layer over
	// the top share f of the whole icon reads as 1.25f − 0.125. It is 1 when no face row shows below the layer.
	Covered float64
	Number  string // cooling: the digits read on the icon
	// The face color taken from the bottom rows: hue in degrees, saturation and brightness, 0–1.
	RefHue, RefSat, RefBright float64
	rows                      [Grid]float64 // face share per grid row
}

// GuildFace reports whether a reading shows the guild skill itself: its orange face, ready or dimmed below a
// cooldown's edge with the number on it. Outside Guild War the same spot holds other things that the state reader
// can take for ready (purple faces, hue 262–272°) or cooling (beige, saturation 0.13–0.32, never a number); the
// guild skill's face is hue 27°, saturation 0.39.
func GuildFace(st State) bool {
	orange := st.RefHue >= 15 && st.RefHue <= 40 && st.RefSat >= 0.33
	switch st.Kind {
	case Ready:
		return orange
	case Cooling:
		return orange && st.Number != ""
	}
	return false
}

// hsv is one pixel's color: brightness (HSV value), saturation, and hue in degrees.
type hsv struct{ v, s, h float64 }

// stateScratch holds ReadState's buffers between calls: the client reads an icon on every frame.
type stateScratch struct {
	rows             [Grid][]hsv
	ref              []hsv
	vs, sv, ss, allV []float64
}

var statePool = sync.Pool{New: func() any { return new(stateScratch) }}

// ReadState reads one icon without assuming its face color. Most faces are beige, but Everspring Umbrella's Q is
// red, Museflow Waist Drum's Special gold, the guild skill orange. The face color comes from the icon's own bottom
// rows, which a cooldown uncovers first and covers last. digits is the HUD font; the number is read only on icons
// that aren't ready.
func ReadState(img *image.RGBA, d Diamond, digits []GlyphTemplate) State {
	sc := statePool.Get().(*stateScratch)
	defer statePool.Put(sc)
	inner := innerShare * d.Half
	rows := &sc.rows
	for i := range rows {
		rows[i] = rows[i][:0]
	}
	for y := int(math.Floor(d.CY - inner)); y <= int(math.Ceil(d.CY+inner)); y++ {
		gy := int((float64(y) + 0.5 - (d.CY - inner)) / (2 * inner) * Grid)
		if gy < 0 || gy >= Grid {
			continue
		}
		for x := int(math.Floor(d.CX - inner)); x <= int(math.Ceil(d.CX+inner)); x++ {
			if math.Abs(float64(x)+0.5-d.CX)+math.Abs(float64(y)+0.5-d.CY) > inner || !inBounds(img, x, y) {
				continue
			}
			r, g, b := rgb(img, x, y)
			rows[gy] = append(rows[gy], hsv{brightness(img, x, y), saturation(img, x, y), hue(r, g, b)})
		}
	}

	// The face reference: the median color of the bottom rows' non-ink pixels (ink is the darkest third).
	ref := sc.ref[:0]
	for gy := 17; gy <= 21; gy++ {
		ref = append(ref, rows[gy]...)
	}
	sc.ref = ref
	vs := sc.vs[:0]
	for _, p := range ref {
		vs = append(vs, p.v)
	}
	sc.vs = vs
	sort.Float64s(vs)
	var st State
	refV, refS, refH := 0.0, 0.0, 0.0
	faceAtBottom := false
	if len(vs) > 0 {
		cut := vs[len(vs)/3]
		sv, ss := sc.sv[:0], sc.ss[:0]
		// Hue is averaged as an angle, so a red face's hues on both sides of 0° don't average to cyan.
		var hx, hy float64
		for _, p := range ref {
			if p.v >= cut {
				sv = append(sv, p.v)
				ss = append(ss, p.s)
				hx += math.Cos(p.h * math.Pi / 180)
				hy += math.Sin(p.h * math.Pi / 180)
			}
		}
		sc.sv, sc.ss = sv, ss
		sort.Float64s(sv)
		sort.Float64s(ss)
		refV, refS = sv[len(sv)/2], ss[len(ss)/2]
		refH = math.Mod(math.Atan2(hy, hx)*180/math.Pi+360, 360)
		st.RefHue, st.RefSat, st.RefBright = refH, refS, refV
		// The bottom is a face if it is mostly one even color, bright enough to be a face, and colored (a cooling
		// layer or an inactive icon is near black; a white Light, Heavy or TAB face is colorless).
		like := 0
		for _, p := range ref {
			if matchesFace(p, refV, refS, refH) {
				like++
			}
		}
		faceAtBottom = refV >= 0.3 && refS >= 0.1 && float64(like) >= 0.45*float64(len(ref))
	}

	var allFace, all int
	for gy := range Grid {
		face := 0
		for _, p := range rows[gy] {
			if faceAtBottom && matchesFace(p, refV, refS, refH) {
				face++
			}
		}
		if len(rows[gy]) > 0 {
			st.rows[gy] = float64(face) / float64(len(rows[gy]))
		}
		allFace += face
		all += len(rows[gy])
	}
	st.FaceShare = float64(allFace) / float64(max(1, all))
	// A charge badge ("2") can sit on a ready icon's top tip, so ready doesn't look at the top rows. A ready icon's
	// number is never used, so it isn't read: the number is the costly part of a frame.
	if faceAtBottom && refV >= readyBrightness && st.FaceShare >= 0.4 {
		st.Kind = Ready
		return st
	}
	st.Number = readNumber(img, d, digits)

	// Without a number, a dimmed face is a cooldown only under the layer's dark top: rows 2–4, just below the tip,
	// must show no face. A face dimmed all the way up is something else (None).
	top := (st.rows[2] + st.rows[3] + st.rows[4]) / 3
	allV := sc.allV[:0]
	for gy := range Grid {
		for _, p := range rows[gy] {
			allV = append(allV, p.v)
		}
	}
	sc.allV = allV
	sort.Float64s(allV)
	medianV := 0.0
	if len(allV) > 0 {
		medianV = allV[len(allV)/2]
	}
	switch {
	case st.Number != "" || (faceAtBottom && refV < readyBrightness && top < 0.1):
		st.Kind = Cooling
		// The layer's edge is the first of two face rows in a row. The search starts below the tip rows, which
		// hold only a few pixels, and needs two rows so one stray face-colored row doesn't end the layer early.
		edge := Grid
		if faceAtBottom {
			for gy := 2; gy < Grid-1; gy++ {
				if st.rows[gy] >= 0.3 && st.rows[gy+1] >= 0.3 {
					edge = gy
					break
				}
			}
		}
		st.Covered = float64(edge) / Grid
	case !faceAtBottom && medianV < 0.4:
		// Out of Endurance, silenced, or a Special waiting for its stacks: the whole icon under the dark layer.
		st.Kind = Unavailable
	default:
		st.Kind = None
	}
	return st
}

// matchesFace reports whether p has the face's color: the same hue (within 12°), a similar saturation and at least
// 30% brightness. The saturation band is ±30% of the face's, never under ±0.05: ±0.06 on the pale beige face
// (0.20), wider on Everspring's red Q, which is shaded from top to bottom. Brightness isn't compared with the
// face's, because a cooling icon's uncovered part is dimmed face.
func matchesFace(p hsv, refV, refS, refH float64) bool {
	dh := math.Abs(p.h - refH)
	if dh > 180 {
		dh = 360 - dh
	}
	return p.v >= 0.3 && math.Abs(p.s-refS) <= math.Max(0.05, 0.3*refS) && dh <= 12
}

// visible picks the cells of a reading that still show the icon: below a cooling layer's edge, without the
// cooldown number's cells (15% or more near-white). c is the reading's unshifted signature.
func visible(c *Cells, st State) mask {
	var m mask
	edge := 0
	if st.Kind == Cooling {
		// One row past the edge: the edge row is part layer, part face.
		edge = int(st.Covered*Grid) + 1
	}
	for i := range m {
		m[i] = cellInside[i] && i/Grid >= edge && c.White[i] < 0.15
	}
	return m
}
