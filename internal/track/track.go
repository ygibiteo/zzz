// Package track turns frame readings into what a member's guild skills are doing: which weapon is in hand, each
// weapon's martial art, and each guild skill's state and timer. It follows the runtime rules of the plan:
//
//   - A frame counts only when Q or Special show one of your weapons: an icon that matches it, or a cooldown
//     number that continues that weapon's countdown. A frame that doesn't count changes nothing.
//   - A guild skill state needs 2 counted frames, a swap 3, a new or changed martial art 5 (the full rule).
//   - Unknown is never ready or cooling; a running cooldown beats "blocked"; a non-match never replaces a weapon.
//
// One goroutine owns a Tracker; it has no locks.
package track

import (
	"math"
	"strconv"
	"time"

	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/protocol"
)

const (
	stateFrames    = 2 // the same guild skill reading this many counted frames in a row
	swapFrames     = 3 // the other weapon shown this many counted frames in a row
	identifyFrames = 5 // the full rule picking the same new martial art this many frames in a row

	blockedAfter   = time.Second      // dark with no number this long, while ready, is "blocked"
	hiddenAfter    = 2 * time.Second  // no counted frame this long: HUD hidden
	notFoundAfter  = 60 * time.Second // no counted frame this long: the self chip says "HUD not found"
	guildWarFor    = 3 * time.Minute  // the guild skill not seen this long: not in Guild War any more
	fullEvery      = time.Second      // all 24 martial arts at most this often, unless one is pending
	firstCooldown  = 60 * time.Second // a cast's timer until its number is read
	castMemory     = 60 * time.Second // casts this recent travel in state, so a server restart gets them back
	numberOff      = time.Second      // a timer this far from the HUD number is corrected
	countdownSlack = 1.25             // seconds a number may be off its countdown (readings can be 0.5 s old)
	coverSlack     = 0.15             // how far the cooldown layer's edge may be from where the countdown puts it
)

// Keep-rule thresholds: an icon confirms a weapon at this score and this far ahead of the other weapon. Dark
// icons compare in negative: their own martial art scored 0.79–0.96, a hidden HUD's dark scene at most 0.60.
const (
	confirmLit  = 0.8
	confirmDark = 0.75
	confirmLead = 0.2
	// agreeMin is the score under which a lit icon matches neither weapon (as in detect.Identify).
	agreeMin = 0.6
)

const (
	slotA = 0
	slotB = 1
)

var slotNames = [2]string{"A", "B"}

// iconSlots are Q and Special, in the order of detect.Reading.Fresh.
var iconSlots = [2]string{detect.SlotQ, detect.SlotSpecial}

// status is a guild skill's state as tracked.
type status int

const (
	unknown status = iota
	ready
	cooling
	blocked
)

// obs is one frame's reading of the guild skill.
type obs int

const (
	obsNone obs = iota // nothing usable: not read, or a face the reader can't place
	obsReady
	obsCooling
	obsDark
)

type guild struct {
	st       status
	readyAt  time.Time // cooling: when it is ready again
	read     bool      // the state came from the HUD, not a timer
	lastCast time.Time

	pend     obs // the reading waiting for its next counted frame
	pendN    int
	pendAt   time.Time
	pendLast int // the last cooling number seen, -1 for none
}

// countdown is when a Q or Special cooldown ends, noted for the weapon it belongs to.
type countdown struct {
	end   time.Time
	total float64 // the full cooldown in seconds when seen from its start, 0 otherwise
	ok    bool
}

type weapon struct {
	art   string
	guild guild
	cd    [2]countdown // Q, Special
}

// Tracker follows one member's two weapons.
type Tracker struct {
	lib  *detect.Library
	w    [2]weapon
	hand int // slotA, slotB, or -1 before the first weapon is recognized
	hint [2]string

	lastCounted time.Time // the last frame that counted
	lastHUD     time.Time // the last frame with a sign of the HUD (counted, or waiting for the weapon)
	started     time.Time

	swapTo, swapN int

	pendingArt string
	pendingN   int
	lastFull   time.Time

	guildSeen   time.Time // the guild skill's own face last seen, on a counted frame
	guildSeenN  int
	inGuildWar  bool
	prevCooling [2]bool // Q and Special were cooling in the last frame with an icon reading
}

