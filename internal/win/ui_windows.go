//go:build windows

package win

import (
	"errors"
	"image"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// UI owns zzz's windows on one OS thread, as Windows requires: the overlays and a hidden window that receives
// Raw Input. Other goroutines hand it work with Do. Its callbacks run on that thread and must return quickly.
type UI struct {
	calls   chan func()
	sink    uintptr
	onKey   func(vk uint16, down bool)
	onMoved func(o *Overlay, x, y int)

	mu       sync.Mutex
	overlays map[uintptr]*Overlay
}

// Overlay is one layered window: topmost, click-through unless movable, never focused, left out of captures.
type Overlay struct {
	ui      *UI
	hwnd    uintptr
	Name    string
	movable bool
	shown   bool
	x, y    int
	w, h    int
}

var (
	wndProcOnce sync.Once
	wndProcPtr  uintptr
	current     *UI // the one UI; the window procedure finds it here
)

const className = "zzzOverlay"

// StartUI starts the UI thread. onKey gets every key press and release (never the app's own; zzz sends no input);
// onMoved gets an overlay's new top-left corner after the member drags it in move mode.
func StartUI(onKey func(vk uint16, down bool), onMoved func(o *Overlay, x, y int)) (*UI, error) {
	u := &UI{calls: make(chan func(), 64), onKey: onKey, onMoved: onMoved, overlays: map[uintptr]*Overlay{}}
	ready := make(chan error, 1)
	go u.loop(ready)
	return u, <-ready
}

func (u *UI) loop(ready chan<- error) {
	// Windows delivers a window's messages to the thread that created it.
	runtime.LockOSThread()
	current = u
	wndProcOnce.Do(func() { wndProcPtr = windows.NewCallback(wndProc) })
	name, _ := windows.UTF16PtrFromString(className)
	inst, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassEx{WndProc: wndProcPtr, Instance: inst, ClassName: name}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		ready <- errors.New("registering the window class: " + err.Error())
		return
	}
	// The Raw Input sink: a hidden tool window, as TwoTone uses. RIDEV_INPUTSINK delivers keys while the game is
	// in front, which RegisterHotKey doesn't.
	sink, _, err := procCreateWindowExW.Call(wsExToolWindow, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)),
		wsPopup, 0, 0, 0, 0, 0, 0, inst, 0)
	if sink == 0 {
		ready <- errors.New("creating the input window: " + err.Error())
		return
	}
	u.sink = sink
	dev := rawInputDevice{UsagePage: 0x01, Usage: 0x06, Flags: ridevInputSink, Target: sink}
	if r, _, err := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&dev)), 1, unsafe.Sizeof(dev)); r == 0 {
		ready <- errors.New("registering Raw Input: " + err.Error())
		return
	}
	ready <- nil
	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// Do runs f on the UI thread, without waiting.
func (u *UI) Do(f func()) {
	select {
	case u.calls <- f:
		procPostMessageW.Call(u.sink, wmApp, 0, 0)
	default:
		// The UI thread is behind; the next call carries the newest drawing anyway.
	}
}

// DoWait runs f on the UI thread and waits for it.
func (u *UI) DoWait(f func()) {
	done := make(chan struct{})
	u.calls <- func() {
		f()
		close(done)
	}
	procPostMessageW.Call(u.sink, wmApp, 0, 0)
	<-done
}

func wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	u := current
	switch message {
	case wmApp:
		for {
			select {
			case f := <-u.calls:
				f()
			default:
				return 0
			}
		}
	case wmInput:
		u.rawInput(lParam)
	case wmNCHitTest:
		// A movable overlay is dragged by any point, like a title bar.
		if o := u.overlay(hwnd); o != nil && o.movable {
			return htCaption
		}
	case wmExitSizeMove:
		if o := u.overlay(hwnd); o != nil {
			var r rect
			procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			o.x, o.y = int(r.Left), int(r.Top)
			if u.onMoved != nil {
				u.onMoved(o, o.x, o.y)
			}
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, lParam)
	return r
}

func (u *UI) overlay(hwnd uintptr) *Overlay {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.overlays[hwnd]
}

