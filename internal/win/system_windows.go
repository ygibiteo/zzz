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
// The manifest says the same; this covers `go run`, which has no manifest.
func SetDPIAware() {
	const perMonitorAwareV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, (HANDLE)-4
	procSetProcessDpiAwarenessCtx.Call(perMonitorAwareV2)
}

// SingleInstance takes zzz's mutex for this Windows session. It reports false when another zzz holds it.
func SingleInstance() bool {
	name, _ := windows.UTF16PtrFromString(`Local\zzz-guild-war-skills`)
	h, err := windows.CreateMutex(nil, false, name)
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

// Message shows a message box.
func Message(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("zzz")
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbIconInformation)
}

// Open opens a URL or a folder through Explorer. zzz runs as administrator; Explorer hands the URL to the browser
// in the member's own (not elevated) session.
func Open(target string) error {
	return exec.Command("explorer.exe", target).Start()
}

// AppDir is %AppData%\zzz.
func AppDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "zzz")
}

// DPAPI encrypts secrets for the Windows account: only this user on this PC can decrypt them.
type DPAPI struct{}

// Protect encrypts data.
func (DPAPI) Protect(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

// Unprotect decrypts data.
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
