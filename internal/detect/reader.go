package detect

import (
	"image"
	"regexp"
	"time"
)

// When an icon is read again. A signature this unlike the last reading's is another icon (a swap, a cast, a
// menu) and is read at once; any smaller change (a cooldown's edge and number move all the time) waits until the
// last reading is half a second old.
const (
	otherIcon     = 0.9
	someChange    = 0.995
	rereadAfter   = 500 * time.Millisecond
	slotQIndex    = 0
	slotSpecIndex = 1
)

// Reader reads the skill cluster frame after frame. A frame costs the guild skill's state and one quick signature
// per icon; the costly part (125 placements, the number) runs only when an icon changed.
type Reader struct {
	Layout Layout
	digits []GlyphTemplate
	icons  [2]iconCache
}

type iconCache struct {
	icon   Icon
	center Cells // the unshifted signature at the last reading
	at     time.Time
	ok     bool
}

// Reading is what one frame shows. Q and Special stay valid until the next Read.
type Reading struct {
	Guild      State
	HasGuild   bool // the layout knows where the guild skill sits
	Q, Special *Icon
	Fresh      [2]bool // Q and Special were read again in this frame
}

// NewReader reads frames of one layout.
func NewReader(l Layout, digits []GlyphTemplate) *Reader {
	return &Reader{Layout: l, digits: digits}
}

// Reset forgets the last readings, so the next frame reads every icon.
func (r *Reader) Reset() {
	for i := range r.icons {
		r.icons[i].ok = false
	}
}

// Read reads one frame.
func (r *Reader) Read(f Frame, now time.Time) Reading {
	var out Reading
	if r.Layout.HasGuild() {
		out.Guild, out.HasGuild = ReadState(f.Img, f.Diamond(r.Layout.Guild, r.Layout.Half), r.digits), true
	}
	for i, p := range [2]Point{r.Layout.Q, r.Layout.Special} {
		c := &r.icons[i]
		d := f.Diamond(p, r.Layout.Half)
		center := Sample(f.Img, d)
		if c.ok {
			sim := ncc(&center, &c.center, &allCells)
			if sim >= otherIcon && (sim >= someChange || now.Sub(c.at) < rereadAfter) {
				continue
			}
		}
		// The new reading takes over the old one's memory for its placements.
		c.icon = readIcon(f.Img, d, r.digits, &c.icon.live)
		c.center, c.at, c.ok = center, now, true
		out.Fresh[i] = true
	}
	out.Q, out.Special = &r.icons[slotQIndex].icon, &r.icons[slotSpecIndex].icon
	return out
}

// Icons is the reading's Q and Special keyed by slot, as Identify takes them.
func (rd Reading) Icons() map[string]*Icon {
	return map[string]*Icon{SlotQ: rd.Q, SlotSpecial: rd.Special}
}

// UIDStrip is where the UID line sits, as shares of the client area: bottom left.
var UIDStrip = [4]float64{0, 0.962, 0.145, 0.999}

// UIDRect is the UID line's rectangle in the frame's image.
func (f Frame) UIDRect() image.Rectangle {
	return image.Rect(
		f.X+int(UIDStrip[0]*float64(f.ClientW)), f.Y+int(UIDStrip[1]*float64(f.ClientH)),
		f.X+int(UIDStrip[2]*float64(f.ClientW)), f.Y+int(UIDStrip[3]*float64(f.ClientH)),
	)
}

var uidPattern = regexp.MustCompile(`^ID ?(\d{8,12})`)

// minUIDDigit is the lowest score a UID digit may have: a misread digit would send the member under someone
// else's UID, so a doubtful line is no line.
const minUIDDigit = 0.6

// ReadUID reads the UID line ("ID: 1234567890") at the bottom left of the client area.
func ReadUID(f Frame, digits []GlyphTemplate) (string, bool) {
	glyphs, h := Glyphs(f.Img, f.UIDRect(), false)
	text, scores := ReadLine(glyphs, h, digits)
	m := uidPattern.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	// The digits are the glyphs right after "I" and "D".
	for i := 2; i < 2+len(m[1]) && i < len(scores); i++ {
		if scores[i] < minUIDDigit {
			return "", false
		}
	}
	return m[1], true
}
