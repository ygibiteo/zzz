// Package settings holds the member's settings (settings.json in %AppData%\zzz) and serves the local settings page.
// Loading never fails: a missing or broken file gives the defaults, so an old or hand-edited file can't stop zzz.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ygibiteo/zzz/internal/hotkey"
	"github.com/ygibiteo/zzz/internal/link"
)

// Point is an overlay's top-left corner as shares of the game's client area, so it follows the window and the
// resolution.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Settings is settings.json. Every field has a default, so older files keep loading. Chip and Commander change only
// by dragging in move mode or by "Reset positions": saving the page never writes them.
type Settings struct {
	ServerAddress string `json:"serverAddress"` // as typed; link.Address turns it into the URL zzz connects to
	// Password is encrypted for the Windows account (DPAPI) and base64-encoded; never plain text on disk.
	Password string `json:"password,omitempty"`
	Name     string `json:"name"`          // what commanders see, 1–24 characters
	Squad    int    `json:"squad"`         // 1–8, or 0 for none
	UID      string `json:"uid,omitempty"` // typed only when reading it off the screen fails

	ShowChip  bool  `json:"showChip"`
	Size      int   `json:"size"`    // percent, 75–150
	Opacity   int   `json:"opacity"` // percent, 50–100
	Chip      Point `json:"chip"`
	Commander Point `json:"commander"`

	// Hotkeys as hotkey.Parse reads them ("Ctrl+Shift+F10"), each used once.
	HotkeyCommander string `json:"hotkeyCommander"`
	HotkeyNextView  string `json:"hotkeyNextView"`
	HotkeyMove      string `json:"hotkeyMove"`
	HotkeySnapshot  string `json:"hotkeySnapshot"`

	// Troubleshooting, also switched from the tray.
	DebugBoxes bool `json:"debugBoxes"`
	Recorder   bool `json:"recorder"`

	// LastArts is last session's martial arts in slots A and B: a hint for which slot is which.
	LastArts [2]string `json:"lastArts"`
}

// Default positions: the chip above the skill cluster, clear of it in both display modes even with three lines
// (Simple mode's Special starts at y 0.76), the commander view on the right side between the top-right icons and the
// Mystic Skill wheels (x 74–98%, y 12–50%).
var (
	DefaultChip      = Point{0.745, 0.70}
	DefaultCommander = Point{0.74, 0.12}
)

// Defaults is a first run's settings.
func Defaults() Settings {
	return Settings{
		ShowChip: true, Size: 100, Opacity: 90, Chip: DefaultChip, Commander: DefaultCommander,
		HotkeyCommander: "F10", HotkeyNextView: "Shift+F10", HotkeyMove: "Ctrl+F10", HotkeySnapshot: "Ctrl+Shift+F10",
	}
}

// Load reads settings.json, falling back to the defaults for a missing file or any field out of range. A file that
// can't be read as JSON is kept next to it as settings.json.broken.
func Load(path string) Settings {
	s := Defaults()
	data, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	// Decoding over the defaults keeps them for every field the file lacks.
	if err := json.Unmarshal(data, &s); err != nil {
		// Kept so the member's settings aren't lost: the next save replaces settings.json.
		os.WriteFile(path+".broken", data, 0o600)
		return Defaults()
	}
	return s.Normalize()
}

// Save writes settings.json atomically, so a crash mid-write can't leave half a file.
func (s Settings) Save(path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Write a temporary file, then rename it over settings.json: the rename replaces the file in one step. Callers
	// must not run two saves at once, since they share the temporary file.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Normalize puts every field back in range: a field out of range takes its default (squad, name and UID become
// empty). It doesn't check for duplicate hotkeys; Check does, for the page.
func (s Settings) Normalize() Settings {
	d := Defaults()
	if s.Size < 75 || s.Size > 150 {
		s.Size = d.Size
	}
	if s.Opacity < 50 || s.Opacity > 100 {
		s.Opacity = d.Opacity
	}
	if s.Squad < 0 || s.Squad > 8 {
		s.Squad = 0
	}
	if CheckName(s.Name) != nil {
		s.Name = ""
	}
	if s.UID != "" && CheckUID(s.UID) != nil {
		s.UID = ""
	}
	// A corner outside 0–98% of the client area would put the overlay (nearly) out of the window, where it can't be
	// seen or dragged back. Such points are marked here and given their own overlay's default below.
	for _, p := range []*Point{&s.Chip, &s.Commander} {
		if p.X < 0 || p.X > 0.98 || p.Y < 0 || p.Y > 0.98 {
			*p = Point{-1, -1}
		}
	}
	if s.Chip.X < 0 {
		s.Chip = d.Chip
	}
	if s.Commander.X < 0 {
		s.Commander = d.Commander
	}
	for _, h := range []struct{ v, def *string }{
		{&s.HotkeyCommander, &d.HotkeyCommander}, {&s.HotkeyNextView, &d.HotkeyNextView},
		{&s.HotkeyMove, &d.HotkeyMove}, {&s.HotkeySnapshot, &d.HotkeySnapshot},
	} {
		if _, err := hotkey.Parse(*h.v); err != nil {
			*h.v = *h.def
		}
	}
	return s
}

// Check reports the first problem with settings typed on the page, in words for the page.
func (s Settings) Check() error {
	// An empty address is allowed: the member may not have one from the guild's host yet.
	if s.ServerAddress != "" {
		if _, err := link.Address(s.ServerAddress); err != nil {
			return err
		}
	}
	if err := CheckName(s.Name); err != nil {
		return err
	}
	if s.Squad < 0 || s.Squad > 8 {
		return errors.New("squad: none, or 1 to 8")
	}
	if s.UID != "" {
		if err := CheckUID(s.UID); err != nil {
			return err
		}
	}
	if s.Size < 75 || s.Size > 150 {
		return errors.New("size: 75% to 150%")
	}
	if s.Opacity < 50 || s.Opacity > 100 {
		return errors.New("opacity: 50% to 100%")
	}
	// Compared parsed, so "ctrl+f10" and "Ctrl+F10" count as the same hotkey.
	seen := map[hotkey.Hotkey]bool{}
	for _, h := range []string{s.HotkeyCommander, s.HotkeyNextView, s.HotkeyMove, s.HotkeySnapshot} {
		k, err := hotkey.Parse(h)
		if err != nil {
			return err
		}
		if seen[k] {
			return fmt.Errorf("%s is used twice", h)
		}
		seen[k] = true
	}
	return nil
}

// CheckName: 1 to 24 characters, what commanders see. The server refuses the same names (control characters too),
// so a bad one is caught here rather than at connect time. Spaces around the name don't count, as on the server.
func CheckName(name string) error {
	n := utf8.RuneCountInString(strings.TrimSpace(name))
	if n < 1 || n > 24 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errors.New("name: 1 to 24 characters")
	}
	return nil
}

// CheckUID: 8 to 12 digits.
func CheckUID(uid string) error {
	if len(uid) < 8 || len(uid) > 12 || strings.Trim(uid, "0123456789") != "" {
		return errors.New("UID: 8 to 12 digits")
	}
	return nil
}
