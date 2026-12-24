//go:build windows

package main

import (
	"context"
	"log"

	"github.com/ygibiteo/zzz/internal/hotkey"
	"github.com/ygibiteo/zzz/internal/overlay"
	"github.com/ygibiteo/zzz/internal/win"
)

// The actions hotkeys (and the tray) trigger.
const (
	actCommander = "commander" // show or hide the commander view
	actNextView  = "next-view" // the commander view's next page
	actMove      = "move"      // move mode on or off
	actSnapshot  = "snapshot"  // save the next frame's crop for a bug report
)

// keyEvent is one Raw Input key press or release; vk is the Windows virtual-key code.
type keyEvent struct {
	vk   uint16
	down bool
}

// onKey runs on the UI thread: it only hands the key over, and drops it rather than wait when the worker is behind.
func (a *app) onKey(vk uint16, down bool) {
	select {
	case a.keys <- keyEvent{vk, down}:
	default:
	}
}

// rebind tells the hotkey worker the hotkeys may have changed. It never blocks: one pending signal is enough.
func (a *app) rebind() {
	select {
	case a.rebinds <- struct{}{}:
	default:
	}
}

// matcher builds a matcher for the hotkeys in settings.
func (a *app) matcher() *hotkey.Matcher {
	s := a.settings()
	binds := map[hotkey.Hotkey]string{}
	for text, act := range map[string]string{s.HotkeyCommander: actCommander, s.HotkeyNextView: actNextView,
		s.HotkeyMove: actMove, s.HotkeySnapshot: actSnapshot} {
		if h, err := hotkey.Parse(text); err == nil {
			binds[h] = act
		}
	}
	return hotkey.NewMatcher(binds)
}

// handleKeys is the hotkey worker: it owns the matcher, built from settings when it starts (again, after a crash)
// and whenever they change.
func (a *app) handleKeys(ctx context.Context) {
	m := a.matcher()
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.rebinds:
			m = a.matcher()
		case k := <-a.keys:
			// Releases matter too: the matcher tracks which modifiers are held.
			if !k.down {
				m.Up(k.vk)
				continue
			}
			// Modifiers whose release went to another desktop are let go before this press is matched.
			m.Sync(win.KeyDown)
			if act := m.Down(k.vk); act != "" {
				a.action(act)
			}
		}
	}
}

// action runs a hotkey's (or the tray's) action. It may wait for the UI thread (SetMovable), so it runs on the
// hotkey worker or the tray's goroutine, never on the UI thread.
func (a *app) action(act string) {
	switch act {
	case actCommander:
		a.mu.Lock()
		a.commanderOn = !a.commanderOn
		on := a.commanderOn
		a.mu.Unlock()
		a.link.SetWatch(on)
	case actNextView:
		a.mu.Lock()
		a.view = (a.view + 1) % overlay.Views
		a.mu.Unlock()
	case actMove:
		a.mu.Lock()
		a.moving = !a.moving
		moving := a.moving
		a.mu.Unlock()
		a.chip.SetMovable(moving)
		a.commander.SetMovable(moving)
		// The commander view's roster stream starts with it shown, so it has content to drag.
		if moving {
			a.link.SetWatch(true)
		} else {
			a.mu.Lock()
			on := a.commanderOn
			a.mu.Unlock()
			a.link.SetWatch(on)
		}
	case actSnapshot:
		a.snapshot()
	default:
		log.Printf("unknown action %q", act)
	}
}
