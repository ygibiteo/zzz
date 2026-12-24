// Package engine turns captured frames into the tracker's view. It picks the display mode's layout, reads every
// frame with that layout's reader, reads the UID until it is sure of it, and feeds the tracker. It is plain Go, so
// recordings replay through it on any OS; the Windows layer only supplies frames.
package engine

import (
	"time"

	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/track"
)

const (
	// While no layout is known, each one is tried this long in turn.
	tryLayoutFor = 2 * time.Second
	// A known layout with no counted frame this long is tried again against the others (the member changed the
	// display mode). Death or the map also stop frames counting; a wrong guess only costs one try.
	relearnAfter = 30 * time.Second
	// The UID is read once a second until the same one is read 3 times in a row, then once a minute in case
	// another account logs in.
	uidEvery     = time.Second
	uidRecheck   = time.Minute
	uidAgreement = 3
)

// Region is a part of the client area as shares: x0, y0, x1, y1.
type Region [4]float64

// Crop regions around the skill cluster, with room for the placements' shifts. The union is used until the
// layout is known.
var (
	advancedRegion = Region{0.74, 0.82, 0.88, 0.965}
	simpleRegion   = Region{0.76, 0.74, 0.88, 0.90}
	unionRegion    = Region{0.74, 0.74, 0.88, 0.965}
	uidRegion      = Region{detect.UIDStrip[0], detect.UIDStrip[1], detect.UIDStrip[2], detect.UIDStrip[3]}
)

// Input is one frame: the cluster region (nil when no fresh frame came in) and, when asked for, the UID strip.
type Input struct {
	At      time.Time
	Cluster *detect.Frame
	UID     *detect.Frame
}

// Output is what the engine knows after a frame.
type Output struct {
	View    track.View
	Frame   track.Frame
	Layout  string // "advanced", "simple", or "" while unknown
	UID     string // the UID read from the screen, once sure
	Reading *detect.Reading
}

// Engine is owned by one goroutine.
type Engine struct {
	digits  []detect.GlyphTemplate
	readers []*detect.Reader // one per layout, in detect.Layouts order: each keeps its own last readings
	layout  int              // index in detect.Layouts; -1 while unknown
	trying  int              // while unknown: the layout being tried, since tried
	tried   time.Time
	read    time.Time // the last frame read, so a try's time only runs while frames come in
	tracker *track.Tracker

	lastCounted time.Time
	uid, cand   string // uid once sure; cand is the last UID read, read candN times in a row
	candN       int
	lastUID     time.Time // the last time the UID strip was read
}

// New starts an engine. hint is last session's martial arts in slots A and B.
func New(lib *detect.Library, digits []detect.GlyphTemplate, hint [2]string, now time.Time) *Engine {
	e := &Engine{digits: digits, layout: -1, tried: now, tracker: track.New(lib, hint, now)}
	for _, l := range detect.Layouts {
		e.readers = append(e.readers, detect.NewReader(l, digits))
	}
	return e
}

// Regions says what the capture should copy for the next frame: the cluster always, the UID strip when wantUID.
// Copying only these small regions, not the whole screen, keeps a frame cheap.
func (e *Engine) Regions(now time.Time) (cluster, uid Region, wantUID bool) {
	switch {
	case e.layout < 0:
		cluster = unionRegion
	case detect.Layouts[e.layout].Name == detect.Simple.Name:
		cluster = simpleRegion
	default:
		cluster = advancedRegion
	}
	every := uidEvery
	if e.uid != "" {
		every = uidRecheck
	}
	return cluster, uidRegion, now.Sub(e.lastUID) >= every
}

// Step reads one frame.
func (e *Engine) Step(in Input) Output {
	now := in.At
	if in.UID != nil {
		e.readUID(in.UID, now)
	}
	var rd *detect.Reading
	if in.Cluster != nil {
		r := e.readers[e.current(now)]
		reading := r.Read(*in.Cluster, now)
		rd = &reading
	}
	fr := e.tracker.Step(now, rd)
	if fr.Counted {
		// A counted frame means the icons matched a weapon, which only the right layout's positions can do.
		e.lastCounted = now
		if e.layout < 0 {
			e.layout = e.trying
		}
	} else if e.layout >= 0 && now.Sub(e.lastCounted) >= relearnAfter {
		// Trying again starts from the layout that was known: it gets the first 2 s.
		e.layout, e.tried = -1, now
	}
	out := Output{View: e.tracker.View(now), Frame: fr, UID: e.uid, Reading: rd}
	if e.layout >= 0 {
		out.Layout = detect.Layouts[e.layout].Name
	}
	return out
}

// current is the layout to read this frame with: the known one, or the next to try.
func (e *Engine) current(now time.Time) int {
	if e.layout >= 0 {
		return e.layout
	}
	// No frames for a while (a minimized game, a still screen, the start): the layout being tried gets its whole
	// turn again, so after a long pause the known layout is read first rather than its turn having run out unused.
	if now.Sub(e.read) > tryLayoutFor {
		e.tried = now
	}
	e.read = now
	if now.Sub(e.tried) >= tryLayoutFor {
		// The next layout's reader may hold readings from its last turn, seconds ago: read every icon afresh.
		e.trying, e.tried = (e.trying+1)%len(e.readers), now
		e.readers[e.trying].Reset()
	}
	return e.trying
}

// readUID accepts a UID read the same way several times in a row: a misread one would put the member under
// someone else's name.
func (e *Engine) readUID(f *detect.Frame, now time.Time) {
	e.lastUID = now
	uid, ok := detect.ReadUID(*f, e.digits)
	if !ok {
		return
	}
	if uid == e.cand {
		e.candN++
	} else {
		e.cand, e.candN = uid, 1
	}
	if e.candN >= uidAgreement {
		e.uid = uid
	}
}

// Arts is the martial arts in slots A and B, saved as the next session's hint.
func (e *Engine) Arts() [2]string { return e.tracker.Arts() }

// CropRect turns a region into pixels of a client area of the given size, rounding outward so the crop always holds
// the whole region.
func CropRect(r Region, clientW, clientH int) (x0, y0, x1, y1 int) {
	return int(r[0] * float64(clientW)), int(r[1] * float64(clientH)),
		int(r[2]*float64(clientW) + 0.999), int(r[3]*float64(clientH) + 0.999)
}
