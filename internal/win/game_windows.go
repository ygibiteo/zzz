//go:build windows

package win

import (
	"context"
	"errors"
	"image"
	"strings"
	"unsafe"

	"github.com/go-mswin/screencapture"
	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/engine"
	"golang.org/x/sys/windows"
)

// GameProcess is the game client's executable.
const GameProcess = "wwm.exe"

// Game is the game window and where its client area is on screen, in physical pixels.
type Game struct {
	Hwnd                               uintptr
	ClientX, ClientY, ClientW, ClientH int
	// Foreground is as of the lookup, up to 2 s old; Foreground(Hwnd) answers for right now.
	Foreground, Minimized bool
}

// FindGame looks for the game's window: the largest visible one of wwm.exe, as the game may own other windows
// (a launcher, a hidden helper). Cloaked windows (on another virtual desktop) are skipped.
func FindGame(ctx context.Context) (Game, bool) {
	pids := gamePIDs()
	if len(pids) == 0 {
		return Game{}, false
	}
	wins, err := screencapture.Windows(ctx)
	if err != nil {
		return Game{}, false
	}
	var best screencapture.Window
	for _, w := range wins {
		if !pids[uint32(w.PID)] || w.Cloaked || (!w.OnScreen && !w.Minimized) {
			continue
		}
		if w.Bounds.W*w.Bounds.H > best.Bounds.W*best.Bounds.H {
			best = w
		}
	}
	if best.ID == 0 {
		return Game{}, false
	}
	return geometry(uintptr(best.ID))
}

// Foreground reports whether hwnd is the window in front. It is cheap, unlike FindGame.
func Foreground(hwnd uintptr) bool {
	fg, _, _ := procGetForegroundWindow.Call()
	return hwnd != 0 && fg == hwnd
}

// gamePIDs lists the game's processes from a process snapshot, which names every process even when zzz isn't
// elevated; reading a window's executable needs to open its process, which a non-elevated zzz can't do to the game.
func gamePIDs() map[uint32]bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	pids := map[uint32]bool{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), GameProcess) {
			pids[e.ProcessID] = true
		}
	}
	return pids
}

// geometry reads a window's client area in screen pixels.
func geometry(hwnd uintptr) (Game, bool) {
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		return Game{}, false
	}
	g := Game{Hwnd: hwnd}
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		g.Minimized = true
		return g, true
	}
	var cr rect
	if r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); r == 0 || cr.Right <= 0 || cr.Bottom <= 0 {
		return Game{}, false
	}
	var origin point
	procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin)))
	g.ClientX, g.ClientY, g.ClientW, g.ClientH = int(origin.X), int(origin.Y), int(cr.Right), int(cr.Bottom)
	g.Foreground = Foreground(hwnd)
	return g, true
}

// Grabber keeps a Desktop Duplication stream on the display that holds the game and copies regions of the client
// area out of its frames. It copies only small regions: converting a whole 4K frame would cost more than detection.
type Grabber struct {
	stream  *screencapture.Stream
	display screencapture.Display  // the display the stream captures
	frame   screencapture.Frame    // the frame Next took, lent by the library until the next Next
	bufs    map[string]*image.RGBA // one reused buffer per crop name, so a frame allocates nothing
}

// NewGrabber makes a grabber; Ensure starts its stream.
func NewGrabber() *Grabber { return &Grabber{bufs: map[string]*image.RGBA{}} }

// Ensure (re)starts the stream when the game moved to another display, the display layout changed or the stream
// failed. The library itself rebuilds a stream lost to a UAC prompt or a display-mode change.
func (g *Grabber) Ensure(ctx context.Context, game Game) error {
	// The game is on the display that holds its client area's center.
	cx, cy := game.ClientX+game.ClientW/2, game.ClientY+game.ClientH/2
	if g.stream != nil && g.stream.Err() == nil && contains(g.display.Bounds, cx, cy) {
		return nil
	}
	g.Close()
	displays, err := screencapture.Displays(ctx)
	if err != nil {
		return err
	}
	for _, d := range displays {
		if contains(d.Bounds, cx, cy) {
			// FPS is a ceiling: duplication only delivers frames when the screen changes.
			s, err := screencapture.CaptureDisplay(ctx, d, screencapture.Options{FPS: 10})
			if err != nil {
				return err
			}
			g.stream, g.display = s, d
			return nil
		}
	}
	return errors.New("the game isn't on any display")
}

// contains reports whether a point of the virtual screen is inside r.
func contains(r screencapture.Rect, x, y int) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

// Next takes the newest frame. fresh is false when the screen hasn't changed since the last one; Crop then returns
// nil, because the library lends each frame only until the next call (callers keep their last crops instead).
func (g *Grabber) Next() (fresh bool) {
	g.frame = screencapture.Frame{}
	if g.stream == nil {
		return false
	}
	f, fresh := g.stream.Frame()
	if fresh && f.Valid() {
		g.frame = f
	}
	return g.frame.Valid()
}

// Crop copies a region of the game's client area out of the frame Next just took into a reused buffer named name,
// swapping BGRA to RGBA, and returns it as a detection frame, valid until the next Crop with that name.
func (g *Grabber) Crop(game Game, r engine.Region, name string) *detect.Frame {
	if !g.frame.Valid() {
		return nil
	}
	x0, y0, x1, y1 := engine.CropRect(r, game.ClientW, game.ClientH)
	w, h := x1-x0, y1-y0
	buf := g.bufs[name]
	if buf == nil || buf.Rect.Dx() != w || buf.Rect.Dy() != h {
		buf = image.NewRGBA(image.Rect(0, 0, w, h))
		g.bufs[name] = buf
	}
	// The region's top-left in the frame: client position on the virtual screen, minus the display's.
	fx0, fy0 := game.ClientX+x0-g.display.Bounds.X, game.ClientY+y0-g.display.Bounds.Y
	for y := range h {
		dst := buf.Pix[y*buf.Stride : y*buf.Stride+w*4]
		// Pixels off the display (a window partly off screen) come out transparent black, which reads as nothing.
		row := g.frame.Row(fy0 + y)
		if row == nil {
			clear(dst)
			continue
		}
		for x := range w {
			sx := (fx0 + x) * 4
			if sx < 0 || sx+3 >= len(row) {
				dst[x*4], dst[x*4+1], dst[x*4+2], dst[x*4+3] = 0, 0, 0, 0
				continue
			}
			// The frame is BGRA; the screen has no transparency, so alpha is always 255.
			dst[x*4], dst[x*4+1], dst[x*4+2], dst[x*4+3] = row[sx+2], row[sx+1], row[sx], 255
		}
	}
	return &detect.Frame{Img: buf, ClientW: game.ClientW, ClientH: game.ClientH, X: -x0, Y: -y0}
}

// Close stops the stream.
func (g *Grabber) Close() {
	if g.stream != nil {
		g.stream.Close()
		g.stream = nil
	}
	g.frame = screencapture.Frame{}
}
