// Command replay runs zzz's detection over the crops in testdata and prints what it read.
//
//	go run ./cmd/replay testdata          what every crop reads as
//	go run ./cmd/replay -check testdata   the CI check: fails on any wrong answer
//	go run ./cmd/replay -time testdata    what each step of a frame costs at 4K, against the budget
//
// The check runs five tests. 1: every crop against the full library must read exactly as captures.json says,
// martial art, cooldown numbers and the guild skill's spot (whose own face may show only where it is expected). 2: each state capture with its own look removed (a state nobody captured) may
// come out unknown, never wrong. 3: with a martial art removed (a new one after a patch), its crops must come out
// unknown. 4: synthetic cooldown layers half and 60% over both icons of every base crop, with and without its own
// looks, may come out unknown, never wrong. 5: scripted sequences of crops through the engine and tracker (start,
// swaps, the HUD hidden, Guild War, covered icons, loadout changes) must end as scripted. It also fails if
// internal/icons/library.json no longer matches the crops.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"os"
	"time"

	"github.com/ygibiteo/zzz/internal/captures"
	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/icons"
)

// reading is one crop and its Q and Special icons as the client reads them, keyed by slot for Identify, and the
// guild skill's spot when the layout has one.
type reading struct {
	c     captures.Capture
	icons map[string]*detect.Icon
	guild *detect.State
}

func main() {
	check := flag.Bool("check", false, "fail on any wrong answer")
	timing := flag.Bool("time", false, "measure what each step of a frame costs at 4K")
	flag.Parse()
	dir := "testdata"
	if flag.NArg() > 0 {
		dir = flag.Arg(0)
	}
	// -time replaces the tests with the timing run.
	run := run
	if *timing {
		run = func(dir string, _ bool) error { return measure(dir) }
	}
	if err := run(dir, *check); err != nil {
		fmt.Fprintln(os.Stderr, "replay:", err)
		os.Exit(1)
	}
}

