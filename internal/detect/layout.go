package detect

import "image"

// Point is a position as shares of the game's client area: 0 is the left or top edge, 1 the right or bottom.
type Point struct{ X, Y float64 }

// Layout is where the skill cluster's icons sit in one display mode, measured on 4K, 2K and 1080p captures.
// Half is an icon's half-diagonal as a share of the client height; the HUD scales with the height.
type Layout struct {
	Name                   string
	Q, Special, TAB, Guild Point
	Half                   float64
}

var (
	// Advanced is the game's default display mode. Positions are the same within 1 px on every capture.
	Advanced = Layout{
		Name:    "advanced",
		Q:       Point{0.7659, 0.9187},
		Special: Point{0.8005, 0.9187},
		TAB:     Point{0.8347, 0.9187},
		Guild:   Point{0.8508, 0.8611},
		Half:    0.0250,
	}
	// Simple mode uses bigger icons in a tilted square. The guild skill's spot isn't measured yet.
	Simple = Layout{
		Name:    "simple",
		Q:       Point{0.8063, 0.8538},
		Special: Point{0.8365, 0.7996},
		TAB:     Point{0.8363, 0.9060},
		Half:    0.0345,
	}
)

// LayoutByName returns the layout called name, or false.
func LayoutByName(name string) (Layout, bool) {
	for _, l := range []Layout{Advanced, Simple} {
		if l.Name == name {
			return l, true
		}
	}
	return Layout{}, false
}

// Frame is a picture of the game's client area, or part of it.
type Frame struct {
	Img *image.RGBA
	// ClientW and ClientH are the client area's full size in pixels. X and Y are where the client area's
	// top-left corner falls in Img: positive for a window capture with a title bar, negative for a crop that
	// starts inside the client area.
	ClientW, ClientH int
	X, Y             int
}

// Diamond is where the icon at p sits in the frame's image.
func (f Frame) Diamond(p Point, half float64) Diamond {
	return Diamond{
		CX:   float64(f.X) + p.X*float64(f.ClientW),
		CY:   float64(f.Y) + p.Y*float64(f.ClientH),
		Half: half * float64(f.ClientH),
	}
}
