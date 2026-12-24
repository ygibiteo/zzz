//go:build windows

// Package win is zzz's Windows layer: the game window, screen capture, the overlay windows, Raw Input hotkeys,
// and small system calls. Everything with game rules lives in the plain-Go packages; this one only talks to
// Windows. The process is 64-bit and per-monitor DPI aware, so every coordinate here is a physical pixel.
package win

import (
	"golang.org/x/sys/windows"
)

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

const (
	wmNCHitTest     = 0x0084
	wmInput         = 0x00FF
	wmEnterSizeMove = 0x0231
	wmExitSizeMove  = 0x0232
	wmApp           = 0x8000

	idcSizeAll = 32646

	wsPopup         = 0x80000000
	wsExTopmost     = 0x00000008
	wsExTransparent = 0x00000020
	wsExToolWindow  = 0x00000080
	wsExLayered     = 0x00080000
	wsExNoActivate  = 0x08000000

	swpNoSize        = 0x0001
	swpNoMove        = 0x0002
	swpNoZOrder      = 0x0004
	swpNoActivate    = 0x0010
	swpFrameChanged  = 0x0020
	swHide           = 0
	swShowNoActivate = 4

	htCaption = 2

	ulwAlpha    = 0x02
	acSrcAlpha  = 0x01
	dibRGB      = 0
	wdaExcluded = 0x11 // WDA_EXCLUDEFROMCAPTURE: the window is left out of screen captures, ours included

	ridInput        = 0x10000003
	rimTypeKeyboard = 1
	riKeyBreak      = 0x01
	ridevInputSink  = 0x00000100

	mbIconInformation = 0x40
)

var gwlExStyle = int32(-20)

type point struct{ X, Y int32 }

type rect struct{ Left, Top, Right, Bottom int32 }

type size struct{ CX, CY int32 }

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

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

type blendFunction struct {
	BlendOp, BlendFlags, SourceConstantAlpha, AlphaFormat byte
}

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

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

// 64-bit layouts of the Raw Input structures.
type rawInputDevice struct {
	UsagePage uint16
	Usage     uint16
	Flags     uint32
	Target    uintptr
}

type rawInputHeader struct {
	Type   uint32
	Size   uint32
	Device uintptr
	WParam uintptr
}

type rawKeyboard struct {
	MakeCode  uint16
	Flags     uint16
	Reserved  uint16
	VKey      uint16
	Message   uint32
	ExtraInfo uint32
}
