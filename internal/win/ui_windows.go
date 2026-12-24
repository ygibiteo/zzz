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
	calls   chan func() // work for the UI thread; run when it gets wmApp
	sink    uintptr     // the hidden window: Raw Input arrives there, and wmApp is posted to it
	onKey   func(vk uint16, down bool)
	onMoved func(o *Overlay, x, y int)

	mu       sync.Mutex
	overlays map[uintptr]*Overlay // by window handle, for the window procedure
}

// Overlay is one layered window: topmost, click-through unless movable, never focused, left out of captures.
// Its fields other than Excluded belong to the UI thread.
type Overlay struct {
	ui       *UI
	hwnd     uintptr
	movable  bool
	dragging bool // between the start and end of a drag in move mode
	shown    bool
	// Excluded is false when Windows refused to leave the window out of captures (before Windows 10 2004): zzz
	// could then read its own drawing if the overlay were moved over the skill cluster.
	Excluded bool
}

// One window procedure serves every zzz window. Go can make only a limited number of callbacks, and they are never
// freed, so it is made once.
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

// loop is the UI thread: it creates the window class and the Raw Input sink, reports on ready, then runs the message
// loop for good (zzz never posts WM_QUIT; the process just exits).
func (u *UI) loop(ready chan<- error) {
	// Windows delivers a window's messages to the thread that created it.
	runtime.LockOSThread()
	current = u
	wndProcOnce.Do(func() { wndProcPtr = windows.NewCallback(wndProc) })
	name, _ := windows.UTF16PtrFromString(className)
	inst, _, _ := procGetModuleHandleW.Call(0)
	// Overlays only take the mouse in move mode, so their cursor is the four-way arrow of dragging.
	cursor, _, _ := procLoadCursorW.Call(0, idcSizeAll)
	wc := wndClassEx{WndProc: wndProcPtr, Instance: inst, Cursor: cursor, ClassName: name}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		ready <- errors.New("registering the window class: " + err.Error())
		return
	}
	// The Raw Input sink: a hidden tool window, never shown. RIDEV_INPUTSINK delivers keys while the game is in
	// front, which RegisterHotKey doesn't.
	sink, _, err := procCreateWindowExW.Call(wsExToolWindow, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)),
		wsPopup, 0, 0, 0, 0, 0, 0, inst, 0)
	if sink == 0 {
		ready <- errors.New("creating the input window: " + err.Error())
		return
	}
	u.sink = sink
	// Usage page 1, usage 6: keyboards. Only key presses are read, never the mouse.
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

// Do runs f on the UI thread, without waiting. Posting wmApp wakes the thread, which then runs every queued call.
func (u *UI) Do(f func()) {
	select {
	case u.calls <- f:
		procPostMessageW.Call(u.sink, wmApp, 0, 0)
	default:
		// The UI thread is behind; the next call carries the newest drawing anyway.
	}
}

// DoWait runs f on the UI thread and waits for it. Never call it from the UI thread.
func (u *UI) DoWait(f func()) {
	done := make(chan struct{})
	u.calls <- func() {
		f()
		close(done)
	}
	procPostMessageW.Call(u.sink, wmApp, 0, 0)
	<-done
}

