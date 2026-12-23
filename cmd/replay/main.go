// Command replay runs zzz's detection over the crops in testdata and prints what it read.
//
//	go run ./cmd/replay testdata          what every crop reads as
//	go run ./cmd/replay -check testdata   the CI check: fails on any wrong answer
//
// The check runs three tests. 1: every crop against the full library must read exactly as captures.json says,
// martial art and cooldown numbers. 2: each state capture with its own look removed (a state nobody captured) may
// come out unknown, never wrong. 3: with a martial art removed (a new one after a patch), its crops must come out
// unknown. It also fails if internal/icons/library.json no longer matches the crops.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/ygibiteo/zzz/internal/captures"
	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/icons"
)

type reading struct {
	c     captures.Capture
	icons map[string]*detect.Icon
}

func main() {
	check := flag.Bool("check", false, "fail on any wrong answer")
	flag.Parse()
	dir := "testdata"
	if flag.NArg() > 0 {
		dir = flag.Arg(0)
	}
	if err := run(dir, *check); err != nil {
		fmt.Fprintln(os.Stderr, "replay:", err)
		os.Exit(1)
	}
}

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
		readings = append(readings, reading{c: c, icons: captures.ReadIcons(f, l, digits)})
	}

	fmt.Println("1. Every crop against the full library")
	right := 0
	for _, r := range readings {
		res := lib.Identify(r.icons, nil)
		q, sp := r.icons[detect.SlotQ].State, r.icons[detect.SlotSpecial].State
		ok := res.Art == r.c.Expect.Art && q.Number == r.c.Expect.QNumber && sp.Number == r.c.Expect.SpecialNumber
		if !check || !ok {
			mark := "ok  "
			if !ok {
				mark = "FAIL"
				failures++
			}
			fmt.Printf("  %s %-46s %-20s want %-20s Q %s | Special %s (%s)\n",
				mark, r.c.Name, show(res.Art), show(r.c.Expect.Art), describe(q), describe(sp), res.Why)
		}
		if ok {
			right++
		}
	}
	fmt.Printf("  %d of %d as expected\n", right, len(readings))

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

	fmt.Printf("%d failures, %v\n", failures, time.Since(start).Round(time.Millisecond))
	if check && failures > 0 {
		return fmt.Errorf("%d failures", failures)
	}
	return nil
}

func show(art string) string {
	if art == "" {
		return "unknown"
	}
	return art
}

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