// New starts a tracker. hint is last session's martial arts in slots A and B: they only say which slot a
// recognized martial art goes in.
func New(lib *detect.Library, hint [2]string, now time.Time) *Tracker {
	t := &Tracker{lib: lib, hand: -1, hint: hint, started: now, swapTo: -1}
	for i := range t.w {
		t.w[i].guild.pendLast = -1
	}
	return t
}

// Frame is what Step reports about one frame.
type Frame struct {
	Counted   bool     // the frame counted for the weapon in hand
	Waiting   bool     // the HUD is up but Q and Special can't tell the weapon (covered, numbers unfit)
	Unmatched []string // lit icons that matched neither weapon while the other icon confirmed one
}

// evidence is what one icon says about the weapon in hand.
type evidence struct {
	who     int  // slotA, slotB, or -1
	foreign bool // a lit icon matching neither weapon
	number  int  // a cooling icon's number, -1 for none
	covered float64
}

// Step takes one frame's reading; rd is nil when no fresh frame of the game came in.
func (t *Tracker) Step(now time.Time, rd *detect.Reading) Frame {
	defer t.expire(now)
	if rd == nil {
		return Frame{}
	}
	var ev [2]evidence
	icons := [2]*detect.Icon{rd.Q, rd.Special}
	for i, ic := range icons {
		ev[i] = t.iconEvidence(iconSlots[i], ic)
	}
	defer func() {
		for i, ic := range icons {
			t.prevCooling[i] = ic.State.Kind == detect.Cooling
		}
	}()

	who, unmatched := t.byIcons(ev)
	if who < 0 {
		who = t.byCountdowns(ev, now)
	}
	numbers := ev[0].number >= 0 || ev[1].number >= 0

	if who < 0 {
		// A martial art no weapon has yet: at start, after a swap to a weapon never seen, or a loadout change.
		art, pending := t.identify(now, rd)
		switch {
		case art != "":
			who = t.assign(art, now)
		case pending || numbers:
			// The HUD is up (a martial art is being confirmed, or cooldown numbers show): wait, without dimming.
			t.lastHUD = now
			return Frame{Waiting: true}
		default:
			return Frame{}
		}
	} else {
		t.pendingArt, t.pendingN = "", 0
	}

	// A swap: the other weapon shown on a few counted frames in a row. Readings wait meanwhile.
	if t.hand >= 0 && who != t.hand {
		if who == t.swapTo {
			t.swapN++
		} else {
			t.swapTo, t.swapN = who, 1
		}
		t.lastHUD = now
		if t.swapN < swapFrames {
			return Frame{Waiting: true}
		}
		t.hand = who
		t.unseen()
	}
	t.swapTo, t.swapN = -1, 0
	if t.hand < 0 {
		t.hand = who
	}

	// After a gap (HUD hidden), guild skills are estimates until read again, so a cooldown that started unseen
	// isn't reported as a cast at the wrong time.
	if now.Sub(t.lastCounted) >= hiddenAfter {
		t.unseen()
	}
	t.lastCounted, t.lastHUD = now, now
	t.noteCountdowns(now, ev, icons)
	t.readGuild(now, rd)
	return Frame{Counted: true, Unmatched: unmatched}
}

// unseen marks both guild skills as estimates and drops half-finished readings: after a swap or a gap, the next
// reading starts fresh.
func (t *Tracker) unseen() {
	for i := range t.w {
		g := &t.w[i].guild
		g.read, g.pend, g.pendN, g.pendLast = false, obsNone, 0, -1
	}
}

// iconEvidence compares one icon with both weapons' looks (the keep rule).
func (t *Tracker) iconEvidence(slot string, ic *detect.Icon) evidence {
	e := evidence{who: -1, number: -1, covered: ic.State.Covered}
	if ic.State.Kind == detect.Cooling && ic.State.Number != "" {
		if n, err := strconv.Atoi(ic.State.Number); err == nil {
			e.number = n
		}
	}
	a, b := t.w[slotA].art, t.w[slotB].art
	var score [2]float64
	var ok [2]bool
	for i, art := range [2]string{a, b} {
		if art != "" {
			score[i], ok[i] = t.lib.Compare(ic, slot, art)
		}
	}
	need := confirmLit
	if ic.State.Kind == detect.Unavailable {
		need = confirmDark
	}
	for i := range 2 {
		j := 1 - i
		if !ok[i] || score[i] < need {
			continue
		}
		other := [2]string{a, b}[j]
		switch {
		case other == "":
			// With the other weapon unknown, an icon that has a look-alike can't vouch for this one: the other
			// weapon could be its look-alike.
			if !t.hasLookAlike(slot, [2]string{a, b}[i]) {
				e.who = i
			}
		case t.lib.LookAlike(slot, a, b):
		case !ok[j] || score[i]-score[j] >= confirmLead:
			e.who = i
		}
	}
	if e.who < 0 && ic.State.Kind == detect.Ready && (ok[0] || ok[1]) && max(score[0], score[1]) < agreeMin {
		e.foreign = true
	}
	return e
}

