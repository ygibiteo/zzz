//go:build windows

// Package win is zzz's Windows layer: the game window, screen capture, the overlay windows, Raw Input hotkeys,
// and small system calls. Everything with game rules lives in the plain-Go packages; this one only talks to
// Windows. The process is 64-bit and per-monitor DPI aware, so every coordinate here is a physical pixel.
package win

import (
	"golang.org/x/sys/windows"
)

// The Windows functions zzz calls by hand. NewLazySystemDLL loads only from the system folder, so a DLL placed
// next to zzz.exe can't stand in. A proc's Call panics if the function is missing, and its error is the thread's
// last error even on success: callers check the result first.
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW          = user32.NewProc("RegisterClassExW")
	procCreateWindowExW           = user32.NewProc("CreateWindowExW")
	procDefWindowProcW            = user32.NewProc("DefWindowProcW")
	procGetMessageW               = user32.NewProc("GetMessageW")
	procTranslateMessage          = user32.NewProc("TranslateMessage")
	procDispatchMessageW          = user32.NewProc("DispatchMessageW")
	procPostMessageW              = user32.NewProc("PostMessageW")
	procSetWindowPos              = user32.NewProc("SetWindowPos")
	procShowWindow                = user32.NewProc("ShowWindow")
	procGetWindowLongPtrW         = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW         = user32.NewProc("SetWindowLongPtrW")
	procGetWindowRect             = user32.NewProc("GetWindowRect")
	procGetClientRect             = user32.NewProc("GetClientRect")
	procClientToScreen            = user32.NewProc("ClientToScreen")
	procGetForegroundWindow       = user32.NewProc("GetForegroundWindow")
	procIsWindow                  = user32.NewProc("IsWindow")
	procIsIconic                  = user32.NewProc("IsIconic")
	procUpdateLayeredWindow       = user32.NewProc("UpdateLayeredWindow")
	procSetWindowDisplayAffinity  = user32.NewProc("SetWindowDisplayAffinity")
	procRegisterRawInputDevices   = user32.NewProc("RegisterRawInputDevices")
	procGetRawInputData           = user32.NewProc("GetRawInputData")
	procGetAsyncKeyState          = user32.NewProc("GetAsyncKeyState")
	procGetDC                     = user32.NewProc("GetDC")
	procReleaseDC                 = user32.NewProc("ReleaseDC")
	procLoadCursorW               = user32.NewProc("LoadCursorW")
	procMessageBoxW               = user32.NewProc("MessageBoxW")
	procSetProcessDpiAwarenessCtx = user32.NewProc("SetProcessDpiAwarenessContext")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procDeleteDC           = gdi32.NewProc("DeleteDC")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

