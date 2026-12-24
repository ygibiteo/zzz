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

// seqStep shows one crop for secs seconds, then checks the tracker's view. A step with no crop sends no fresh
// frame: nothing counts, as with the HUD gone (a map, a menu, death).
type seqStep struct {
	crop string // a crop name, or "" for no fresh frame
	secs float64
	want func(track.View) string // "" when the view is right
}

// A sequence plays crops through the engine at 10 frames a second, as if the HUD showed each one for a while,
// and checks what the tracker concludes after each step.
type sequence struct {
	name  string
	steps []seqStep
}

// active checks that art is the weapon in hand and the HUD is up.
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

// hidden checks that the tracker calls the HUD hidden.
func hidden(v track.View) string {
	if v.HUDHidden {
		return ""
	}
	return "want the HUD hidden"
}

// guildReady checks that the member is in Guild War with the guild skill in hand ready.
func guildReady(v track.View) string {
	for _, w := range v.Weapons {
		if w.Slot == v.Active && v.InGuildWar && w.Status == protocol.StatusReady {
			return ""
		}
	}
	return fmt.Sprintf("want the guild skill ready in Guild War, got in Guild War %v, %+v", v.InGuildWar, v.Weapons)
}

// notInGuildWar checks that outside Guild War no guild skill state goes out: both weapons unknown.
func notInGuildWar(v track.View) string {
	if !v.InGuildWar && v.Weapons[0].Status == protocol.StatusUnknown && v.Weapons[1].Status == protocol.StatusUnknown {
		return ""
	}
	return "want no Guild War and no guild skill state outside it"
}

// sequences are test 5's scripts. Each step lasts long enough for the rule it waits on, with some margin: a new
// martial art needs the full rule (run at most once a second while no icon confirms a weapon) to agree on 5
// frames in a row, a swap 3 counted frames, and the HUD counts as hidden after 2 s without a counted or waiting
// frame.
var sequences = []sequence{
	// The first martial art goes to slot A, the next, never seen, to the empty slot B. Then swaps both ways; 2.5 s
	// without frames hides the HUD, and it is back within 0.3 s. These crops don't show the guild skill's own face,
	// so no Guild War.
	{"start, a weapon never seen, swaps both ways, HUD hidden and back", []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"art-strategic-sword", 1.5, active("strategic-sword")},
		{"art-nameless-sword", 0.5, active("nameless-sword")},
		{"art-strategic-sword", 0.5, active("strategic-sword")},
		{"", 2.5, hidden},
		{"art-strategic-sword", 0.3, active("strategic-sword")},
		{"art-strategic-sword", 0.1, notInGuildWar},
	}},
	// The guild-war crop shows Nameless Sword with its guild skill's own face, ready: first the weapon is
	// recognized, then Guild War starts and the skill reads ready (each needs 2 counted frames).
	{"Guild War: the guild skill read ready", []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
	}},
	// ma-q-cooling's Q is cooling from a cast zzz never saw, its Special ready; ma-no-endurance's Q is fully
	// covered and its Special dark. Whatever the Q shows, the Special confirms the weapon, lit or dark.
	{"a covered Q next to a confirming Special keeps the weapon", []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"ma-q-cooling", 1, active("nameless-sword")},
		{"ma-no-endurance", 1, active("nameless-sword")},
	}},
	// Strategic Sword in hand (B), then a gap like the loadout menu: a martial art neither weapon has replaces the
	// weapon in hand, and A keeps Nameless Sword.
	{"a loadout change after a menu replaces the weapon in hand", []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"art-strategic-sword", 1.5, slots("nameless-sword", "strategic-sword", "B")},
		{"", 3, hidden},
		{"art-panacea-fan", 2, slots("nameless-sword", "panacea-fan", "B")},
	}},
	// Both weapons known, then Nameless Sword back in hand (A), the HUD up all along: a martial art neither weapon
	// has can only be a swap to the other weapon, which the loadout changed, so it replaces B and B is in hand.
	{"a swap to a weapon the loadout changed goes to the other slot", []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"art-strategic-sword", 1.5, slots("nameless-sword", "strategic-sword", "B")},
		{"art-nameless-sword", 0.5, slots("nameless-sword", "strategic-sword", "A")},
		{"art-panacea-fan", 2.5, slots("nameless-sword", "panacea-fan", "B")},
	}},
}

// runSequences plays every sequence through a fresh engine with no last-session hint, and returns how many ended
// as scripted. Each step is checked after its last frame; a sequence stops at its first wrong step.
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
		// A fixed clock, so every run steps through exactly the same times.
		now := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
		e := engine.New(lib, digits, [2]string{}, now)
		ok := true
		for i, st := range s.steps {
			var out engine.Output
			// 10 frames a second, the client's full rate.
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