func (t *Tracker) hasLookAlike(slot, art string) bool {
	for _, other := range t.lib.Arts() {
		if other != art && t.lib.LookAlike(slot, art, other) {
			return true
		}
	}
	return false
}

// byIcons: one icon confirming a weapon is enough, unless the other confirms the other weapon.
func (t *Tracker) byIcons(ev [2]evidence) (int, []string) {
	who := -1
	for _, e := range ev {
		if e.who < 0 {
			continue
		}
		if who >= 0 && who != e.who {
			return -1, nil
		}
		who = e.who
	}
	if who < 0 {
		return -1, nil
	}
	var unmatched []string
	for i, e := range ev {
		if e.foreign {
			unmatched = append(unmatched, iconSlots[i])
		}
	}
	return who, unmatched
}

// byCountdowns: covered icons whose numbers all continue one weapon's countdowns show that weapon. A swap changes
// both icons at once; a misread number fits neither weapon and makes the frame wait instead.
func (t *Tracker) byCountdowns(ev [2]evidence, now time.Time) int {
	who, any := -1, false
	for i, e := range ev {
		if e.number < 0 {
			continue
		}
		any = true
		fits := -1
		for w := range t.w {
			if t.fits(t.w[w].cd[i], e, now) {
				if fits >= 0 {
					return -1 // fits both weapons: can't tell
				}
				fits = w
			}
		}
		if fits < 0 || (who >= 0 && who != fits) {
			return -1
		}
		who = fits
	}
	if !any {
		return -1
	}
	return who
}

// fits reports whether a number (and the layer's edge) continues a countdown. The HUD shows whole seconds
// counting down, so a countdown ending at end shows about end-now+0.5.
func (t *Tracker) fits(cd countdown, e evidence, now time.Time) bool {
	if !cd.ok || e.number < 0 {
		return false
	}
	left := cd.end.Sub(now).Seconds()
	if math.Abs(left-(float64(e.number)-0.5)) > countdownSlack {
		return false
	}
	// The layer covers the top share of the icon that is left of the cooldown; the state reader measures it on
	// the inner 80% of the icon, where share f shows as 1.25f-0.125.
	if cd.total > 0 && e.covered > 0 && e.covered < 1 {
		want := min(1, max(0, 1.25*left/cd.total-0.125))
		if math.Abs(e.covered-want) > coverSlack {
			return false
		}
	}
	return true
}

// identify runs the full rule over all martial arts when no icon confirms a weapon: at most once a second, but on
// every frame while a new one is waiting for its 5 frames. It returns the martial art once it has them; pending says
// one is on its way.
func (t *Tracker) identify(now time.Time, rd *detect.Reading) (art string, pending bool) {
	if t.pendingN == 0 && now.Sub(t.lastFull) < fullEvery {
		return "", false
	}
	t.lastFull = now
	res := t.lib.Identify(rd.Icons(), nil)
	if res.Art == "" {
		t.pendingArt, t.pendingN = "", 0
		return "", false
	}
	if res.Art == t.pendingArt {
		t.pendingN++
	} else {
		t.pendingArt, t.pendingN = res.Art, 1
	}
	if t.pendingN < identifyFrames {
		return "", true
	}
	t.pendingArt, t.pendingN = "", 0
	return res.Art, false
}