// wndProc handles the messages of every zzz window, on the UI thread. Most fall through to DefWindowProc, which
// does the actual dragging once wmNCHitTest says "caption".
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
	case wmEnterSizeMove:
		// A drag starts: redraws stop moving the window, or they'd pull it back to its saved place.
		if o := u.overlay(hwnd); o != nil {
			o.dragging = true
		}
	case wmExitSizeMove:
		// The drag ended: report where the window was dropped, for saving.
		if o := u.overlay(hwnd); o != nil {
			o.dragging = false
			var r rect
			procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			if u.onMoved != nil {
				u.onMoved(o, int(r.Left), int(r.Top))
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
	// uint64s keep the buffer pointer-aligned, as the RAWINPUT structure needs; a keyboard event is 40 bytes.
	var buf [8]uint64
	n := uint32(unsafe.Sizeof(buf))
	hdr := uint32(unsafe.Sizeof(rawInputHeader{}))
	got, _, _ := procGetRawInputData.Call(handle, ridInput, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)), uintptr(hdr))
	if int32(got) <= 0 || uint32(got) < hdr+uint32(unsafe.Sizeof(rawKeyboard{})) {
		return
	}
	h := (*rawInputHeader)(unsafe.Pointer(&buf[0]))
	if h.Type != rimTypeKeyboard {
		return
	}
	k := (*rawKeyboard)(unsafe.Add(unsafe.Pointer(&buf[0]), hdr))
	// 0xFF is the extra event some keys send as part of an escaped scan code: not a key of its own.
	if k.VKey == 0 || k.VKey == 0xFF || u.onKey == nil {
		return
	}
	// RI_KEY_BREAK is set on a release.
	u.onKey(k.VKey, k.Flags&riKeyBreak == 0)
}

// KeyDown reports whether a key (a virtual-key code) is down right now, as Windows sees it: the top bit of
// GetAsyncKeyState. It answers from any thread, unlike GetKeyState.
func KeyDown(vk uint16) bool {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return r&0x8000 != 0
}

// NewOverlay creates a hidden overlay window. Call it from any goroutine but the UI thread.
func (u *UI) NewOverlay() (*Overlay, error) {
	o := &Overlay{ui: u}
	var err error
	u.DoWait(func() {
		cls, _ := windows.UTF16PtrFromString(className)
		inst, _, _ := procGetModuleHandleW.Call(0)
		// Layered: drawn with per-pixel alpha. Transparent: clicks go through to the game. Tool window: no taskbar
		// button or Alt+Tab entry. No-activate: never takes the focus from the game.
		hwnd, _, e := procCreateWindowExW.Call(wsExLayered|wsExTransparent|wsExTopmost|wsExToolWindow|wsExNoActivate,
			uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(cls)), wsPopup, 0, 0, 1, 1, 0, 0, inst, 0)
		if hwnd == 0 {
			err = errors.New("creating an overlay: " + e.Error())
			return
		}
		// zzz reads the screen it draws on; its own windows must never be read back as the HUD.
		r, _, _ := procSetWindowDisplayAffinity.Call(hwnd, wdaExcluded)
		o.hwnd, o.Excluded = hwnd, r != 0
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

// show hands a drawing to the window: UpdateLayeredWindow takes it from a 32-bit DIB selected into a memory DC. The
// DIB is made per drawing, since the overlays change size.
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
	// A negative height makes the DIB top-down, like image.RGBA, so rows copy straight across.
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
	// While the member drags it, the overlay stays where the mouse puts it: no position keeps the current one.
	ppos := uintptr(unsafe.Pointer(&pos))
	if o.dragging {
		ppos = 0
	}
	// AC_SRC_ALPHA: each pixel's own alpha, which is why the drawing must be premultiplied. The overlay's opacity
	// is already in the pixels, so the constant alpha stays 255.
	blend := blendFunction{SourceConstantAlpha: 255, AlphaFormat: acSrcAlpha}
	procUpdateLayeredWindow.Call(o.hwnd, screen, ppos, uintptr(unsafe.Pointer(&sz)), mem,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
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

// SetMovable makes the overlay draggable (it takes the mouse) or click-through again. It waits for the UI thread:
// unlike a drawing, a lost switch wouldn't be redone.
func (o *Overlay) SetMovable(on bool) {
	o.ui.DoWait(func() {
		o.movable = on
		style, _, _ := procGetWindowLongPtrW.Call(o.hwnd, uintptr(gwlExStyle))
		if on {
			style &^= wsExTransparent
		} else {
			style |= wsExTransparent
		}
		procSetWindowLongPtrW.Call(o.hwnd, uintptr(gwlExStyle), style)
		// Windows caches some style bits; SWP_FRAMECHANGED makes it apply the new one, without moving the window.
		procSetWindowPos.Call(o.hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	})
}
