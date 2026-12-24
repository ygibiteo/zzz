// Command iconlib is the maintainer tool that turns screenshots of the game into zzz's built-in data.
//
//	go run ./cmd/iconlib crop -src ~/wwm-gvg-captures,~/Documents/wwm/apps/2t
//	    cuts the skill cluster out of every screenshot listed in testdata/captures.json into testdata/<name>.png
//	go run ./cmd/iconlib digits -src <screenshot> -client x,y,w,h -text "<the line's characters>"
//	    builds the HUD font (internal/icons/digits.json) from the UID line of a screenshot, plus a 9 from a cooldown
//	go run ./cmd/iconlib library
//	    builds internal/icons/library.json from the crops
//
// Full screenshots never go in the repo: they show the UID. Only crops of the skill cluster do, and the font's
// averaged shapes, from which no UID can be read back.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ygibiteo/zzz/internal/captures"
	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/icons"
)

// Paths from the repository's root: run iconlib from there.
const (
	testdata    = "testdata"
	libraryPath = "internal/icons/library.json"
	digitsPath  = "internal/icons/digits.json"
)

func main() {
	if len(os.Args) < 2 {
		fail(fmt.Errorf("usage: iconlib crop|digits|library [flags]"))
	}
	var err error
	switch os.Args[1] {
	case "crop":
		err = runCrop(os.Args[2:])
	case "digits":
		err = runDigits(os.Args[2:])
	case "library":
		err = runLibrary()
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fail(err)
	}
}

// fail prints err and exits with status 1.
func fail(err error) {
	fmt.Fprintln(os.Stderr, "iconlib:", err)
	os.Exit(1)
}

// runCrop cuts every capture's crop out of its full screenshot, found by file name in the -src folders, into
// testdata. The screenshots stay where they are: they show the UID.
func runCrop(args []string) error {
	fs := flag.NewFlagSet("crop", flag.ExitOnError)
	src := fs.String("src", "", "comma-separated folders holding the full screenshots")
	fs.Parse(args)
	caps, err := captures.Load(testdata)
	if err != nil {
		return err
	}
	for _, c := range caps {
		path, err := find(c.Source, strings.Split(*src, ","))
		if err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		img, err := captures.LoadPNG(path)
		if err != nil {
			return err
		}
		// The crop is in client pixels; the client area starts at (Client.X, Client.Y) in the screenshot.
		r := image.Rect(c.Client.X+c.Crop.X, c.Client.Y+c.Crop.Y, c.Client.X+c.Crop.X+c.Crop.W, c.Client.Y+c.Crop.Y+c.Crop.H)
		// Any part of the crop outside the screenshot stays transparent black.
		crop := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		for y := range r.Dy() {
			for x := range r.Dx() {
				if p := image.Pt(r.Min.X+x, r.Min.Y+y); p.In(img.Bounds()) {
					crop.Set(x, y, img.At(p.X, p.Y))
				}
			}
		}
		if err := writePNG(filepath.Join(testdata, c.Name+".png"), crop); err != nil {
			return err
		}
	}
	fmt.Printf("cropped %d screenshots into %s\n", len(caps), testdata)
	return nil
}

// find looks for a screenshot by name in dirs, in order. A leading ~/ is the home folder: the shell leaves the ones
// after a comma alone.
func find(name string, dirs []string) (string, error) {
	for _, d := range dirs {
		d = strings.TrimSpace(d)
		if strings.HasPrefix(d, "~/") {
			home, _ := os.UserHomeDir()
			d = filepath.Join(home, d[2:])
		}
		if p := filepath.Join(d, name); fileExists(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s not found in -src", name)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// writePNG writes img to path. The close error counts too: a failed write can show up only there.
func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// runDigits builds digits.json: the UID line's glyphs labelled with -text, plus a 9 from a cooldown. Each
// character's glyphs are averaged into one template, so the file holds shapes, never the line. Neither the
// screenshot nor -text is saved.
func runDigits(args []string) error {
	fs := flag.NewFlagSet("digits", flag.ExitOnError)
	src := fs.String("src", "", "a screenshot whose UID line is readable")
	client := fs.String("client", "", "where the client area sits in it: x,y,w,h")
	text := fs.String("text", "", "the line's characters, without spaces, one per glyph (it holds the UID: don't save it anywhere)")
	fs.Parse(args)
	cl, err := parseRect(*client)
	if err != nil {
		return err
	}
	img, err := captures.LoadPNG(*src)
	if err != nil {
		return err
	}
	r := detect.Frame{Img: img, ClientW: cl.W, ClientH: cl.H, X: cl.X, Y: cl.Y}.UIDRect()
	// The UID line isn't on a cooldown's dark layer.
	glyphs, _ := detect.Glyphs(img, r, false)
	labels := []rune(*text)
	if len(glyphs) < len(labels) {
		return fmt.Errorf("found %d glyphs on the line, but -text has %d characters", len(glyphs), len(labels))
	}
	templates := detect.BuildTemplates(glyphs[:len(labels)], *text)

	// No UID screenshot showed a 9; the no-Endurance capture's Q counts down from one.
	caps, err := captures.Load(testdata)
	if err != nil {
		return err
	}
	for _, c := range caps {
		if c.Name != "ma-no-endurance" {
			continue
		}
		f, l, err := c.Frame(testdata)
		if err != nil {
			return err
		}
		g, ok := detect.CooldownGlyph(f.Img, f.Diamond(l.Q, l.Half))
		if !ok {
			return fmt.Errorf("no 9 found on %s", c.Name)
		}
		templates = append(templates, detect.BuildTemplates([]detect.Glyph{g}, "9")...)
	}
	var chars []string
	for _, t := range templates {
		chars = append(chars, t.R)
	}
	out, err := json.MarshalIndent(templates, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(digitsPath, append(out, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s: %s\n", digitsPath, strings.Join(chars, " "))
	return nil
}

// parseRect reads -client: where the game's client area sits in the screenshot, as x,y,w,h in pixels.
func parseRect(s string) (captures.Rect, error) {
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return captures.Rect{}, fmt.Errorf("-client wants x,y,w,h")
	}
	var v [4]int
	for i, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return captures.Rect{}, fmt.Errorf("-client: %w", err)
		}
		v[i] = n
	}
	return captures.Rect{X: v[0], Y: v[1], W: v[2], H: v[3]}, nil
}

// runLibrary rebuilds library.json from the crops listed in captures.json. It must build it exactly as the replay
// check does, since the check fails when the bytes differ.
func runLibrary() error {
	caps, err := captures.Load(testdata)
	if err != nil {
		return err
	}
	digits, err := icons.Digits()
	if err != nil {
		return err
	}
	looks, err := captures.BuildLooks(testdata, caps, digits)
	if err != nil {
		return err
	}
	out, err := icons.EncodeLibrary(looks)
	if err != nil {
		return err
	}
	if err := os.WriteFile(libraryPath, out, 0o644); err != nil {
		return err
	}
	inactive := 0
	for _, lk := range looks {
		if lk.Kind == detect.Inactive {
			inactive++
		}
	}
	fmt.Printf("wrote %s: %d looks (%d inactive)\n", libraryPath, len(looks), inactive)
	return nil
}
