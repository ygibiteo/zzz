//go:build windows

package main

import (
	"context"
	"image"
	"time"

	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/engine"
	"github.com/ygibiteo/zzz/internal/overlay"
	"github.com/ygibiteo/zzz/internal/settings"
	"github.com/ygibiteo/zzz/internal/win"
)

// renderEvery: overlays redraw 4 times a second, enough for countdowns in whole seconds.
const renderEvery = 250 * time.Millisecond

// render is the overlay worker: it draws the chip, the commander view and the debug boxes and hands them to the UI
// thread. Overlays follow the game window and hide while it is gone or minimized.
func (a *app) render(ctx context.Context) {
	tick := time.NewTicker(renderEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		s := a.settings()
		out, rd := a.output()
		a.mu.Lock()
		game, gameOK, commanderOn, view, moving, region := a.game, a.gameOK, a.commanderOn, a.view, a.moving, a.region
		a.mu.Unlock()
		// Overlays are topmost: over another app (the settings page, a browser) they'd be in the way. Move mode
		// keeps them, since dragging may happen with another window in front.
		if !gameOK || game.Minimized || game.ClientH == 0 || (!win.Foreground(game.Hwnd) && !moving) {
			a.chip.Hide()
			a.commander.Hide()
			a.debugBox.Hide()
			continue
		}
		scale := overlay.Scale(game.ClientH, s.Size)
		opacity := float64(s.Opacity) / 100
		// at turns a saved position (shares of the client area) into screen pixels, so overlays follow the window.
		at := func(p settings.Point) (int, int) {
			return game.ClientX + int(p.X*float64(game.ClientW)), game.ClientY + int(p.Y*float64(game.ClientH))
		}
		st := a.link.Status()

		if s.ShowChip || moving {
			in := overlay.ChipInput{Online: st.Online, Link: st.Text, Active: out.View.Active, Notes: a.notes(now)}
			for i, w := range out.View.Weapons {
				in.Weapons[i] = overlay.ChipArm{Art: w.Art, Status: overlay.WeaponStatus(w.Status, w.ReadyAt.Sub(now), w.Estimated)}
			}
			x, y := at(s.Chip)
			a.chip.Show(swapped(overlay.Chip(in, a.arts, scale, opacity)), x, y)
		} else {
			a.chip.Hide()
		}

		if commanderOn || moving {
			r := a.link.Roster()
			x, y := at(s.Commander)
			// MaxH stops the list at 95% of the game's height, whatever the guild's size; the rest is cut. A view
			// dragged that low still gets a fifth of the height, so it stays visible and can be dragged back.
			in := overlay.CommanderInput{Members: r.Members, Casts: r.Casts, Offset: r.Offset, Now: now, View: view,
				Online: st.Online, Link: st.Text, Received: r.Received,
				Hint: s.HotkeyCommander + " hide · " + s.HotkeyNextView + " view",
				MaxH: max(game.ClientH/5, game.ClientY+game.ClientH*95/100-y)}
			a.commander.Show(swapped(overlay.Commander(in, a.arts, scale, opacity)), x, y)
		} else {
			a.commander.Hide()
		}

		// The debug boxes cover the crop zzz reads, drawn at the crop's own place on screen; nothing until a first
		// crop is taken.
		if s.DebugBoxes && region != (engine.Region{}) {
			x0, y0, x1, y1 := engine.CropRect(region, game.ClientW, game.ClientH)
			var lines []string
			for _, w := range out.View.Weapons {
				line := w.Slot + " " + w.Art + " " + overlay.WeaponStatus(w.Status, w.ReadyAt.Sub(now), w.Estimated)
				if w.Slot == out.View.Active {
					line += " (in hand)"
				}
				lines = append(lines, line)
			}
			l := layoutOf(out.Layout)
			in := overlay.DebugInput{Layout: l, ClientW: game.ClientW, ClientH: game.ClientH,
				Region: image.Rect(x0, y0, x1, y1), Lines: lines}
			if rd.Q != nil {
				in.Reading = &rd
			}
			a.debugBox.Show(swapped(overlay.Debug(in, scale)), game.ClientX+x0, game.ClientY+y0)
		} else {
			a.debugBox.Hide()
		}
	}
}

// layoutOf is the layout to draw the debug boxes for: Advanced while none is known.
func layoutOf(name string) detect.Layout {
	if l, ok := detect.LayoutByName(name); ok {
		return l
	}
	return detect.Advanced
}

// swapped turns an overlay drawing into the BGRA a layered window takes, in place: each drawing is new, so nothing
// else holds it.
func swapped(img *image.RGBA) *image.RGBA {
	overlay.Swap(img)
	return img
}

// onMoved saves an overlay's new place after the member dragged it, as shares of the client area.
func (a *app) onMoved(o *win.Overlay, x, y int) {
	a.mu.Lock()
	game, ok := a.game, a.gameOK
	a.mu.Unlock()
	if !ok || game.ClientW == 0 || game.ClientH == 0 {
		return
	}
	p := settings.Point{X: float64(x-game.ClientX) / float64(game.ClientW), Y: float64(y-game.ClientY) / float64(game.ClientH)}
	// The debug boxes are never movable: they sit on the crop they show.
	if o != a.chip && o != a.commander {
		return
	}
	// The UI thread called this; saving touches the disk, so it happens elsewhere.
	go a.update(func(s *settings.Settings) {
		if o == a.chip {
			s.Chip = p
		} else {
			s.Commander = p
		}
	})
}