// assign puts a newly recognized martial art in a slot and returns the slot.
func (t *Tracker) assign(art string, now time.Time) int {
	for i := range t.w {
		if t.w[i].art == art {
			return i
		}
	}
	slot := -1
	switch {
	case t.w[slotA].art == "" && t.w[slotB].art == "":
		// The first weapon: last session's slots only say where it goes.
		slot = slotA
		if t.hint[slotB] == art {
			slot = slotB
		}
	case t.w[slotA].art == "" || t.w[slotB].art == "":
		// A weapon never seen: with two weapons, it is the empty slot.
		slot = slotA
		if t.w[slotB].art == "" {
			slot = slotB
		}
	case now.Sub(t.lastCounted) < hiddenAfter:
		// Both slots known and this is neither, with the HUD up all along: the icons changed without a menu, so it
		// is a swap to the other weapon, which the loadout changed.
		slot = 1 - max(t.hand, slotA)
	default:
		// Both slots known and this is neither, after a gap (the loadout menu): it replaces the weapon in hand.
		slot = max(t.hand, slotA)
	}
	t.w[slot] = weapon{art: art}
	t.w[slot].guild.pendLast = -1
	return slot
}

// noteCountdowns keeps the weapon in hand's Q and Special countdowns: started by a fully covered icon (a cast),
// refreshed from icons that confirm the weapon, cleared when the icon is ready again.
func (t *Tracker) noteCountdowns(now time.Time, ev [2]evidence, icons [2]*detect.Icon) {
	w := &t.w[t.hand]
	for i, ic := range icons {
		e, cd := ev[i], &w.cd[i]
		switch {
		case ic.State.Kind == detect.Ready && e.who == t.hand:
			*cd = countdown{}
		case e.number < 0:
		case t.fits(*cd, e, now):
		case e.who == t.hand:
			*cd = countdown{end: now.Add(secs(float64(e.number) - 0.5)), ok: true}
		case ic.State.Covered >= 0.9 && !t.prevCooling[i]:
			*cd = countdown{end: now.Add(secs(float64(e.number) - 0.5)), total: float64(e.number), ok: true}
		}
	}
}

// readGuild applies the guild skill's reading to the weapon in hand.
func (t *Tracker) readGuild(now time.Time, rd *detect.Reading) {
	if !rd.HasGuild {
		return
	}
	// Outside Guild War the guild skill's spot holds other things; only its own orange face, seen on 2 counted
	// frames in a row, says the member is in Guild War.
	if detect.GuildFace(rd.Guild) {
		t.guildSeenN++
		if t.guildSeenN >= stateFrames {
			t.guildSeen, t.inGuildWar = now, true
		}
	} else {
		t.guildSeenN = 0
	}
	if !t.inGuildWar {
		return
	}
	g := &t.w[t.hand].guild
	o, n := obsNone, -1
	switch rd.Guild.Kind {
	case detect.Ready:
		o = obsReady
	case detect.Cooling:
		o = obsCooling
		if v, err := strconv.Atoi(rd.Guild.Number); err == nil && rd.Guild.Number != "" {
			n = v
		}
	case detect.Unavailable:
		o = obsDark
	}
	if o == obsNone {
		return
	}
	if o == g.pend {
		g.pendN++
	} else {
		g.pend, g.pendN, g.pendAt = o, 1, now
	}
	defer func() { g.pendLast = n }()

	switch o {
	case obsReady:
		if g.pendN >= stateFrames {
			g.st, g.readyAt, g.read = ready, time.Time{}, true
		}
	case obsCooling:
		if g.pendN < stateFrames {
			return
		}
		if g.st != cooling {
			// From ready or blocked, as read on the HUD, it is a cast, timed at its first frame. A cooldown zzz
			// never saw start (at start, after a swap or a gap) is read but not reported as a cast.
			if (g.st == ready || g.st == blocked) && g.read {
				g.lastCast = g.pendAt
			}
			g.st, g.read = cooling, true
			g.readyAt = g.pendAt.Add(firstCooldown)
		}
		g.read = true
		// The number wins when the timer is off by a second or more, once two frames agree on it.
		if n >= 0 && g.pendLast >= 0 && absInt(n-g.pendLast) <= 1 {
			if target := now.Add(secs(float64(n) - 0.5)); absDur(g.readyAt.Sub(target)) >= numberOff {
				g.readyAt = target
			}
		}
	case obsDark:
		switch {
		case g.st == cooling && now.Before(g.readyAt):
			// A running cooldown beats blocked: the timer keeps counting.
		case g.st == ready || g.st == cooling:
			if now.Sub(g.pendAt) >= blockedAfter {
				g.st, g.readyAt, g.read = blocked, time.Time{}, true
			}
		}
	}
}

