package overlay

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"sort"
	"time"

	"github.com/ygibiteo/zzz/protocol"
)

// Commander view modes, switched with Shift+F10.
const (
	BySkill = iota
	ByMember
	RecentCasts
	Views
)

// Categories in the order commanders ask about them: "who has a shield up?" first.
var Categories = []string{"Protect", "Heal", "Anti-heal", "Control", "Damage", "Move"}

// CommanderInput is what the commander view shows.
type CommanderInput struct {
	Members  []protocol.MemberView
	Casts    []protocol.CastView
	Offset   time.Duration // server clock minus this PC's
	Now      time.Time
	View     int
	Online   bool   // connected to the server
	Link     string // the connection's status in words, shown when offline
	Received bool   // a roster has arrived
	Hint     string // "F10 hide · Shift+F10 view"
	MaxH     int    // the tallest it may be, in pixels
}

// entry is one weapon of one member.
type entry struct {
	m         *protocol.MemberView
	w         protocol.WeaponView
	remaining time.Duration
	inHand    bool
	ready     bool
	dim       bool
}

func entries(in CommanderInput) []entry {
	serverNow := in.Now.Add(in.Offset)
	var out []entry
	for i := range in.Members {
		m := &in.Members[i]
		for _, w := range m.Weapons {
			if w.MartialArt == "" || !m.InGuildWar {
				continue
			}
			e := entry{m: m, w: w, inHand: m.Active == w.Slot, dim: !m.Online || m.HUDHidden}
			if w.Status == protocol.StatusCooling {
				e.remaining = time.UnixMilli(w.ReadyAt).Sub(serverNow)
			}
			// A cooldown that ran out on the server's clock is ready, though nobody has seen it yet.
			e.ready = w.Status == protocol.StatusReady || (w.Status == protocol.StatusCooling && e.remaining <= 0)
			out = append(out, e)
		}
	}
	return out
}

func (e entry) status() string {
	if e.ready {
		return "ready"
	}
	return WeaponStatus(e.w.Status, e.remaining, e.w.Estimated || !e.inHand)
}

// Commander draws the commander view.
func Commander(in CommanderInput, arts Arts, scale, opacity float64) *image.RGBA {
	width := int(460 * scale)
	maxH := in.MaxH
	if maxH <= 0 {
		maxH = int(900 * scale)
	}
	// The content goes on a transparent canvas first: the panel's height is only known once it is drawn.
	c := newCanvas(width, maxH, scale)
	pad, lh := c.px(12), c.lineHeight()
	y := pad + c.ascent()

	online := 0
	for _, m := range in.Members {
		if m.Online {
			online++
		}
	}
	c.text(pad, y, fmt.Sprintf("%d of %d online", online, len(in.Members)), textColor, true)
	hint := c.fit(in.Hint, width/2, false)
	c.text(width-pad-c.measure(hint, false), y, hint, faintText, false)
	y += lh
	if !in.Online {
		c.text(pad, y, c.fit("disconnected: "+in.Link, width-2*pad, false), warnColor, false)
		y += lh
	}

	all := entries(in)
	x := pad
	for _, cat := range Categories {
		ready := 0
		for _, e := range all {
			if e.ready && !e.dim && arts.category(e.w.MartialArt) == cat {
				ready++
			}
		}
		col := faintText
		if ready > 0 {
			col = dimText
		}
		x += c.text(x, y, cat+" ", col, false)
		nc := faintText
		if ready > 0 {
			nc = readyColor
		}
		x += c.text(x, y, fmt.Sprint(ready), nc, true) + c.px(10)
	}
	y += c.px(8)
	c.fill(image.Rect(pad, y, width-pad, y+max(1, c.px(1))), lineColor)
	y += c.px(8) + c.ascent()

	switch {
	case !in.Received:
		c.text(pad, y, "waiting for the roster", dimText, false)
		y += lh
	case in.View == ByMember:
		y = c.byMember(in, arts, y, width, maxH)
	case in.View == RecentCasts:
		y = c.recentCasts(in, arts, y, width)
	default:
		y = c.bySkill(all, arts, y, width, maxH)
	}
	height := min(maxH, y-c.ascent()+pad)
	out := newCanvas(width, height, scale)
	out.panel(out.img.Rect, opacity)
	draw.Draw(out.img, out.img.Rect, c.img, image.Point{}, draw.Over)
	return out.img
}

