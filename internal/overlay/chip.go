package overlay

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"

	"github.com/ygibiteo/zzz/protocol"
)

// Arts names martial art ids for display. The app fills it from icons.MartialArts.
type Arts map[string]ArtInfo

// ArtInfo is a martial art's name and guild skill category.
type ArtInfo struct{ Name, Category string }

// name is a martial art's display name. An id the list doesn't know (another member's newer zzz) shows as is.
func (a Arts) name(id string) string {
	if id == "" {
		return "not recognized"
	}
	if info, ok := a[id]; ok {
		return info.Name
	}
	return id
}

// category is a martial art's guild skill category, or "" for an id the list doesn't know.
func (a Arts) category(id string) string {
	if info, ok := a[id]; ok {
		return info.Category
	}
	return ""
}

// WeaponStatus is how a guild skill shows: "ready", "23s", "~23s" (estimated), "blocked" or "?".
func WeaponStatus(st protocol.Status, remaining time.Duration, estimated bool) string {
	switch st {
	case protocol.StatusReady:
		return "ready"
	case protocol.StatusCooling:
		// Rounded up, so a cooling skill shows "0s" only once its time is up.
		s := fmt.Sprintf("%ds", int(math.Ceil(max(0, remaining.Seconds()))))
		if estimated {
			s = "~" + s
		}
		return s
	case protocol.StatusUnavailable:
		return "blocked"
	}
	return "?"
}

// ChipInput is what the self chip shows.
type ChipInput struct {
	Online  bool
	Link    string     // the connection's status in words: "online", "offline, retrying", ...
	Weapons [2]ChipArm // slots A and B
	Active  string     // "A", "B" or ""
	Notes   []string   // warnings, one per line: "HUD not found", "not in Guild War", ...
}

// ChipArm is one weapon in the chip.
type ChipArm struct {
	Art    string // a martial art id, or ""
	Status string // from WeaponStatus
}

// line is one line of text in a panel; strong lines are bold.
type line struct {
	s      string
	col    color.Color
	strong bool
}

// Chip draws the self chip: the connection, both weapons, and any warning.
func Chip(in ChipInput, arts Arts, scale, opacity float64) *image.RGBA {
	head := line{"zzz · " + in.Link, textColor, true}
	if !in.Online {
		head.col = warnColor
	}
	lines := []line{head}
	// The weapon in hand comes first; the other one's time is an estimate, marked "~".
	order := []int{0, 1}
	if in.Active == "B" {
		order = []int{1, 0}
	}
	arms := ""
	for _, i := range order {
		arm := in.Weapons[i]
		if arm.Art == "" {
			continue
		}
		if arms != "" {
			arms += " · "
		}
		arms += arts.name(arm.Art) + " " + arm.Status
	}
	if arms != "" {
		lines = append(lines, line{arms, textColor, false})
	}
	for _, n := range in.Notes {
		lines = append(lines, line{n, warnColor, false})
	}
	return drawLines(lines, scale, opacity)
}

// drawLines draws lines of text on a panel sized to fit them.
func drawLines(lines []line, scale, opacity float64) *image.RGBA {
	// The canvas is a generous guess (900 design pixels wide, 24 a line plus one spare); the result is cropped to
	// the panel. A line wider than 900 is cut off.
	c := newCanvas(int(900*scale), int(float64(len(lines)+1)*24*scale), scale)
	pad, lh := c.px(8), c.lineHeight()
	w := 0
	for _, l := range lines {
		w = max(w, c.measure(l.s, l.strong))
	}
	// The last line needs no gap below it: lineHeight's 3 design pixels come off.
	width, height := w+2*pad, len(lines)*lh+2*pad-c.px(3)
	c.panel(image.Rect(0, 0, width, height), opacity)
	y := pad + c.ascent()
	for _, l := range lines {
		c.text(pad, y, l.s, l.col, l.strong)
		y += lh
	}
	return c.crop(width, height)
}
