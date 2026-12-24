package detect

import (
	"image"
	"sort"
	"strings"
)

// Slots that identify a martial art. Light, Heavy and TAB follow the weapon type or the off-hand weapon, so they
// can't. They are Look.Slot and the keys of the icon maps Identify takes.
const (
	SlotQ       = "q"
	SlotSpecial = "special"
)

// identitySlots is the order the library walks the slots in.
var identitySlots = []string{SlotQ, SlotSpecial}

// LookKind tells how a look is compared.
type LookKind string

const (
	Lit      LookKind = "lit"      // a ready face: the normal look, a follow-up, another state, an active Special
	Inactive LookKind = "inactive" // dark with light strokes: a Special waiting for its stacks
)

// Look is one way one martial art's Q or Special icon can appear, taken from one capture.
type Look struct {
	Art    string // a martial art id, as in martial-arts.json
	Slot   string // SlotQ or SlotSpecial
	Kind   LookKind
	Source string // the capture it came from
	Cells  Cells  // only Mean is used
	u      unit   // Cells as a unit, set by NewLibrary
}

// Library holds every look and, per slot, which martial arts look alike there.
type Library struct {
	looks map[string]map[string][]Look // art -> slot -> looks
	arts  []string                     // sorted
	// families[slot][art] lists the other martial arts whose icon in that slot looks nearly the same (NCC 0.85 or
	// more between two looks of the same kind): the three umbrellas' Specials, two spears' Specials. Such an icon
	// can confirm the family but never pick one member out; the other icon has to. NCC is symmetric, so families are
	// too.
	families map[string]map[string]map[string]bool
}

// NewLibrary indexes looks and works out the look-alike families.
func NewLibrary(looks []Look) *Library {
	lib := &Library{looks: map[string]map[string][]Look{}, families: map[string]map[string]map[string]bool{}}
	for _, lk := range looks {
		lk.u = toUnit(&lk.Cells)
		if lib.looks[lk.Art] == nil {
			lib.looks[lk.Art] = map[string][]Look{}
			lib.arts = append(lib.arts, lk.Art)
		}
		lib.looks[lk.Art][lk.Slot] = append(lib.looks[lk.Art][lk.Slot], lk)
	}
	sort.Strings(lib.arts)
	for _, slot := range identitySlots {
		lib.families[slot] = map[string]map[string]bool{}
		for _, a := range lib.arts {
			for _, b := range lib.arts {
				if a == b || !lib.alike(a, b, slot) {
					continue
				}
				if lib.families[slot][a] == nil {
					lib.families[slot][a] = map[string]bool{}
				}
				lib.families[slot][a][b] = true
			}
		}
	}
	return lib
}

// alike reports whether a and b have two looks of the same kind in slot that correlate at 0.85 or more.
func (lib *Library) alike(a, b, slot string) bool {
	for _, la := range lib.looks[a][slot] {
		for _, lb := range lib.looks[b][slot] {
			if la.Kind == lb.Kind && ncc(&la.Cells, &lb.Cells, &allCells) >= 0.85 {
				return true
			}
		}
	}
	return false
}

// Arts lists the martial arts in the library, sorted.
func (lib *Library) Arts() []string { return lib.arts }

// Has reports whether the library knows the martial art.
func (lib *Library) Has(art string) bool { return lib.looks[art] != nil }

// LookAlike reports whether two martial arts' icons in a slot look nearly the same, so that icon can't tell them
// apart.
func (lib *Library) LookAlike(slot, a, b string) bool { return lib.families[slot][a][b] }

// Compare scores an icon against one martial art's looks in its slot, the way Identify does, but for keeping the
// weapon in hand: a cooling icon counts while 30% of it is uncovered. ok is false when there is nothing to compare.
func (lib *Library) Compare(ic *Icon, slot, art string) (score float64, ok bool) {
	s, w := ic.score(lib.looks[art][slot], maxCoveredKeep)
	return s, w >= 0.1 && s > -1
}