// bySkill: per category, each martial art with its owners, ready first.
func (c *canvas) bySkill(all []entry, arts Arts, y, width, maxH int) int {
	pad, lh := c.px(12), c.lineHeight()
	nameW := c.px(132)
	for _, cat := range Categories {
		var in []entry
		for _, e := range all {
			if arts.category(e.w.MartialArt) == cat {
				in = append(in, e)
			}
		}
		if len(in) == 0 {
			continue
		}
		ready := 0
		for _, e := range in {
			if e.ready && !e.dim {
				ready++
			}
		}
		if y > maxH-lh {
			return y
		}
		c.text(pad, y, fmt.Sprintf("%s  %d/%d ready", cat, ready, len(in)), faintText, true)
		y += lh
		byArt := map[string][]entry{}
		var names []string
		for _, e := range in {
			if byArt[e.w.MartialArt] == nil {
				names = append(names, e.w.MartialArt)
			}
			byArt[e.w.MartialArt] = append(byArt[e.w.MartialArt], e)
		}
		sort.Slice(names, func(i, j int) bool { return arts.name(names[i]) < arts.name(names[j]) })
		for _, art := range names {
			owners := byArt[art]
			sort.SliceStable(owners, func(i, j int) bool {
				a, b := owners[i], owners[j]
				if a.ready != b.ready {
					return a.ready
				}
				if a.remaining != b.remaining {
					return a.remaining < b.remaining
				}
				return a.inHand && !b.inHand
			})
			if y > maxH-lh {
				return y
			}
			lit := false
			for _, e := range owners {
				lit = lit || (e.ready && !e.dim)
			}
			dcol := lineColor
			if lit {
				dcol = skillColor
			}
			h := c.px(4)
			c.diamond(pad+h, y-c.ascent()/2+c.px(1), h, dcol)
			c.text(pad+3*h, y, c.fit(arts.name(art), nameW-3*h, false), dimText, false)
			x := pad + nameW
			for _, e := range owners {
				label := e.m.Name + " " + e.status()
				w := c.measure(label, false) + c.px(18)
				if x+w > width-pad && x > pad+nameW {
					x, y = pad+nameW, y+lh
					if y > maxH-lh {
						return y
					}
				}
				x += c.chipBox(x, y, label, e) + c.px(4)
			}
			y += lh
		}
		y += c.px(4)
	}
	return y
}

// chipBox draws one weapon's status box: green when ready, solid in hand, dashed off-hand; faded when the member's
// HUD is hidden or it is offline. It returns its width.
func (c *canvas) chipBox(x, y int, label string, e entry) int {
	w := c.measure(label, false) + c.px(18)
	top := y - c.ascent() - c.px(2)
	r := image.Rect(x, top, x+w, top+c.lineHeight()-c.px(1))
	border, txt := color.Color(lineColor), color.Color(dimText)
	if e.ready {
		border, txt = readyColor, textColor
	}
	if e.dim {
		border, txt = fade(border), fade(txt)
	}
	c.stroke(r, border, !e.inHand)
	if e.ready {
		h := c.px(3)
		c.diamond(x+c.px(6), y-c.ascent()/2+c.px(1), h, txt)
	}
	c.text(x+c.px(13), y, label, txt, false)
	return w
}

// byMember: squads in order, then names; both weapons per member.
func (c *canvas) byMember(in CommanderInput, arts Arts, y, width, maxH int) int {
	pad, lh := c.px(12), c.lineHeight()
	members := append([]protocol.MemberView(nil), in.Members...)
	sort.SliceStable(members, func(i, j int) bool {
		if members[i].Squad != members[j].Squad {
			return members[i].Squad < members[j].Squad
		}
		return members[i].Name < members[j].Name
	})
	byID := map[string][]entry{}
	for _, e := range entries(in) {
		byID[e.m.ID] = append(byID[e.m.ID], e)
	}
	nameW, col := c.px(110), (width-2*pad-c.px(110))/2
	for _, m := range members {
		if y > maxH-lh {
			return y
		}
		dim := !m.Online || m.HUDHidden
		ncol := color.Color(textColor)
		if dim {
			ncol = fade(ncol)
		}
		name := m.Name
		if m.Squad > 0 {
			name += fmt.Sprintf(" · %d", m.Squad)
		}
		c.text(pad, y, c.fit(name, nameW-c.px(6), false), ncol, false)
		switch {
		case !m.Online:
			c.text(pad+nameW, y, "offline", fade(dimText), false)
		case !m.InGuildWar:
			c.text(pad+nameW, y, "not in Guild War", fade(dimText), false)
		default:
			for i, e := range byID[m.ID] {
				x := pad + nameW + i*col
				st := e.status()
				chipW := c.measure(st, false) + c.px(18)
				c.text(x, y, c.fit(arts.name(e.w.MartialArt), col-chipW-c.px(10), false), fade(textColor), false)
				c.chipBox(x+col-chipW-c.px(6), y, st, e)
			}
		}
		y += lh
	}
	return y
}

// recentCasts: the last 6 guild skills used, newest first, with how long ago.
func (c *canvas) recentCasts(in CommanderInput, arts Arts, y, width int) int {
	pad, lh := c.px(12), c.lineHeight()
	names := map[string]string{}
	for _, m := range in.Members {
		names[m.ID] = m.Name
	}
	if len(in.Casts) == 0 {
		c.text(pad, y, "no casts yet", dimText, false)
		return y + lh
	}
	serverNow := in.Now.Add(in.Offset)
	for i := len(in.Casts) - 1; i >= 0; i-- {
		cast := in.Casts[i]
		ago := int(serverNow.Sub(time.UnixMilli(cast.At)).Seconds())
		c.text(pad, y, fmt.Sprintf("%d s ago", max(0, ago)), dimText, false)
		c.text(pad+c.px(70), y, c.fit(names[cast.ID], c.px(90), false), textColor, false)
		label := arts.name(cast.MartialArt) + " · " + arts.category(cast.MartialArt)
		c.text(pad+c.px(166), y, c.fit(label, width-pad-c.px(166)-pad, false), dimText, false)
		y += lh
	}
	return y
}

// fade dims a color for members whose readings are estimates (HUD hidden or offline).
func fade(col color.Color) color.Color {
	r, g, b, a := col.RGBA()
	k := uint32(45)
	return color.RGBA{uint8(r * k / 100 >> 8), uint8(g * k / 100 >> 8), uint8(b * k / 100 >> 8), uint8(a * k / 100 >> 8)}
}