// rawInput reads one keyboard event. The caller still passes the message on to DefWindowProc.
func (u *UI) rawInput(handle uintptr) {
	var buf [64]byte
	n := uint32(len(buf))
	hdr := uint32(unsafe.Sizeof(rawInputHeader{}))
	if r, _, _ := procGetRawInputData.Call(handle, ridInput, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)), uintptr(hdr)); int32(r) <= 0 {
		return
	}
	h := (*rawInputHeader)(unsafe.Pointer(&buf[0]))
	if h.Type != rimTypeKeyboard || n < hdr+uint32(unsafe.Sizeof(rawKeyboard{})) {
		return
	}
	k := (*rawKeyboard)(unsafe.Pointer(&buf[hdr]))
	if k.VKey == 0 || k.VKey == 0xFF || u.onKey == nil {
		return
	}
	u.onKey(k.VKey, k.Flags&riKeyBreak == 0)
}

// NewOverlay creates a hidden overlay window. Call it from any goroutine.
func (u *UI) NewOverlay(name string) (*Overlay, error) {
	o := &Overlay{ui: u, Name: name}
	var err error
	u.DoWait(func() {
		cls, _ := windows.UTF16PtrFromString(className)
		inst, _, _ := procGetModuleHandleW.Call(0)
		hwnd, _, e := procCreateWindowExW.Call(wsExLayered|wsExTransparent|wsExTopmost|wsExToolWindow|wsExNoActivate,
			uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(cls)), wsPopup, 0, 0, 1, 1, 0, 0, inst, 0)
		if hwnd == 0 {
			err = errors.New("creating an overlay: " + e.Error())
			return
		}
		// zzz reads the screen it draws on; its own windows must never be read back as the HUD.
		procSetWindowDisplayAffinity.Call(hwnd, wdaExcluded)
		o.hwnd = hwnd
		u.mu.Lock()
		u.overlays[hwnd] = o
		u.mu.Unlock()
	})
	return o, err
}

// Show draws img (premultiplied BGRA, as overlay.Swap makes it) at screen position (x, y). Runs on the UI thread.
func (o *Overlay) Show(img *image.RGBA, x, y int) {
	o.ui.Do(func() { o.show(img, x, y) })
}

func (o *Overlay) show(img *image.RGBA, x, y int) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	screen, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screen)
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return
	}
	defer procDeleteDC.Call(mem)
	bi := bitmapInfo{Header: bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32, Compression: dibRGB}}
	bi.Header.Size = uint32(unsafe.Sizeof(bi.Header))
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return
	}
	defer procDeleteObject.Call(bmp)
	dst := unsafe.Slice((*byte)(bits), w*h*4)
	for row := range h {
		copy(dst[row*w*4:(row+1)*w*4], img.Pix[img.PixOffset(b.Min.X, b.Min.Y+row):])
	}
	old, _, _ := procSelectObject.Call(mem, bmp)
	defer procSelectObject.Call(mem, old)
	pos, sz, src := point{int32(x), int32(y)}, size{int32(w), int32(h)}, point{}
	blend := blendFunction{SourceConstantAlpha: 255, AlphaFormat: acSrcAlpha}
	procUpdateLayeredWindow.Call(o.hwnd, screen, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&sz)), mem,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
	o.x, o.y, o.w, o.h = x, y, w, h
	if !o.shown {
		procShowWindow.Call(o.hwnd, swShowNoActivate)
		o.shown = true
	}
}

// Hide hides the overlay.
func (o *Overlay) Hide() {
	o.ui.Do(func() {
		if o.shown {
			procShowWindow.Call(o.hwnd, swHide)
			o.shown = false
		}
	})
}

// SetMovable makes the overlay draggable (it takes the mouse) or click-through again.
func (o *Overlay) SetMovable(on bool) {
	o.ui.Do(func() {
		o.movable = on
		style, _, _ := procGetWindowLongPtrW.Call(o.hwnd, uintptr(gwlExStyle))
		if on {
			style &^= wsExTransparent
		} else {
			style |= wsExTransparent
		}
		procSetWindowLongPtrW.Call(o.hwnd, uintptr(gwlExStyle), style)
		procSetWindowPos.Call(o.hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	})
}
