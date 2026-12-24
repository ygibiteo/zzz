package overlay

import (
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// The fonts text is drawn with, regular and bold, in the order each character tries them. The built-in Go font is
// always last, so everything draws even without the system's fonts (as in the preview on another OS). faceMu
// guards the lists and faceCache, which holds the faces by size in quarter pixels.
var (
	faceMu       sync.Mutex
	goRegular    = mustParse(goregular.TTF)
	goBold       = mustParse(gobold.TTF)
	regularFonts = []*opentype.Font{goRegular}
	boldFonts    = []*opentype.Font{goBold}
	faceCache    = map[int]faces{}
)

// largeFont is the file size above which a font is read from disk as it is drawn instead of kept in memory: a
// Chinese font is about 20 MB, and only the few characters in members' names are ever drawn from it.
const largeFont = 4 << 20

// faces is the text faces, regular and bold, at one pixel size.
type faces struct {
	regular, bold font.Face
}

// mustParse parses a font built into the binary, which always parses.
func mustParse(ttf []byte) *opentype.Font {
	f, err := opentype.Parse(ttf)
	if err != nil {
		panic(err)
	}
	return f
}

// UseFonts puts font files (TrueType or OpenType, or the first font of a .ttc collection) before the built-in Go
// font, regular and bold: each character is drawn with the first font that has it, so names in Vietnamese or
// Chinese draw with fonts that cover them. Files that are missing or don't parse are skipped. It returns how many
// files loaded; call it before drawing.
func UseFonts(regular, bold []string) int {
	r, b := loadFonts(regular), loadFonts(bold)
	faceMu.Lock()
	defer faceMu.Unlock()
	regularFonts, boldFonts = append(r, goRegular), append(b, goBold)
	clear(faceCache)
	return len(r) + len(b)
}

// loadFonts loads the files that load, in order.
func loadFonts(paths []string) []*opentype.Font {
	var out []*opentype.Font
	for _, p := range paths {
		if f, err := loadFont(p); err == nil {
			out = append(out, f)
		}
	}
	return out
}

// loadFont parses one font file. A large one stays open for the life of the process, its glyphs read as needed.
func loadFont(path string) (*opentype.Font, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	collection := strings.EqualFold(filepath.Ext(path), ".ttc")
	if info.Size() > largeFont {
		f, err := parseFont(file, collection)
		if err != nil {
			file.Close()
		}
		return f, err
	}
	data, err := io.ReadAll(file)
	file.Close()
	if err != nil {
		return nil, err
	}
	if collection {
		c, err := opentype.ParseCollection(data)
		if err != nil {
			return nil, err
		}
		return c.Font(0)
	}
	return opentype.Parse(data)
}

// parseFont parses a font read from disk as needed.
func parseFont(src io.ReaderAt, collection bool) (*opentype.Font, error) {
	if !collection {
		return opentype.ParseReaderAt(src)
	}
	c, err := opentype.ParseCollectionReaderAt(src)
	if err != nil {
		return nil, err
	}
	return c.Font(0)
}

// facesFor returns the faces at a pixel size, cached: the overlays redraw often at a few sizes. A face keeps
// scratch buffers, so only one goroutine may draw text at a time (the app's overlay worker).
func facesFor(px float64) faces {
	// Sizes are rounded to a quarter pixel, so scales that differ by a hair share one face.
	key := int(px*4 + 0.5)
	faceMu.Lock()
	defer faceMu.Unlock()
	if f, ok := faceCache[key]; ok {
		return f
	}
	opts := &opentype.FaceOptions{Size: float64(key) / 4, DPI: 72, Hinting: font.HintingFull}
	f := faces{regular: newFallback(regularFonts, opts), bold: newFallback(boldFonts, opts)}
	faceCache[key] = f
	return f
}

// fallbackFace draws each character with the first of its fonts that has it. Line metrics come from the first
// font, so lines keep one height whatever their characters. It is a font.Face, so text draws and measures as with
// any single font.
type fallbackFace struct {
	fonts  []*opentype.Font
	faces  []font.Face  // one per font, at this size
	picked map[rune]int // the font each character was found in, so the search runs once per character
	buf    sfnt.Buffer  // scratch for GlyphIndex
}

func newFallback(fonts []*opentype.Font, opts *opentype.FaceOptions) *fallbackFace {
	f := &fallbackFace{picked: map[rune]int{}}
	for _, fnt := range fonts {
		// Options this valid never fail; a font that did would just be left out.
		if face, err := opentype.NewFace(fnt, opts); err == nil {
			f.fonts, f.faces = append(f.fonts, fnt), append(f.faces, face)
		}
	}
	return f
}

// face is the face to draw r with: the first whose font has it, or the first face (its "missing" box) when none
// does. Glyph 0 is every font's "missing" glyph.
func (f *fallbackFace) face(r rune) font.Face {
	i, ok := f.picked[r]
	if !ok {
		for j, fnt := range f.fonts {
			if x, err := fnt.GlyphIndex(&f.buf, r); err == nil && x != 0 {
				i = j
				break
			}
		}
		f.picked[r] = i
	}
	return f.faces[i]
}

func (f *fallbackFace) Close() error { return nil }

func (f *fallbackFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	return f.face(r).Glyph(dot, r)
}

func (f *fallbackFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	return f.face(r).GlyphBounds(r)
}

func (f *fallbackFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) { return f.face(r).GlyphAdvance(r) }

// Kern adjusts the space between two characters of one font; across fonts there is nothing to adjust.
func (f *fallbackFace) Kern(r0, r1 rune) fixed.Int26_6 {
	if a := f.face(r0); a == f.face(r1) {
		return a.Kern(r0, r1)
	}
	return 0
}

func (f *fallbackFace) Metrics() font.Metrics { return f.faces[0].Metrics() }
