//go:build windows

package main

import (
	"context"
	"log"

	"github.com/ygibiteo/zzz/internal/hotkey"
	"github.com/ygibiteo/zzz/internal/overlay"
)

const (
	actCommander = "commander"
	actNextView  = "next-view"
	actMove      = "move"
	actSnapshot  = "snapshot"
)

type keyEvent struct {
	vk   uint16
	down bool
}

// onKey runs on the UI thread: it only hands the key over.
func (a *app) onKey(vk uint16, down bool) {
	select {
	case a.keys <- keyEvent{vk, down}:
	default:
	}
}

// sendBinds gives the hotkey worker the current hotkeys.
func (a *app) sendBinds() {
	s := a.settings()
	b := map[string]string{s.HotkeyCommander: actCommander, s.HotkeyNextView: actNextView, s.HotkeyMove: actMove, s.HotkeySnapshot: actSnapshot}
	select {
	case <-a.binds:
	default:
	}
	a.binds <- b
}

// handleKeys is the hotkey worker: it owns the matcher.
func (a *app) handleKeys(ctx context.Context) {
	m := hotkey.NewMatcher(nil)
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-a.binds:
			binds := map[hotkey.Hotkey]string{}
			for text, act := range b {
				if h, err := hotkey.Parse(text); err == nil {
					binds[h] = act
				}
			}
			m = hotkey.NewMatcher(binds)
		case k := <-a.keys:
			if !k.down {
				m.Up(k.vk)
				continue
			}
			if act := m.Down(k.vk); act != "" {
				a.action(act)
			}
		}
	}
}

// action runs a hotkey's (or the tray's) action.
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
