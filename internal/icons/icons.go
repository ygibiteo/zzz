// Package icons holds the data built into zzz: the library of icon looks, the HUD font's digit shapes, and the
// martial arts. library.json and digits.json are made by cmd/iconlib; edit martial-arts.json by hand.
package icons

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/ygibiteo/zzz/internal/detect"
)

//go:embed library.json
var libraryJSON []byte

//go:embed digits.json
var digitsJSON []byte

//go:embed martial-arts.json
var martialArtsJSON []byte

// LookJSON is one look as stored: its 24×24 signature quantized to bytes and base64-encoded.
type LookJSON struct {
	Art    string `json:"art"`
	Slot   string `json:"slot"`
	Kind   string `json:"kind"`
	Source string `json:"source"`
	Mean   string `json:"mean"`
}

// LibraryFile is library.json.
type LibraryFile struct {
	Grid  int        `json:"grid"`
	Looks []LookJSON `json:"looks"`
}

// EncodeLibrary turns looks into library.json.
func EncodeLibrary(looks []detect.Look) ([]byte, error) {
	f := LibraryFile{Grid: detect.Grid}
	for _, lk := range looks {
		b := make([]byte, len(lk.Cells.Mean))
		for i, v := range lk.Cells.Mean {
			b[i] = byte(min(255, max(0, int(v*255+0.5))))
		}
		f.Looks = append(f.Looks, LookJSON{Art: lk.Art, Slot: lk.Slot, Kind: string(lk.Kind), Source: lk.Source, Mean: base64.StdEncoding.EncodeToString(b)})
	}
	out, err := json.MarshalIndent(f, "", "  ")
	return append(out, '\n'), err
}

// DecodeLibrary reads library.json.
func DecodeLibrary(data []byte) ([]detect.Look, error) {
	var f LibraryFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("library.json: %w", err)
	}
	if f.Grid != detect.Grid {
		return nil, fmt.Errorf("library.json: grid %d, want %d", f.Grid, detect.Grid)
	}
	var looks []detect.Look
	for _, j := range f.Looks {
		b, err := base64.StdEncoding.DecodeString(j.Mean)
		if err != nil || len(b) != detect.Grid*detect.Grid {
			return nil, fmt.Errorf("library.json: bad signature for %s %s (%s)", j.Art, j.Slot, j.Source)
		}
		lk := detect.Look{Art: j.Art, Slot: j.Slot, Kind: detect.LookKind(j.Kind), Source: j.Source}
		for i, v := range b {
			lk.Cells.Mean[i] = float32(v) / 255
		}
		looks = append(looks, lk)
	}
	return looks, nil
}

// Library is the built-in library of looks.
func Library() (*detect.Library, error) {
	looks, err := DecodeLibrary(libraryJSON)
	if err != nil {
		return nil, err
	}
	return detect.NewLibrary(looks), nil
}

// LibraryJSON is the built-in library.json, for checking that it is up to date.
func LibraryJSON() []byte { return libraryJSON }

// Digits is the HUD font: 0–9, plus "I" and "D" from the UID line.
func Digits() ([]detect.GlyphTemplate, error) {
	var out []detect.GlyphTemplate
	if err := json.Unmarshal(digitsJSON, &out); err != nil {
		return nil, fmt.Errorf("digits.json: %w", err)
	}
	return out, nil
}

// MartialArt is one of the game's martial arts and what its Guild War skill does.
type MartialArt struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"` // Protect, Heal, Anti-heal, Control, Damage or Move
}

// MartialArts lists every martial art.
func MartialArts() ([]MartialArt, error) {
	var out []MartialArt
	if err := json.Unmarshal(martialArtsJSON, &out); err != nil {
		return nil, fmt.Errorf("martial-arts.json: %w", err)
	}
	return out, nil
}