// Icon is one HUD icon as read in one frame: its state and its signature at every placement.
type Icon struct {
	State State
	live  live
}

// ReadIcon reads the icon at d. digits is the HUD font; with none, no number is read.
func ReadIcon(img *image.RGBA, d Diamond, digits []GlyphTemplate) Icon {
	return readIcon(img, d, digits, nil)
}

// readIcon is ReadIcon reusing old's memory for the 125 placements.
func readIcon(img *image.RGBA, d Diamond, digits []GlyphTemplate, old *live) Icon {
	var cells []Cells
	var units []unit
	if old != nil {
		cells, units = old.cells, old.units
	}
	ic := Icon{State: ReadState(img, d, digits), live: sampleLive(img, d, cells, units)}
	ic.live.visible = visible(ic.live.center(), ic.State)
	return ic
}

// How much of a cooling icon may be covered for it to be compared. Keeping the weapon in hand only weighs your two
// weapons against each other, so 30% uncovered is enough. Picking a martial art out of all of them needs half the
// icon: with synthetic cooldown layers 60% covered, 2 of 24 martial arts missing from the library were taken for
// another (Riven Twinblades for Nameless Sword), and none at half covered.
const (
	maxCoveredKeep     = 0.7
	maxCoveredIdentify = 0.5
)

// score compares one icon with every look of one martial art's icon, the way its state allows: ready against lit
// looks; cooling against lit looks on the uncovered rows; unavailable against inactive looks as they are and lit
// looks inverted. It returns the best score and how much it weighs (0: nothing to compare).
func (ic *Icon) score(looks []Look, maxCovered float64) (float64, float64) {
	best, weight := -1.0, 0.0
	for i := range looks {
		lk := &looks[i]
		switch ic.State.Kind {
		case Ready, None:
			// None is an icon the state reader can't place (an unusual face, or no icon at all, as when Vernal
			// Umbrella's Q disappears): still compared, at a lower weight.
			if lk.Kind == Lit {
				w := 1.0
				if ic.State.Kind == None {
					w = 0.6
				}
				best, weight = max(best, ic.live.bestUnit(&lk.u)), w
			}
		case Cooling:
			// Only the uncovered cells off the number are compared, weighted by the share of the icon they make up.
			if lk.Kind == Lit && ic.State.Covered <= maxCovered {
				best, weight = max(best, ic.live.best(&lk.Cells, &ic.live.visible)), usedShare(&ic.live.visible)
			}
		case Unavailable:
			if lk.Kind == Inactive {
				best, weight = max(best, ic.live.bestUnit(&lk.u)), 0.8
			} else {
				// A dark icon is its lit look inverted (its own martial art scored 0.79–0.96 this way, others at
				// most 0.59), so the lowest correlation counts, negated.
				best, weight = max(best, -ic.live.worstUnit(&lk.u)), max(weight, 0.6)
			}
		}
	}
	return best, weight
}

// agreeMin is how well every comparable icon must match the chosen martial art (or a look-alike). It is what keeps a
// martial art missing from the library from being taken for another: tested at 0.5 (one wrong in 49) and 0.6 (none).
const agreeMin = 0.6

// ArtScore is one martial art's score on one frame.
type ArtScore struct {
	Art   string
	Score float64            // weighted over the icons that could be compared; -1 when none could
	Per   map[string]float64 // per slot, only for the icons that could be compared
}

// Result is the decision for one frame.
type Result struct {
	Art    string     // a martial art id, or "" for unknown
	Why    string     // a short reason, for the replay check's output
	Scores []ArtScore // best first
}

