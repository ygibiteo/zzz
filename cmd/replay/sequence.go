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
	want check
}

// check judges the tracker's view at the step's last frame, taken at now; "" when the view is right.
type check func(v track.View, now time.Time) string

// A sequence plays crops through the engine at 10 frames a second, as if the HUD showed each one for a while,
// and checks what the tracker concludes after each step.
type sequence struct {
	name  string
	steps []seqStep
}

// all passes when every check passes, and reports the first that doesn't.
func all(checks ...check) check {
	return func(v track.View, now time.Time) string {
		for _, c := range checks {
			if msg := c(v, now); msg != "" {
				return msg
			}
		}
		return ""
	}
}

// active checks that art is the weapon in hand and the HUD is up.
func active(art string) check {
	return func(v track.View, _ time.Time) string {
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
func slots(a, b, inHand string) check {
	return func(v track.View, _ time.Time) string {
		if v.Weapons[0].Art == a && v.Weapons[1].Art == b && v.Active == inHand {
			return ""
		}
		return fmt.Sprintf("want A %s, B %s, %s in hand; got A %s, B %s, %q in hand", a, b, inHand,
			v.Weapons[0].Art, v.Weapons[1].Art, v.Active)
	}
}

// hidden checks that the tracker calls the HUD hidden.
func hidden(v track.View, _ time.Time) string {
	if v.HUDHidden {
		return ""
	}
	return "want the HUD hidden"
}

// inHand is the weapon in hand's view, or false when there is none.
func inHand(v track.View) (track.WeaponView, bool) {
	for _, w := range v.Weapons {
		if w.Slot == v.Active {
			return w, true
		}
	}
	return track.WeaponView{}, false
}

// guildReady checks that the member is in Guild War with the guild skill in hand ready.
func guildReady(v track.View, _ time.Time) string {
	if w, ok := inHand(v); ok && v.InGuildWar && w.Status == protocol.StatusReady {
		return ""
	}
	return fmt.Sprintf("want the guild skill ready in Guild War, got in Guild War %v, %+v", v.InGuildWar, v.Weapons)
}

// guildCooling checks that the guild skill in hand is cooling with lo to hi seconds left.
func guildCooling(lo, hi float64) check {
	return func(v track.View, now time.Time) string {
		w, ok := inHand(v)
		if left := w.ReadyAt.Sub(now).Seconds(); ok && w.Status == protocol.StatusCooling && left >= lo && left <= hi {
			return ""
		}
		return fmt.Sprintf("want the guild skill cooling with %.1f to %.1f s left, got %s with %.1f s",
			lo, hi, w.Status, w.ReadyAt.Sub(now).Seconds())
	}
}

// guildBlocked checks that the guild skill in hand is blocked (sent as unavailable).
func guildBlocked(v track.View, _ time.Time) string {
	if w, ok := inHand(v); ok && w.Status == protocol.StatusUnavailable {
		return ""
	}
	return fmt.Sprintf("want the guild skill blocked, got %+v", v.Weapons)
}

// castAgo checks that the weapon in hand's last cast was lo to hi seconds ago: one cast, timed at its first frame.
func castAgo(lo, hi float64) check {
	return func(v track.View, now time.Time) string {
		w, ok := inHand(v)
		if ago := now.Sub(w.LastCast).Seconds(); ok && !w.LastCast.IsZero() && ago >= lo && ago <= hi {
			return ""
		}
		return fmt.Sprintf("want a cast %.1f to %.1f s ago, got %v", lo, hi, w.LastCast)
	}
}

// notInGuildWar checks that outside Guild War no guild skill state goes out: both weapons unknown.
func notInGuildWar(v track.View, _ time.Time) string {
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
	// The guild skill's cooldown, from frames of a match: cast at "58" (the timer follows the number once two frames
	// agree on it), a jump to "29" as Fight Again would make (the timer follows, and it's no new cast), "4", then
	// "0.7": tenths aren't used, so the timer keeps counting on its own. Then ready again.
	{"a guild skill cast, its timer from the number, a cut, tenths", []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
		{"guild-cooling-full", 0.3, all(guildCooling(56.5, 58), castAgo(0.1, 0.3))},
		{"guild-cooling-half", 0.3, all(guildCooling(27.5, 29), castAgo(0.4, 0.6))},
		{"guild-cooling-single-digit", 0.3, guildCooling(2.5, 4)},
		{"guild-cooling-under-1s", 0.3, guildCooling(2.5, 4)},
		{"guild-war", 0.3, guildReady},
	}},
	// Silenced, every icon is dark: the dark Q and Special still confirm the weapon, and the guild skill, read ready,
	// is blocked once it has been dark for a second. Back to ready when the silence ends.
	{"silenced: the weapon stays and a ready guild skill is blocked", []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
		{"guild-silenced", 1.5, all(active("nameless-sword"), guildBlocked)},
		{"guild-war", 0.3, guildReady},
	}},
	// A running cooldown beats blocked: silenced after a cast, the timer keeps counting.
	{"silenced during a cooldown keeps the timer", []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
		{"guild-cooling-full", 0.3, guildCooling(56.5, 58)},
		{"guild-silenced", 1.5, guildCooling(55, 57)},
	}},
	// Mounted, the cluster shows the mount's skills, the guild skill's spot included (a "2" there): nothing confirms
	// a weapon, so frames don't count, the HUD counts as hidden after 2 s, and the guild skill keeps its state.
	{"mounted: frames don't count and the guild skill keeps its state", []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
		{"guild-mounted", 2.5, all(hidden, guildReady)},
		{"guild-war", 0.3, all(active("nameless-sword"), guildReady)},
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
			var last time.Time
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
				out, last = e.Step(in), now
				now = now.Add(100 * time.Millisecond)
			}
			if msg := st.want(out.View, last); msg != "" {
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
