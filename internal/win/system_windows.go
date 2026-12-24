//go:build windows

package win

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SetDPIAware marks the process per-monitor DPI aware (v2), so window and capture coordinates are physical pixels.
// The manifest says the same (it is linked into every amd64 build, `go run` included); this covers builds without it.
func SetDPIAware() {
	const perMonitorAwareV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, (HANDLE)-4
	// The function arrived in Windows 10 1703; calling a missing one would panic.
	if procSetProcessDpiAwarenessCtx.Find() != nil {
		return
	}
	// It fails when the manifest already set the awareness, which is fine: the result is the same.
	procSetProcessDpiAwarenessCtx.Call(perMonitorAwareV2)
}

// SingleInstance takes zzz's mutex for this Windows session. It reports false when another zzz holds it.
func SingleInstance() bool {
	// Local\ scopes the name to this Windows session: another account signed in on the PC runs its own zzz.
	name, _ := windows.UTF16PtrFromString(`Local\zzz-guild-war-skills`)
	h, err := windows.CreateMutex(nil, false, name)
	// Already there: CreateMutex opened the other zzz's mutex. Let go of it, so only that zzz holds it.
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(h)
		return false
	}
	// The handle stays open for the life of the process.
	return h != 0
}

// IsAdmin reports whether zzz runs elevated: the game does, and Windows only lets an elevated process read its
// keys (UIPI).
func IsAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// Message shows a message box titled zzz and waits for the member to close it: for what must be said before zzz
// has its own windows (already running, can't start).
func Message(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("zzz")
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbIconInformation)
}

// Open opens a folder or a file through Explorer, with the member's own (not elevated) rights although zzz runs as
// administrator. Not a URL with a query string: Explorer opens its default folder for that (the app opens the
// settings page through an Internet Shortcut file instead).
func Open(target string) error {
	return exec.Command("explorer.exe", target).Start()
}

// FontsDir is Windows' fonts folder, normally C:\Windows\Fonts.
func FontsDir() string {
	dir, err := windows.GetWindowsDirectory()
	if err != nil {
		dir = `C:\Windows`
	}
	return filepath.Join(dir, "Fonts")
}

// AppDir is %AppData%\zzz, where zzz keeps its settings, logs and saved images.
func AppDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		// Without %AppData%, the temp folder still lets zzz run.
		dir = os.TempDir()
	}
	return filepath.Join(dir, "zzz")
}

// DPAPI encrypts secrets for the Windows account: only this user on this PC can decrypt them.
type DPAPI struct{}

// Protect encrypts data.
func (DPAPI) Protect(data []byte) ([]byte, error) {
	// Empty stays empty: the blob needs a first byte to point at.
	if len(data) == 0 {
		return nil, nil
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	// CRYPTPROTECT_UI_FORBIDDEN: fail rather than ever show a prompt.
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	// Windows allocated the result: copy it into Go memory and free it.
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

// Unprotect decrypts data. It fails under another Windows account: the password must then be typed again.
func (DPAPI) Unprotect(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
