package main

import (
	"fmt"
	"runtime"
	"time"

	"github.com/ygibiteo/zzz/internal/captures"
	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/icons"
)

// measure times each step of the client's per-frame path on the 4K crops, one core, and estimates an average
// frame at 10 frames a second: the steady part every frame, Q and Special read again twice a second each while
// they change (a cooldown), and all 24 martial arts once a second while the icons match neither weapon.
func measure(dir string) error {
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
	var frames []detect.Frame
	var arts []string
	for _, c := range caps {
		if c.Client.H != 2160 || c.Layout != "advanced" || c.Owner() == "" {
			continue
		}
		f, _, err := c.Frame(dir)
		if err != nil {
			return err
		}
		frames, arts = append(frames, f), append(arts, c.Owner())
	}
	if len(frames) == 0 {
		return fmt.Errorf("no 4K crops in %s", dir)
	}
	l := detect.Advanced

	// cost runs step once per frame, rounds times, and returns the time and bytes allocated per call.
	cost := func(rounds int, step func(i int)) (time.Duration, uint64) {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		start := time.Now()
		for range rounds {
			for i := range frames {
				step(i)
			}
		}
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		n := uint64(rounds * len(frames))
		return elapsed / time.Duration(n), (after.TotalAlloc - before.TotalAlloc) / n
	}

	readers := make([]*detect.Reader, len(frames))
	for i := range frames {
		readers[i] = detect.NewReader(l, digits)
		readers[i].Read(frames[i], time.Now())
	}
	now := time.Now()
	steady, steadyB := cost(20, func(i int) { readers[i].Read(frames[i], now) })

	reread, rereadB := cost(5, func(i int) {
		readers[i].Reset()
		readers[i].Read(frames[i], now)
	})
	reread -= steady // Read includes the steady part

	readings := make([]detect.Reading, len(frames))
	for i := range frames {
		readings[i] = readers[i].Read(frames[i], now)
	}
	keep, keepB := cost(5, func(i int) {
		other := arts[(i+1)%len(arts)]
		for _, slot := range []string{detect.SlotQ, detect.SlotSpecial} {
			ic := readings[i].Q
			if slot == detect.SlotSpecial {
				ic = readings[i].Special
			}
			lib.Compare(ic, slot, arts[i])
			lib.Compare(ic, slot, other)
		}
	})
	full, fullB := cost(2, func(i int) { lib.Identify(readings[i].Icons(), nil) })

	fmt.Printf("Per-frame path on %d 4K crops, one core:\n", len(frames))
	fmt.Printf("  every frame: guild skill state, Q and Special signatures   %8v %8d B\n", steady, steadyB)
	fmt.Printf("  Q and Special read again (placements, state, number)     %8v %8d B\n", reread, rereadB)
	fmt.Printf("  both icons against your two weapons                      %8v %8d B\n", keep, keepB)
	fmt.Printf("  both icons against all %d martial arts                   %8v %8d B\n", len(lib.Arts()), full, fullB)
	// At 10 frames a second, during a cooldown: both icons read again and compared twice a second (2 of 10 frames).
	avg := steady + (reread+keep)*2/10
	avgB := steadyB + (rereadB+keepB)*2/10
	fmt.Printf("  average frame while cooling                              %8v %8d B   (budget 1ms, 50000 B)\n", avg, avgB)
	worst := avg + full/10
	worstB := avgB + fullB/10
	fmt.Printf("  average frame while icons match neither weapon           %8v %8d B\n", worst, worstB)
	return nil
}