// Identify decides which martial art the Q and Special icons show. skip leaves out looks (to test states nobody
// captured). It accepts martial art c when:
//   - one of its icons matches one of its own looks at 0.8 or more,
//   - every icon that can be compared agrees: c's family score there is agreeMin or more,
//   - every other martial art r is ruled out by some icon: c's family score there is 0.8 or more and at least 0.2
//     ahead of r, and r isn't c's look-alike on that icon,
//   - no icon contradicts it: no martial art that isn't c's look-alike there scores 0.8 or more and over 0.1 ahead.
//
// c's family score on an icon is the best of c and its look-alikes: if Vernal's Special matches, Soulshade's could
// have looked the same, so the Special can still rule out every non-umbrella while the Q picks among the
// umbrellas. Exactly one martial art must pass, or the answer is unknown.
func (lib *Library) Identify(icons map[string]*Icon, skip func(Look) bool) Result {
	var all []ArtScore
	for _, a := range lib.arts {
		as := ArtScore{Art: a, Score: -1, Per: map[string]float64{}}
		var sum, weight float64
		for _, slot := range identitySlots {
			ic := icons[slot]
			if ic == nil {
				continue
			}
			looks := lib.looks[a][slot]
			if skip != nil {
				// Only the replay check skips looks; copying them is fine there.
				var kept []Look
				for _, lk := range looks {
					if !skip(lk) {
						kept = append(kept, lk)
					}
				}
				looks = kept
			}
			s, w := ic.score(looks, maxCoveredIdentify)
			// Under a tenth of the icon compared, or no look of a kind its state compares with: the icon says
			// nothing about a.
			if w < 0.1 || s <= -1 {
				continue
			}
			as.Per[slot] = s
			sum += s * w
			weight += w
		}
		if weight > 0 {
			as.Score = sum / weight
		}
		all = append(all, as)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Score > all[j].Score })
	art, why := lib.decide(all)
	return Result{Art: art, Why: why, Scores: all}
}

// decide applies Identify's rule to the scores and returns the one martial art that passes, or "" and why not.
// When none passes, the reason is only a hint: the last icon a candidate disagreed on or was contradicted by.
func (lib *Library) decide(all []ArtScore) (string, string) {
	byArt := map[string]ArtScore{}
	for _, r := range all {
		byArt[r.Art] = r
	}
	// familyScore is the best score on slot of c and its look-alikes there; false when c has none on that icon.
	familyScore := func(c ArtScore, slot string) (float64, bool) {
		v, ok := c.Per[slot]
		if !ok {
			return 0, false
		}
		for f := range lib.families[slot][c.Art] {
			if fv, ok := byArt[f].Per[slot]; ok {
				v = max(v, fv)
			}
		}
		return v, true
	}
	var passed []string
	why := "no icon picks one out"
	anyIcon := false
	for _, c := range all {
		own := false
		for _, slot := range identitySlots {
			if v, ok := c.Per[slot]; ok {
				anyIcon = true
				own = own || v >= 0.8
			}
		}
		if !own {
			continue
		}
		ok := true
		for _, slot := range identitySlots {
			fs, has := familyScore(c, slot)
			if !has {
				continue
			}
			if fs < agreeMin {
				ok, why = false, slot+" doesn't agree"
			}
			// A clearly better match on this icon contradicts c, unless it is c's look-alike there.
			for _, r := range all {
				rv, has := r.Per[slot]
				if has && r.Art != c.Art && !lib.families[slot][c.Art][r.Art] && rv >= 0.8 && rv > fs+0.1 {
					ok, why = false, "contradicted by "+slot
				}
			}
		}
		for _, r := range all {
			if r.Art == c.Art || !ok {
				continue
			}
			separated := false
			for _, slot := range identitySlots {
				fs, has := familyScore(c, slot)
				rv, has2 := r.Per[slot]
				// An icon c has a score on also rules out a rival that has none there (no look of a kind its state
				// compares with).
				if has && (!has2 || (!lib.families[slot][c.Art][r.Art] && fs >= 0.8 && fs-rv >= 0.2)) {
					separated = true
				}
			}
			if !separated {
				ok = false
			}
		}
		if ok {
			passed = append(passed, c.Art)
		}
	}
	switch {
	case !anyIcon:
		return "", "no icon to compare"
	case len(passed) == 1:
		return passed[0], "every rival ruled out"
	case len(passed) > 1:
		return "", "several pass: " + strings.Join(passed, ", ")
	}
	return "", why
}
