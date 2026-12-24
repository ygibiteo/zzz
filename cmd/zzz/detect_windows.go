//go:build windows

package main

import (
	"context"
	"log"
	"time"

	"github.com/ygibiteo/zzz/internal/applog"
	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/engine"
	"github.com/ygibiteo/zzz/internal/recorder"
	"github.com/ygibiteo/zzz/internal/settings"
	"github.com/ygibiteo/zzz/internal/win"
)

const (
	frameEvery = 100 * time.Millisecond // 10 frames a second
	slowEvery  = 5                      // 2 a second when there is nothing to read
	findEvery  = 2 * time.Second        // the game window is looked up again this often
	// Desktop Duplication sends a frame only when the screen changes, and none during a UAC prompt; a frame older
	// than this no longer counts, so a dead stream can't keep an old reading alive.
	staleFrame = 2 * time.Second
)

// detect is the detection worker: capture, the engine, the recorder. It owns all three.
func (a *app) detect(ctx context.Context) {
	eng := engine.New(a.lib, a.digits, a.settings().LastArts, time.Now())
	grab := win.NewGrabber()
	defer grab.Close()
	rec := recorder.New(a.dir)
	tick := time.NewTicker(frameEvery)
	defer tick.Stop()

	var game win.Game
	var gameOK bool
	// cluster is the last crop, kept across ticks: duplication sends a frame only when the screen changes, so a still
	// HUD is read from the crop of its last change. freshAt is when that crop was taken.
	var lastFind, freshAt time.Time
	var cluster *detect.Frame
	var lastArts [2]string
	lastUID := ""
	// n counts ticks, so slow mode reads one tick in slowEvery.
	for n := 0; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		if now.Sub(lastFind) >= findEvery {
			lastFind = now
			found, ok := win.FindGame(ctx)
			if ok != gameOK {
				log.Printf("game window %s", map[bool]string{true: "found", false: "gone"}[ok])
			}
			game, gameOK = found, ok
			a.mu.Lock()
			a.game, a.gameOK = game, gameOK
			a.mu.Unlock()
		}
		out, _ := a.output()
		readable := gameOK && !game.Minimized
		// Nothing to read: no game, the game in the background, or the HUD hidden (map, death) once the weapons are
		// known. Before that, recognizing needs 5 frames in a row within one layout's 2 s try, so full speed.
		known := out.View.Weapons[0].Art != "" || out.View.Weapons[1].Art != ""
		if (!readable || !win.Foreground(game.Hwnd) || (known && out.View.HUDHidden)) && n%slowEvery != 0 {
			continue
		}

		in := engine.Input{At: now}
		if readable {
			if err := grab.Ensure(ctx, game); err != nil {
				applog.Repeat("capture", "capture: %v", err)
			} else if grab.Next() {
				region, uidRegion, wantUID := eng.Regions(now)
				cluster, freshAt = grab.Crop(game, region, "cluster"), now
				if wantUID {
					in.UID = grab.Crop(game, uidRegion, "uid")
				}
				a.mu.Lock()
				a.region = region
				a.mu.Unlock()
			}
			if cluster != nil && now.Sub(freshAt) < staleFrame {
				in.Cluster = cluster
			}
		} else {
			// No game to read: let go of the duplication stream, which holds a GPU resource; Ensure restarts it.
			grab.Close()
			cluster = nil
		}

		// The engine steps on every tick, frame or not, so the tracker's timers and "HUD hidden" keep moving.
		out = eng.Step(in)
		var rd detect.Reading
		if out.Reading != nil {
			// The reader reuses its readings' memory on the next frame; the overlays get copies of the states.
			rd = detect.Reading{Guild: out.Reading.Guild, HasGuild: out.Reading.HasGuild,
				Q: &detect.Icon{State: out.Reading.Q.State}, Special: &detect.Icon{State: out.Reading.Special.State}}
		}
		a.mu.Lock()
		a.out, a.reading = out, rd
		a.mu.Unlock()
		a.link.SetView(out.View)

		// A UID read from the screen matters only when none is typed in Settings, which wins.
		if out.UID != lastUID {
			lastUID = out.UID
			if a.settings().UID == "" {
				log.Print("UID read from the screen")
				a.applyLink()
			}
		}
		// The weapons are saved as the next session's hint, which says which slot each goes in.
		if arts := eng.Arts(); arts != lastArts {
			lastArts = arts
			log.Printf("weapons: A %q, B %q", arts[0], arts[1])
			a.update(func(s *settings.Settings) { s.LastArts = arts })
		}
		a.record(rec, in, out, game)
	}
}

// record feeds the recorder: crops while it is on, unmatched icons always, and snapshots on demand. Only the
// skill cluster's crop is ever saved, never the UID strip.
func (a *app) record(rec *recorder.Recorder, in engine.Input, out engine.Output, game win.Game) {
	if in.Cluster == nil {
		return
	}
	// Where the crop sat in the client area, so a recording replays through the same layout positions.
	meta := recorder.Meta{At: in.At, ClientW: game.ClientW, ClientH: game.ClientH, CropX: -in.Cluster.X, CropY: -in.Cluster.Y,
		Layout: out.Layout}
	for _, w := range out.View.Weapons {
		meta.Notes = append(meta.Notes, w.Slot+" "+w.Art+" "+string(w.Status))
	}
	if a.settings().Recorder {
		if err := rec.Record(in.Cluster.Img, meta); err != nil {
			applog.Repeat("recorder", "recorder: %v", err)
		}
	} else {
		rec.Stop()
	}
	for _, slot := range out.Frame.Unmatched {
		if err := rec.Unknown(slot, in.Cluster.Img, meta); err != nil {
			applog.Repeat("unknown-icons", "saving an unmatched icon: %v", err)
		}
	}
	select {
	case <-a.snapshots:
		if path, err := rec.Snapshot(in.Cluster.Img, meta); err != nil {
			log.Printf("snapshot: %v", err)
			a.setNotice("snapshot failed: " + err.Error())
		} else {
			log.Printf("snapshot saved: %s", path)
			a.setNotice("snapshot saved")
		}
	default:
	}
}
