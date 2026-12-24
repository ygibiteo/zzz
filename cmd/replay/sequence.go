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

// seqStep shows one crop for secs seconds, then checks the engine's output. A step with no crop sends no fresh
// frame: nothing counts, as with the HUD gone (a map, a menu, death).
type seqStep struct {
	crop string // a crop name, or "" for no fresh frame
	secs float64
	want check
}

// check judges the engine's output at the step's last frame, taken at now; "" when it is right.
type check func(out engine.Output, now time.Time) string

// A sequence plays crops through the engine at 10 frames a second, as if the HUD showed each one for a while,
// and checks what the engine and tracker conclude after each step.
type sequence struct {
	name  string
	steps []seqStep
	hint  [2]string // last session's martial arts in slots A and B; none by default
	// without is a capture whose looks are left out of the library, so its icon stands for one nobody captured.
	without string
}

// all passes when every check passes, and reports the first that doesn't.
func all(checks ...check) check {
	return func(out engine.Output, now time.Time) string {
		for _, c := range checks {
			if msg := c(out, now); msg != "" {
				return msg
			}
		}
		return ""
	}
}

// active checks that art is the weapon in hand and the HUD is up.
func active(art string) check {
	return func(out engine.Output, _ time.Time) string {
		v := out.View
		for _, w := range v.Weapons {
			if w.Slot == v.Active && w.Art == art && !v.HUDHidden {
				return ""
			}
		}
		return fmt.Sprintf("want %s in hand, got active %q, weapons %s / %s, hidden %v",
			art, v.Active, v.Weapons[0].Art, v.Weapons[1].Art, v.HUDHidden)
	}
}

// slots checks both weapons and which one is in hand ("" for an unrecognized weapon).
func slots(a, b, inHand string) check {
	return func(out engine.Output, _ time.Time) string {
		v := out.View
		if v.Weapons[0].Art == a && v.Weapons[1].Art == b && v.Active == inHand {
			return ""
		}
		return fmt.Sprintf("want A %s, B %s, %s in hand; got A %s, B %s, %q in hand", a, b, inHand,
			v.Weapons[0].Art, v.Weapons[1].Art, v.Active)
	}
}

// hidden checks that the tracker calls the HUD hidden.
func hidden(out engine.Output, _ time.Time) string {
	if out.View.HUDHidden {
		return ""
	}
	return "want the HUD hidden"
}

// estimates checks that both weapons' guild skills are sent as estimates, as with the HUD hidden.
func estimates(out engine.Output, _ time.Time) string {
	if out.View.Weapons[0].Estimated && out.View.Weapons[1].Estimated {
		return ""
	}
	return fmt.Sprintf("want both weapons estimated, got %+v", out.View.Weapons)
}

// readLive checks that the weapon in hand's guild skill is read on the HUD, not an estimate.
func readLive(out engine.Output, _ time.Time) string {
	if w, ok := inHand(out.View); ok && !w.Estimated {
		return ""
	}
	return fmt.Sprintf("want the guild skill in hand read live, got %+v", out.View.Weapons)
}

// inGuildWar checks that the member is still in Guild War.
func inGuildWar(out engine.Output, _ time.Time) string {
	if out.View.InGuildWar {
		return ""
	}
	return "want Guild War still on"
}

// layout checks the display mode the engine reads the HUD with.
func layout(name string) check {
	return func(out engine.Output, _ time.Time) string {
		if out.Layout == name {
			return ""
		}
		return fmt.Sprintf("want the %s layout, got %q", name, out.Layout)
	}
}

