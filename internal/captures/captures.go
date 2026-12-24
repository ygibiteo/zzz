// Package captures loads the crops in testdata/: the skill cluster cut from screenshots of the game, with what each
// one should read as. The library of looks is built from them, and the replay check tests against them.
package captures

import (
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"

	"github.com/ygibiteo/zzz/internal/detect"
)

// Rect is a rectangle in pixels.
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Capture is one crop and what it should read as.
type Capture struct {
	Name string `json:"name"` // the crop is <name>.png
	// Source is the full screenshot the crop was cut from. Full screenshots stay on the maintainer's machine:
	// they show the UID.
	Source string `json:"source"`
	// Client is where the game's client area sits in the source screenshot (its title bar and borders, if any).
	Client Rect `json:"client"`
	// Crop is the part of the client area kept, in client pixels: the skill cluster with a margin, never the UID.
	Crop   Rect   `json:"crop"`
	Layout string `json:"layout"` // advanced or simple
	// Art is the martial art in hand, which owns the capture's looks. Empty means Expect.Art. It differs when
	// nothing on screen can tell the martial art apart (Vernal Umbrella's active Special, with its Q gone), so
	// the expected reading is unknown even though the look is Vernal's.
	Art string `json:"art,omitempty"`
	// Look is what the capture adds to the library: "base" (Q and Special), "q" or "special" (a state of that
	// icon), or "" (nothing; a test only).
	Look   string `json:"look,omitempty"`
	Expect Expect `json:"expect"`
}

// Owner is the martial art the capture's looks belong to.
func (c Capture) Owner() string {
	if c.Art != "" {
		return c.Art
	}
	return c.Expect.Art
}

// Expect is what the replay check requires. QNumber and SpecialNumber are the cooldown numbers each icon must read
// as, exactly: empty means no number.
type Expect struct {
	Art           string `json:"art"` // a martial art id, or "" when nothing on screen can tell
	QNumber       string `json:"qNumber,omitempty"`
	SpecialNumber string `json:"specialNumber,omitempty"`
	// Guild, when set, is the state the guild skill's spot must read as (ready, cooling, unavailable, none), with
	// GuildNumber its number. GuildFace says whether the spot shows the guild skill's own face (detect.GuildFace);
	// it is checked on every crop whose layout has the spot, so anything else that shows there must not pass.
	Guild       string `json:"guild,omitempty"`
	GuildNumber string `json:"guildNumber,omitempty"`
	GuildFace   bool   `json:"guildFace,omitempty"`
}

// Load reads captures.json in dir (testdata/ in this repository).
func Load(dir string) ([]Capture, error) {
	b, err := os.ReadFile(filepath.Join(dir, "captures.json"))
	if err != nil {
		return nil, err
	}
	var out []Capture
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("captures.json: %w", err)
	}
	return out, nil
}

// Frame loads the capture's crop from dir, as a frame of the full client area: the crop starts inside it, so the
// client area's corner sits at minus the crop's offset.
func (c Capture) Frame(dir string) (detect.Frame, detect.Layout, error) {
	layout, ok := detect.LayoutByName(c.Layout)
	if !ok {
		return detect.Frame{}, detect.Layout{}, fmt.Errorf("%s: unknown layout %q", c.Name, c.Layout)
	}
	img, err := LoadPNG(filepath.Join(dir, c.Name+".png"))
	if err != nil {
		return detect.Frame{}, detect.Layout{}, err
	}
	return detect.Frame{Img: img, ClientW: c.Client.W, ClientH: c.Client.H, X: -c.Crop.X, Y: -c.Crop.Y}, layout, nil
}

// ReadIcons reads the Q and Special icons of a frame, keyed by slot (detect.SlotQ, detect.SlotSpecial).
func ReadIcons(f detect.Frame, l detect.Layout, digits []detect.GlyphTemplate) map[string]*detect.Icon {
	q := detect.ReadIcon(f.Img, f.Diamond(l.Q, l.Half), digits)
	sp := detect.ReadIcon(f.Img, f.Diamond(l.Special, l.Half), digits)
	return map[string]*detect.Icon{detect.SlotQ: &q, detect.SlotSpecial: &sp}
}

// BuildLooks makes the library's looks: both icons of every "base" capture, and the named icon of every state
// capture. An icon that reads unavailable is an inactive look (a Special waiting for its stacks); everything else
// is lit, including Everspring's red Q and Museflow's gold Special, which are their normal looks.
func BuildLooks(dir string, caps []Capture, digits []detect.GlyphTemplate) ([]detect.Look, error) {
	var looks []detect.Look
	for _, c := range caps {
		var slots []string
		switch c.Look {
		case "":
			continue
		case "base":
			slots = []string{detect.SlotQ, detect.SlotSpecial}
		case detect.SlotQ, detect.SlotSpecial:
			slots = []string{c.Look}
		default:
			return nil, fmt.Errorf("%s: unknown look %q", c.Name, c.Look)
		}
		if c.Owner() == "" {
			return nil, fmt.Errorf("%s: a look needs a martial art: set art or expect.art", c.Name)
		}
		f, l, err := c.Frame(dir)
		if err != nil {
			return nil, err
		}
		for _, slot := range slots {
			p := l.Q
			if slot == detect.SlotSpecial {
				p = l.Special
			}
			d := f.Diamond(p, l.Half)
			st := detect.ReadState(f.Img, d, digits)
			kind := detect.Lit
			// A cooling icon is refused: its dark layer and number would be learned as part of the look.
			switch st.Kind {
			case detect.Unavailable:
				kind = detect.Inactive
			case detect.Cooling:
				return nil, fmt.Errorf("%s: the %s icon is cooling, so it can't be a look", c.Name, slot)
			}
			looks = append(looks, detect.Look{Art: c.Owner(), Slot: slot, Kind: kind, Source: c.Name, Cells: detect.Sample(f.Img, d)})
		}
	}
	return looks, nil
}

// LoadPNG reads a PNG as RGBA, the only format detection reads; other PNG formats are converted.
func LoadPNG(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba, nil
	}
	rgba := image.NewRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	return rgba, nil
}
