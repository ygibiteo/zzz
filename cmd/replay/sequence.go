package main

import (
	"fmt"
	"time"

	"github.com/ygibiteo/zzz/internal/captures"
	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/engine"
	"github.com/ygibiteo/zzz/internal/track"
	"github.com/ygibiteo/zzz/protocol"
)

// A sequence plays crops through the engine at 10 frames a second, as if the HUD showed each one for a while,
// and checks what the tracker concludes after each step.
type seqStep struct {
	crop string // a crop name, or "" for no fresh frame
	secs float64
	want func(track.View) string // "" when the view is right
}

type sequence struct {
	name  string
	steps []seqStep
}

func active(art string) func(track.View) string {
	return func(v track.View) string {
		for _, w := range v.Weapons {
			if w.Slot == v.Active && w.Art == art && !v.HUDHidden {
				return ""
			}
		}
		return fmt.Sprintf("want %s in hand, got active %q, weapons %s / %s, hidden %v",
			art, v.Active, v.Weapons[0].Art, v.Weapons[1].Art, v.HUDHidden)
	}
}

// slots checks both weapons and which one is in hand.
func slots(a, b, inHand string) func(track.View) string {
	return func(v track.View) string {
		if v.Weapons[0].Art == a && v.Weapons[1].Art == b && v.Active == inHand {
			return ""
		}
		return fmt.Sprintf("want A %s, B %s, %s in hand; got A %s, B %s, %q in hand", a, b, inHand,
			v.Weapons[0].Art, v.Weapons[1].Art, v.Active)
	}
}

func hidden(v track.View) string {
	if v.HUDHidden {
		return ""
	}
	return "want the HUD hidden"
}

func guildReady(v track.View) string {
	for _, w := range v.Weapons {
		if w.Slot == v.Active && v.InGuildWar && w.Status == protocol.StatusReady {
			return ""
		}
	}
	return fmt.Sprintf("want the guild skill ready in Guild War, got in Guild War %v, %+v", v.InGuildWar, v.Weapons)
}

func notInGuildWar(v track.View) string {
	if !v.InGuildWar && v.Weapons[0].Status == protocol.StatusUnknown && v.Weapons[1].Status == protocol.StatusUnknown {
		return ""
	}
	return "want no Guild War and no guild skill state outside it"
}

var sequences = []sequence{
	{"start, a weapon never seen, swaps both ways, HUD hidden and back", []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"art-strategic-sword", 1.5, active("strategic-sword")},
		{"art-nameless-sword", 0.5, active("nameless-sword")},
		{"art-strategic-sword", 0.5, active("strategic-sword")},
		{"", 2.5, hidden},
		{"art-strategic-sword", 0.3, active("strategic-sword")},
		{"art-strategic-sword", 0.1, notInGuildWar},
	}},
	{"Guild War: the guild skill read ready", []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
	}},
	{"a covered Q next to a confirming Special keeps the weapon", []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"ma-q-cooling", 1, active("nameless-sword")},
		{"ma-no-endurance", 1, active("nameless-sword")},
	}},
	{"a loadout change after a menu replaces the weapon in hand", []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"art-strategic-sword", 1.5, slots("nameless-sword", "strategic-sword", "B")},
		{"", 3, hidden},
		{"art-panacea-fan", 2, slots("nameless-sword", "panacea-fan", "B")},
	}},
	{"a swap to a weapon the loadout changed goes to the other slot", []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"art-strategic-sword", 1.5, slots("nameless-sword", "strategic-sword", "B")},
		{"art-nameless-sword", 0.5, slots("nameless-sword", "strategic-sword", "A")},
		{"art-panacea-fan", 2.5, slots("nameless-sword", "panacea-fan", "B")},
	}},
}

func runSequences(dir string, lib *detect.Library, digits []detect.GlyphTemplate, caps []captures.Capture, failf func(string, ...any)) (int, error) {
	frames := map[string]detect.Frame{}
	for _, c := range caps {
		f, _, err := c.Frame(dir)
		if err != nil {
			return 0, err
		}
		frames[c.Name] = f
	}
	passed := 0
	for _, s := range sequences {
		now := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
		e := engine.New(lib, digits, [2]string{}, now)
		ok := true
		for i, st := range s.steps {
			var out engine.Output
			for range int(st.secs * 10) {
				in := engine.Input{At: now}
				if st.crop != "" {
					f, found := frames[st.crop]
					if !found {
						return passed, fmt.Errorf("sequence %q: no crop %s", s.name, st.crop)
					}
					in.Cluster = &f
				}
				out = e.Step(in)
				now = now.Add(100 * time.Millisecond)
			}
			if msg := st.want(out.View); msg != "" {
				failf("sequence %q, step %d (%s): %s", s.name, i+1, st.crop, msg)
				ok = false
				break
			}
		}
		if ok {
			passed++
		}
	}
	return passed, nil
}