// expire ends timers that ran out, and Guild War after its skill has been away for a while.
func (t *Tracker) expire(now time.Time) {
	for i := range t.w {
		g := &t.w[i].guild
		if g.st == cooling && !now.Before(g.readyAt) {
			g.st, g.readyAt, g.read = ready, time.Time{}, false
		}
		for s := range t.w[i].cd {
			if cd := &t.w[i].cd[s]; cd.ok && now.Sub(cd.end) > 2*time.Second {
				*cd = countdown{}
			}
		}
	}
	if t.inGuildWar && now.Sub(t.guildSeen) > guildWarFor && now.Sub(t.lastCounted) < hiddenAfter {
		t.inGuildWar = false
		for i := range t.w {
			t.w[i].guild = guild{pendLast: -1}
		}
	}
}

// View is the tracker's state for the overlay and the server.
type View struct {
	Active     string // "A", "B" or ""
	HUDHidden  bool
	HUDFound   bool // a counted frame in the last minute (or zzz started less than a minute ago)
	InGuildWar bool
	Weapons    [2]WeaponView
}

// WeaponView is one weapon.
type WeaponView struct {
	Slot      string
	Art       string
	Status    protocol.Status
	ReadyAt   time.Time // cooling only
	Estimated bool
	LastCast  time.Time
}

// View reports the current state.
func (t *Tracker) View(now time.Time) View {
	v := View{
		HUDHidden:  now.Sub(t.lastHUD) >= hiddenAfter,
		HUDFound:   now.Sub(t.lastCounted) < notFoundAfter || now.Sub(t.started) < notFoundAfter,
		InGuildWar: t.inGuildWar,
	}
	if t.hand >= 0 {
		v.Active = slotNames[t.hand]
	}
	for i, w := range t.w {
		g := w.guild
		wv := WeaponView{Slot: slotNames[i], Art: w.art, Status: protocol.StatusUnknown, LastCast: g.lastCast}
		if t.inGuildWar && w.art != "" {
			switch g.st {
			case ready:
				wv.Status = protocol.StatusReady
			case cooling:
				wv.Status, wv.ReadyAt = protocol.StatusCooling, g.readyAt
			case blocked:
				wv.Status = protocol.StatusUnavailable
			}
		}
		wv.Estimated = i != t.hand || v.HUDHidden || !g.read
		v.Weapons[i] = wv
	}
	return v
}

// State is the view as the protocol's state message, with times relative to now.
func (v View) State(now time.Time) protocol.State {
	s := protocol.State{T: protocol.TState, Active: v.Active, HUDHidden: v.HUDHidden, InGuildWar: v.InGuildWar}
	for _, w := range v.Weapons {
		pw := protocol.Weapon{Slot: w.Slot, MartialArt: w.Art, Status: w.Status, Estimated: w.Estimated}
		if w.Status == protocol.StatusCooling {
			pw.RemainingMs = int(min(180000, max(0, w.ReadyAt.Sub(now).Milliseconds())))
		}
		if !w.LastCast.IsZero() && now.Sub(w.LastCast) < castMemory {
			pw.LastCastAgoMs = int(now.Sub(w.LastCast).Milliseconds())
		}
		s.Weapons = append(s.Weapons, pw)
	}
	return s
}

// Differs reports whether o says something new to the server: timers moving on their own don't count, but a timer
// corrected by a second or more does.
func (v View) Differs(o View) bool {
	if v.Active != o.Active || v.HUDHidden != o.HUDHidden || v.InGuildWar != o.InGuildWar {
		return true
	}
	for i := range v.Weapons {
		a, b := v.Weapons[i], o.Weapons[i]
		if a.Art != b.Art || a.Status != b.Status || a.Estimated != b.Estimated || !a.LastCast.Equal(b.LastCast) ||
			absDur(a.ReadyAt.Sub(b.ReadyAt)) >= numberOff {
			return true
		}
	}
	return false
}

// Arts is the martial arts in slots A and B, for the next session's hint.
func (t *Tracker) Arts() [2]string { return [2]string{t.w[slotA].art, t.w[slotB].art} }

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