// unmatched checks that the last frame counted and found a lit icon matching neither weapon in slot (detect.SlotQ
// or detect.SlotSpecial), which the app saves as a candidate look.
func unmatched(slot string) check {
	return func(out engine.Output, _ time.Time) string {
		for _, s := range out.Frame.Unmatched {
			if s == slot && out.Frame.Counted {
				return ""
			}
		}
		return fmt.Sprintf("want a counted frame with the %s icon unmatched, got %+v", slot, out.Frame)
	}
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
func guildReady(out engine.Output, _ time.Time) string {
	v := out.View
	if w, ok := inHand(v); ok && v.InGuildWar && w.Status == protocol.StatusReady {
		return ""
	}
	return fmt.Sprintf("want the guild skill ready in Guild War, got in Guild War %v, %+v", v.InGuildWar, v.Weapons)
}

// guildCooling checks that the guild skill in hand is cooling with lo to hi seconds left.
func guildCooling(lo, hi float64) check {
	return func(out engine.Output, now time.Time) string {
		w, ok := inHand(out.View)
		if left := w.ReadyAt.Sub(now).Seconds(); ok && w.Status == protocol.StatusCooling && left >= lo && left <= hi {
			return ""
		}
		return fmt.Sprintf("want the guild skill cooling with %.1f to %.1f s left, got %s with %.1f s",
			lo, hi, w.Status, w.ReadyAt.Sub(now).Seconds())
	}
}

// guildBlocked checks that the guild skill in hand is blocked (sent as unavailable).
func guildBlocked(out engine.Output, _ time.Time) string {
	if w, ok := inHand(out.View); ok && w.Status == protocol.StatusUnavailable {
		return ""
	}
	return fmt.Sprintf("want the guild skill blocked, got %+v", out.View.Weapons)
}

// castAgo checks that the weapon in hand's last cast was lo to hi seconds ago: one cast, timed at its first frame.
func castAgo(lo, hi float64) check {
	return func(out engine.Output, now time.Time) string {
		w, ok := inHand(out.View)
		if ago := now.Sub(w.LastCast).Seconds(); ok && !w.LastCast.IsZero() && ago >= lo && ago <= hi {
			return ""
		}
		return fmt.Sprintf("want a cast %.1f to %.1f s ago, got %v", lo, hi, w.LastCast)
	}
}

// notInGuildWar checks that outside Guild War no guild skill state goes out: both weapons unknown.
func notInGuildWar(out engine.Output, _ time.Time) string {
	v := out.View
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
	{name: "start, a weapon never seen, swaps both ways, HUD hidden and back", steps: []seqStep{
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
	{name: "Guild War: the guild skill read ready", steps: []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
	}},
	// ma-q-cooling's Q is cooling from a cast zzz never saw, its Special ready; ma-no-endurance's Q is fully
	// covered and its Special dark. Whatever the Q shows, the Special confirms the weapon, lit or dark.
	{name: "a covered Q next to a confirming Special keeps the weapon", steps: []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"ma-q-cooling", 1, active("nameless-sword")},
		{"ma-no-endurance", 1, active("nameless-sword")},
	}},
	// Strategic Sword in hand (B), then a gap like the loadout menu: a martial art neither weapon has replaces the
	// weapon in hand, and A keeps Nameless Sword.
	{name: "a loadout change after a menu replaces the weapon in hand", steps: []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"art-strategic-sword", 1.5, slots("nameless-sword", "strategic-sword", "B")},
		{"", 3, hidden},
		{"art-panacea-fan", 2, slots("nameless-sword", "panacea-fan", "B")},
	}},
	// Both weapons known, then Nameless Sword back in hand (A), the HUD up all along: a martial art neither weapon
	// has can only be a swap to the other weapon, which the loadout changed, so it replaces B and B is in hand.
	{name: "a swap to a weapon the loadout changed goes to the other slot", steps: []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"art-strategic-sword", 1.5, slots("nameless-sword", "strategic-sword", "B")},
		{"art-nameless-sword", 0.5, slots("nameless-sword", "strategic-sword", "A")},
		{"art-panacea-fan", 2.5, slots("nameless-sword", "panacea-fan", "B")},
	}},
	// The guild skill's cooldown, from frames of a match: cast at "58" (the timer follows the number once two frames
	// agree on it), a jump to "29" as Fight Again would make (the timer follows, and it's no new cast), "4", then
	// "0.7": tenths aren't used, so the timer keeps counting on its own. Then ready again.
	{name: "a guild skill cast, its timer from the number, a cut, tenths", steps: []seqStep{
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
	{name: "silenced: the weapon stays and a ready guild skill is blocked", steps: []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
		{"guild-silenced", 1.5, all(active("nameless-sword"), guildBlocked)},
		{"guild-war", 0.3, guildReady},
	}},
	// A running cooldown beats blocked: silenced after a cast, the timer keeps counting.
	{name: "silenced during a cooldown keeps the timer", steps: []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
		{"guild-cooling-full", 0.3, guildCooling(56.5, 58)},
		{"guild-silenced", 1.5, guildCooling(55, 57)},
	}},
	// Mounted, the cluster shows the mount's skills, the guild skill's spot included (a "2" there): nothing confirms
	// a weapon, so frames don't count, the HUD counts as hidden after 2 s, and the guild skill keeps its state.
	{name: "mounted: frames don't count and the guild skill keeps its state", steps: []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
		{"guild-mounted", 2.5, all(hidden, guildReady)},
		{"guild-war", 0.3, all(active("nameless-sword"), guildReady)},
	}},
	// A swap needs the other weapon on 3 counted frames in a row: flicking between the two every 0.2 s (2 frames)
	// never swaps, and a real swap still goes through.
	{name: "fast swapping back and forth never flips the weapon in hand", steps: []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"art-strategic-sword", 1.5, slots("nameless-sword", "strategic-sword", "B")},
		{"art-nameless-sword", 0.2, slots("nameless-sword", "strategic-sword", "B")},
		{"art-strategic-sword", 0.2, slots("nameless-sword", "strategic-sword", "B")},
		{"art-nameless-sword", 0.2, slots("nameless-sword", "strategic-sword", "B")},
		{"art-strategic-sword", 0.2, slots("nameless-sword", "strategic-sword", "B")},
		{"art-nameless-sword", 0.3, slots("nameless-sword", "strategic-sword", "A")},
	}},
	// Death mid-match: 15 s without the HUD hides it after 2 s, both guild skills become estimates with their timers
	// counting on, and Guild War goes on. Back, the weapon is known at once and its guild skill read again.
	{name: "death mid-match: hidden and estimated, then read again", steps: []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
		{"", 15, all(hidden, estimates, inGuildWar, guildReady)},
		{"guild-war", 0.3, all(active("nameless-sword"), guildReady, readLive)},
	}},
	// Guild War ends 3 minutes after the guild skill's own face was last seen, but only on a frame that counts: over
	// 3 minutes without the HUD (map, death) doesn't end it, and the face coming back keeps it on. Ended, no guild
	// skill state goes out; the next match starts it again, the guild skill read afresh. (art-nameless-sword shows
	// no guild skill face.)
	{name: "Guild War ends 3 minutes after its face, and the next match starts afresh", steps: []seqStep{
		{"guild-war", 1.5, active("nameless-sword")},
		{"guild-war", 0.3, guildReady},
		{"", 200, inGuildWar},
		{"guild-war", 0.3, all(inGuildWar, guildReady, readLive)},
		{"art-nameless-sword", 150, inGuildWar},
		{"art-nameless-sword", 35, notInGuildWar},
		{"guild-war", 0.5, guildReady},
	}},
	// Soulshade's and Vernal Umbrella's Specials look alike, so the Special never tells them apart; their Qs do. With
	// Vernal's Special active its Q is gone and nothing on screen tells them apart: frames don't count, the weapons
	// are kept, and Vernal's Q back is a swap again.
	{name: "two umbrellas: told apart by Q, nothing changes while Vernal's Q is gone", steps: []seqStep{
		{"art-soulshade-umbrella", 1.5, active("soulshade-umbrella")},
		{"art-vernal-umbrella", 1.5, slots("soulshade-umbrella", "vernal-umbrella", "B")},
		{"art-soulshade-umbrella", 0.5, slots("soulshade-umbrella", "vernal-umbrella", "A")},
		{"art-vernal-umbrella-special-active", 2.5, all(hidden, slots("soulshade-umbrella", "vernal-umbrella", "A"))},
		{"art-vernal-umbrella", 0.5, slots("soulshade-umbrella", "vernal-umbrella", "B")},
	}},
	// Last session's weapons only say which slot a recognized martial art goes in: Nameless Sword was in B, so it
	// goes to B, and the next one, never seen, to the empty A whatever A held last time.
	{name: "last session's slots", hint: [2]string{"strategic-sword", "nameless-sword"}, steps: []seqStep{
		{"art-nameless-sword", 1.5, slots("", "nameless-sword", "B")},
		{"art-panacea-fan", 1.5, slots("panacea-fan", "nameless-sword", "A")},
	}},
	// Real frames with the HUD hidden (the scene where the icons were) don't count either: hidden after 2 s, the
	// weapon kept, and back at once.
	{name: "real frames with the HUD hidden don't count", steps: []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"res-1080p-hud-hidden", 2.5, all(hidden, slots("nameless-sword", "", "A"))},
		{"art-nameless-sword", 0.3, active("nameless-sword")},
	}},
	// A switch to Simple display mode: the Advanced positions match nothing, so after 30 s without a counted frame
	// the engine tries the layouts again (the known one first, for 2 s) and Simple's frames count.
	{name: "a display mode change is relearned", steps: []seqStep{
		{"art-nameless-sword", 1.5, all(active("nameless-sword"), layout("advanced"))},
		{"display-simple", 36, all(active("nameless-sword"), layout("simple"))},
	}},
	// A follow-up nobody captured (Nameless Sword's Q follow-up, left out of the library here) next to a confirming
	// Special: the frame counts, and the Q is reported unmatched, for the app to save as a candidate look.
	{name: "an uncaptured follow-up next to a confirming icon", without: "art-nameless-sword-follow-up-martial", steps: []seqStep{
		{"art-nameless-sword", 1.5, active("nameless-sword")},
		{"art-nameless-sword-follow-up-martial", 0.5, all(active("nameless-sword"), unmatched(detect.SlotQ))},
	}},
}

// runSequences plays every sequence through a fresh engine, and returns how many ended as scripted. looks is the
// full library's looks, for a sequence that leaves some out. Each step is checked after its last frame; a sequence
// stops at its first wrong step.
func runSequences(dir string, lib *detect.Library, looks []detect.Look, digits []detect.GlyphTemplate, caps []captures.Capture, failf func(string, ...any)) (int, error) {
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
		seqLib := lib
		if s.without != "" {
			var kept []detect.Look
			for _, lk := range looks {
				if lk.Source != s.without {
					kept = append(kept, lk)
				}
			}
			if len(kept) == len(looks) {
				return passed, fmt.Errorf("sequence %q: no looks from %s", s.name, s.without)
			}
			seqLib = detect.NewLibrary(kept)
		}
		// A fixed clock, so every run steps through exactly the same times.
		now := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
		e := engine.New(seqLib, digits, s.hint, now)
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
			if msg := st.want(out, last); msg != "" {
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
