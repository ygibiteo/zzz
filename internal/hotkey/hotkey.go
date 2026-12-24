// Package hotkey parses hotkeys like "Ctrl+Shift+F10" and matches them against key presses. zzz reads presses
// through Raw Input rather than RegisterHotKey, whose hotkeys don't fire while the game is in front (a game can opt
// out with RIDEV_NOHOTKEYS); so the keys also reach the game, and modifiers are matched exactly, as RegisterHotKey
// would.
package hotkey

import (
	"fmt"
	"strings"
)

// Modifiers held with a key.
type Modifiers uint8

const (
	Ctrl Modifiers = 1 << iota
	Alt
	Shift
	Win
)

// Hotkey is a key with exact modifiers.
type Hotkey struct {
	Mods Modifiers
	Key  uint16 // a Windows virtual-key code
}

// Virtual-key codes of the modifiers. Raw Input reports the generic codes; the left and right ones are there in
// case a driver sends them.
var modifierKeys = map[uint16]Modifiers{
	0x10: Shift, 0xA0: Shift, 0xA1: Shift,
	0x11: Ctrl, 0xA2: Ctrl, 0xA3: Ctrl,
	0x12: Alt, 0xA4: Alt, 0xA5: Alt,
	0x5B: Win, 0x5C: Win,
}

// keys names the keys a hotkey may use. Letters, digits and F1–F24 are added in init.
var keys = map[string]uint16{
	"Tab": 0x09, "Pause": 0x13, "Space": 0x20, "PageUp": 0x21, "PageDown": 0x22, "End": 0x23, "Home": 0x24,
	"Insert": 0x2D, "Delete": 0x2E, "ScrollLock": 0x91, "NumLock": 0x90,
	"Left": 0x25, "Up": 0x26, "Right": 0x27, "Down": 0x28,
	"Multiply": 0x6A, "Add": 0x6B, "Subtract": 0x6D, "Decimal": 0x6E, "Divide": 0x6F,
}

var names = map[uint16]string{}

func init() {
	for c := 'A'; c <= 'Z'; c++ {
		keys[string(c)] = uint16(c)
	}
	for d := '0'; d <= '9'; d++ {
		keys[string(d)] = uint16(d)
		keys["NumPad"+string(d)] = uint16(0x60 + d - '0')
	}
	for i := 1; i <= 24; i++ {
		keys[fmt.Sprintf("F%d", i)] = uint16(0x70 + i - 1)
	}
	for name, vk := range keys {
		names[vk] = name
	}
}

// Parse reads a hotkey like "F10" or "Ctrl+Shift+F10".
func Parse(s string) (Hotkey, error) {
	parts := strings.Split(s, "+")
	var h Hotkey
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if i < len(parts)-1 {
			switch strings.ToLower(p) {
			case "ctrl", "control":
				h.Mods |= Ctrl
			case "alt":
				h.Mods |= Alt
			case "shift":
				h.Mods |= Shift
			case "win":
				h.Mods |= Win
			default:
				return Hotkey{}, fmt.Errorf("%q: %q isn't Ctrl, Alt, Shift or Win", s, p)
			}
			continue
		}
		for name, vk := range keys {
			if strings.EqualFold(name, p) {
				h.Key = vk
			}
		}
		if h.Key == 0 {
			return Hotkey{}, fmt.Errorf("%q: %q isn't a key zzz can use", s, p)
		}
	}
	return h, nil
}

// String writes the hotkey the way Parse reads it.
func (h Hotkey) String() string {
	var b strings.Builder
	for _, m := range []struct {
		m Modifiers
		s string
	}{{Ctrl, "Ctrl+"}, {Alt, "Alt+"}, {Shift, "Shift+"}, {Win, "Win+"}} {
		if h.Mods&m.m != 0 {
			b.WriteString(m.s)
		}
	}
	b.WriteString(names[h.Key])
	return b.String()
}

// Matcher follows which keys are held and finds the hotkey a press completes. One goroutine owns it.
type Matcher struct {
	held  map[uint16]bool
	binds map[Hotkey]string
}

// NewMatcher matches the given hotkeys, each named by the action it triggers.
func NewMatcher(binds map[Hotkey]string) *Matcher {
	return &Matcher{held: map[uint16]bool{}, binds: binds}
}

// Down takes a key press and returns the action it triggers, or "". A held key repeats; only its first press counts.
func (m *Matcher) Down(vk uint16) string {
	if m.held[vk] {
		return ""
	}
	m.held[vk] = true
	if _, isMod := modifierKeys[vk]; isMod {
		return ""
	}
	var mods Modifiers
	for k := range m.held {
		mods |= modifierKeys[k]
	}
	return m.binds[Hotkey{Mods: mods, Key: vk}]
}

// Up takes a key release.
func (m *Matcher) Up(vk uint16) { delete(m.held, vk) }

// Reset forgets held keys, for when the app loses track of them (a sleep, a UAC prompt).
func (m *Matcher) Reset() { clear(m.held) }