// run reads every crop in dir and runs the five tests. With check it prints only failures and the totals, and
// returns an error when anything failed.
func run(dir string, check bool) error {
	start := time.Now()
	digits, err := icons.Digits()
	if err != nil {
		return err
	}
	lib, err := icons.Library()
	if err != nil {
		return err
	}
	caps, err := captures.Load(dir)
	if err != nil {
		return err
	}
	failures := 0
	failf := func(format string, args ...any) {
		failures++
		fmt.Printf("  FAIL "+format+"\n", args...)
	}

	// The library is rebuilt from the crops exactly as iconlib does: a new crop, or a change to how icons are read,
	// without iconlib library afterwards shows up here.
	looks, err := captures.BuildLooks(dir, caps, digits)
	if err != nil {
		return err
	}
	built, err := icons.EncodeLibrary(looks)
	if err != nil {
		return err
	}
	if !bytes.Equal(built, icons.LibraryJSON()) {
		failf("internal/icons/library.json doesn't match the crops: run go run ./cmd/iconlib library")
	}

	var readings []reading
	for _, c := range caps {
		f, l, err := c.Frame(dir)
		if err != nil {
			return err
		}
		r := reading{c: c, icons: captures.ReadIcons(f, l, digits)}
		if l.HasGuild() {
			st := detect.ReadState(f.Img, f.Diamond(l.Guild, l.Half), digits)
			r.guild = &st
		}
		readings = append(readings, r)
	}

	// Test 1 pins detection down: every crop, whether it added a look or not, must read exactly as captures.json
	// says: the martial art, the numbers, and the guild skill's spot. It counts its own failures, since it prints
	// every line without -check.
	fmt.Println("1. Every crop against the full library")
	right := 0
	for _, r := range readings {
		res := lib.Identify(r.icons, nil)
		q, sp := r.icons[detect.SlotQ].State, r.icons[detect.SlotSpecial].State
		ok := res.Art == r.c.Expect.Art && q.Number == r.c.Expect.QNumber && sp.Number == r.c.Expect.SpecialNumber
		guild := ""
		if r.guild != nil {
			e := r.c.Expect
			face := detect.GuildFace(*r.guild)
			ok = ok && face == e.GuildFace && (e.Guild == "" || string(r.guild.Kind) == e.Guild && r.guild.Number == e.GuildNumber)
			guild = " | guild skill " + describe(*r.guild)
			if face {
				guild += ", its face"
			}
		}
		if !check || !ok {
			mark := "ok  "
			if !ok {
				mark = "FAIL"
				failures++
			}
			fmt.Printf("  %s %-46s %-20s want %-20s Q %s | Special %s%s (%s)\n",
				mark, r.c.Name, show(res.Art), show(r.c.Expect.Art), describe(q), describe(sp), guild, res.Why)
		}
		if ok {
			right++
		}
	}
	fmt.Printf("  %d of %d as expected\n", right, len(readings))

	// Test 2: a state capture adds one icon's look (a cooling, dark or follow-up face). Without that look it stands
	// in for a state nobody captured: the other icon may still pick the martial art, or nothing does; another
	// martial art would put a wrong weapon on the commander view.
	fmt.Println("2. Each state capture with its own look removed: unknown is fine, wrong is not")
	held, heldRight, heldUnknown := 0, 0, 0
	for _, r := range readings {
		if r.c.Look != detect.SlotQ && r.c.Look != detect.SlotSpecial {
			continue
		}
		held++
		name := r.c.Name
		res := lib.Identify(r.icons, func(lk detect.Look) bool { return lk.Source == name })
		switch res.Art {
		case r.c.Expect.Art:
			heldRight++
		case "":
			heldUnknown++
		default:
			failf("%s read as %s with its own look removed", name, res.Art)
		}
	}
	fmt.Printf("  %d right, %d unknown, %d wrong of %d\n", heldRight, heldUnknown, held-heldRight-heldUnknown, held)

	// Test 3: a martial art missing from the library stands in for one a game patch adds. Its crops must read as
	// unknown (readings wait), never as another martial art.
	fmt.Println("3. Each martial art removed from the library: its crops must come out unknown")
	removed, removedUnknown := 0, 0
	for _, art := range lib.Arts() {
		for _, r := range readings {
			if r.c.Expect.Art != art {
				continue
			}
			removed++
			res := lib.Identify(r.icons, func(lk detect.Look) bool { return lk.Art == art })
			if res.Art == "" {
				removedUnknown++
			} else {
				failf("%s read as %s with %s removed", r.c.Name, res.Art, art)
			}
		}
	}
	fmt.Printf("  %d unknown, %d wrong of %d\n", removedUnknown, removed-removedUnknown, removed)

	// Test 4: Identify compares a cooling icon only while it is at most half covered. 50% checks the edge it still
	// trusts; 60% checks that icons past it are left out rather than misread. Without the crop's own looks, the
	// library has never seen these icons, like a martial art after a patch.
	fmt.Println("4. Synthetic cooldown layers on both icons of every base crop: unknown is fine, wrong is not")
	for _, share := range []float64{0.5, 0.6} {
		var full, alone [3]int // right, unknown, wrong
		for _, c := range caps {
			if c.Look != "base" {
				continue
			}
			f, l, err := c.Frame(dir)
			if err != nil {
				return err
			}
			f.Img = cloneRGBA(f.Img)
			coverIcon(f.Img, f.Diamond(l.Q, l.Half), share)
			coverIcon(f.Img, f.Diamond(l.Special, l.Half), share)
			ics := captures.ReadIcons(f, l, digits)
			name, art := c.Name, c.Owner()
			tally := func(t *[3]int, res detect.Result, how string) {
				switch res.Art {
				case art:
					t[0]++
				case "":
					t[1]++
				default:
					t[2]++
					failf("%s %.0f%% covered read as %s (%s)", name, 100*share, res.Art, how)
				}
			}
			tally(&full, lib.Identify(ics, nil), "full library")
			tally(&alone, lib.Identify(ics, func(lk detect.Look) bool { return lk.Source == name }), "own looks removed")
		}
		fmt.Printf("  %.0f%% covered: full library %d right, %d unknown, %d wrong; own looks removed %d right, %d unknown, %d wrong\n",
			100*share, full[0], full[1], full[2], alone[0], alone[1], alone[2])
	}

	// Test 5: the tracker's rules over time (frames to count, swaps, the HUD hidden, Guild War), which single crops
	// can't show. See sequences.
	fmt.Println("5. Sequences of crops through the tracker, 10 frames a second")
	// The built-in looks, as the app has them (byte-quantized), for sequences that leave some out.
	builtIn, err := icons.DecodeLibrary(icons.LibraryJSON())
	if err != nil {
		return err
	}
	passed, err := runSequences(dir, lib, builtIn, digits, caps, failf)
	if err != nil {
		return err
	}
	fmt.Printf("  %d of %d sequences as expected\n", passed, len(sequences))

	fmt.Printf("%d failures, %v\n", failures, time.Since(start).Round(time.Millisecond))
	if check && failures > 0 {
		return fmt.Errorf("%d failures", failures)
	}
	return nil
}

// cloneRGBA copies an image, so the synthetic layers are drawn on a copy of the crop.
func cloneRGBA(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

// coverIcon draws a cooldown layer over the top share of an icon's height the way the game does: dark above the
// edge, the face dimmed below it (a ready face is 0.64–0.92 bright in the captures, a cooling icon's uncovered part
// 0.40–0.46). It draws no number, so test 4 checks the uncovered part alone. share is of the whole diamond's
// height; the state reader measures the inner 80% and reads it as 1.25·share − 0.125 (0.5 stays 0.5, 0.6 is 0.625).
func coverIcon(img *image.RGBA, d detect.Diamond, share float64) {
	edge := d.CY - d.Half + share*2*d.Half
	for y := int(d.CY - d.Half); y <= int(d.CY+d.Half); y++ {
		for x := int(d.CX - d.Half); x <= int(d.CX+d.Half); x++ {
			if !image.Pt(x, y).In(img.Bounds()) {
				continue
			}
			k := 0.6
			// The pixel's center is above the edge: under the layer.
			if float64(y)+0.5 < edge {
				k = 0.22
			}
			p := img.Pix[img.PixOffset(x, y):]
			for c := range 3 {
				p[c] = uint8(float64(p[c]) * k)
			}
		}
	}
}

// show is a martial art id for the report, "unknown" for none.
func show(art string) string {
	if art == "" {
		return "unknown"
	}
	return art
}

// describe is an icon's state for the report: its kind, how much is covered when cooling, and the number read.
func describe(st detect.State) string {
	s := string(st.Kind)
	if st.Kind == detect.Cooling {
		s += fmt.Sprintf(" %.0f%%", 100*st.Covered)
	}
	if st.Number != "" {
		s += fmt.Sprintf(" %q", st.Number)
	}
	return s
}