// Constants from the Windows headers, named after them (WM_NCHITTEST is wmNCHitTest).
const (
	// Window messages. WM_NCHITTEST asks what part of a window the mouse is on: a movable overlay answers
	// HTCAPTION. WM_ENTERSIZEMOVE and WM_EXITSIZEMOVE bracket a drag. WM_APP tells the UI thread that work from
	// UI.Do or UI.DoWait is waiting.
	wmNCHitTest     = 0x0084
	wmInput         = 0x00FF
	wmEnterSizeMove = 0x0231
	wmExitSizeMove  = 0x0232
	wmApp           = 0x8000

	idcSizeAll = 32646 // IDC_SIZEALL: the four-way arrow, the overlays' cursor in move mode

	// Window styles. An overlay is a frameless popup, above other windows, click-through (the mouse reaches the
	// game), with no taskbar or Alt+Tab entry, drawn with per-pixel alpha by UpdateLayeredWindow, and never
	// activated, so the game keeps the focus. The hidden Raw Input window is a tool popup too.
	wsPopup         = 0x80000000
	wsExTopmost     = 0x00000008
	wsExTransparent = 0x00000020
	wsExToolWindow  = 0x00000080
	wsExLayered     = 0x00080000
	wsExNoActivate  = 0x08000000

	// SetWindowPos and ShowWindow. Windows caches a window's frame styles: after changing the extended style,
	// SWP_FRAMECHANGED applies it while the other flags keep position, size, z-order and focus. SW_SHOWNOACTIVATE
	// shows a window without taking the focus from the game.
	swpNoSize        = 0x0001
	swpNoMove        = 0x0002
	swpNoZOrder      = 0x0004
	swpNoActivate    = 0x0010
	swpFrameChanged  = 0x0020
	swHide           = 0
	swShowNoActivate = 4

	htCaption = 2 // HTCAPTION: "this is a title bar", so Windows drags the window

	// UpdateLayeredWindow blends with each pixel's own alpha, which AC_SRC_ALPHA needs premultiplied. dibRGB is
	// BI_RGB, an uncompressed bitmap.
	ulwAlpha    = 0x02
	acSrcAlpha  = 0x01
	dibRGB      = 0
	wdaExcluded = 0x11 // WDA_EXCLUDEFROMCAPTURE: the window is left out of screen captures, ours included

	// Raw Input. RID_INPUT asks GetRawInputData for the whole event, not only its header; RI_KEY_BREAK marks a
	// release. RIDEV_INPUTSINK delivers keys to the target window while another one (the game) has the focus.
	ridInput        = 0x10000003
	rimTypeKeyboard = 1
	riKeyBreak      = 0x01
	ridevInputSink  = 0x00000100

	mbIconInformation = 0x40
)

// gwlExStyle is GWL_EXSTYLE, the extended style's index for Get/SetWindowLongPtrW. It is negative, and Go won't
// convert a negative constant to uintptr; a variable converts at run time and sign-extends, as Windows expects.
var gwlExStyle = int32(-20)

// The structures below copy the Windows headers' 64-bit layouts field for field: Windows reads and writes them
// through pointers, so a field's size or order can't change.

// point is POINT, in physical pixels (the process is DPI aware).
type point struct{ X, Y int32 }

// rect is RECT; Right and Bottom are one past the last pixel.
type rect struct{ Left, Top, Right, Bottom int32 }

// size is SIZE.
type size struct{ CX, CY int32 }

// wndClassEx is WNDCLASSEXW. Size must hold the struct's own size before RegisterClassExW reads it.
type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

// msg is MSG, as GetMessageW fills it: 48 bytes on 64-bit Windows. Private is the documented lPrivate, which sits
// where the struct would otherwise be padded.
type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

// blendFunction is BLENDFUNCTION. BlendOp 0 is AC_SRC_OVER, the only operation; BlendFlags must be 0.
type blendFunction struct {
	BlendOp, BlendFlags, SourceConstantAlpha, AlphaFormat byte
}

// bitmapInfoHeader is BITMAPINFOHEADER. A negative Height makes the rows run top-down, like a Go image's.
type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// bitmapInfo is BITMAPINFO. A 32-bit BI_RGB bitmap has no color table; Colors only completes the layout.
type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

// 64-bit layouts of the Raw Input structures.

// rawInputDevice is RAWINPUTDEVICE: which devices to listen to (usage page 1, usage 6: keyboards), how, and the
// window that receives their events.
type rawInputDevice struct {
	UsagePage uint16
	Usage     uint16
	Flags     uint32
	Target    uintptr
}

// rawInputHeader is RAWINPUTHEADER, 24 bytes on 64-bit Windows: the event's data follows it.
type rawInputHeader struct {
	Type   uint32
	Size   uint32
	Device uintptr
	WParam uintptr
}

// rawKeyboard is RAWKEYBOARD, a keyboard event's data. VKey is the virtual key; Flags has RI_KEY_BREAK on a release.
type rawKeyboard struct {
	MakeCode  uint16
	Flags     uint16
	Reserved  uint16
	VKey      uint16
	Message   uint32
	ExtraInfo uint32
}
