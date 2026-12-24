//go:build windows

package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"fyne.io/systray"
	"github.com/ygibiteo/zzz/internal/applog"
	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/engine"
	"github.com/ygibiteo/zzz/internal/icons"
	"github.com/ygibiteo/zzz/internal/link"
	"github.com/ygibiteo/zzz/internal/overlay"
	"github.com/ygibiteo/zzz/internal/settings"
	"github.com/ygibiteo/zzz/internal/win"
)

// app holds what the workers share. The fields above saveMu are set once in start; the ones below mu are behind it.
type app struct {
	ctx  context.Context
	quit context.CancelFunc
	dir  string // %AppData%\zzz: settings.json, the logs and the recordings

	lib    *detect.Library
	digits []detect.GlyphTemplate
	arts   overlay.Arts // martial arts' names and categories, for the overlays
	link   *link.Link
	ui     *win.UI
	page   *settings.Page
	admin  bool

	chip, commander, debugBox *win.Overlay

	// The channels hand work to the workers. Senders never block: keys drops presses past 64, and snapshots and
	// rebinds hold one pending signal.
	keys      chan keyEvent // key presses and releases from the UI thread to the hotkey worker
	snapshots chan struct{} // the next detection frame is saved as a snapshot
	rebinds   chan struct{} // the hotkeys changed in settings

	saveMu      sync.Mutex // one settings.json write at a time
	mu          sync.Mutex
	set         settings.Settings
	password    string         // decrypted; in memory only
	out         engine.Output  // the engine's last output, for the overlays and the settings page
	reading     detect.Reading // a copy of the last reading's states, for the debug boxes
	region      engine.Region  // the last cluster crop, where the debug boxes go
	game        win.Game
	gameOK      bool
	commanderOn bool
	view        int       // the commander view's page: by skill, by member, recent casts
	moving      bool      // move mode: the overlays take the mouse and can be dragged
	restarting  time.Time // a worker recovered from a crash recently
	notice      string    // a short message for the chip ("snapshot saved")
	noticeUntil time.Time
}

func main() {
	// Before any window exists: positions and captures are then in physical pixels on every monitor.
	win.SetDPIAware()
	// A second zzz would draw a second set of overlays and act on every hotkey twice.
	if !win.SingleInstance() {
		win.Message("zzz is already running: its icon is in the tray.")
		return
	}
	dir := win.AppDir()
	lf, err := applog.Open(filepath.Join(dir, "logs"))
	if err == nil {
		defer lf.Close()
	}
	log.Printf("zzz %s starting", version)

	a, err := start(dir)
	if err != nil {
		log.Printf("can't start: %v", err)
		win.Message("zzz can't start: " + err.Error())
		return
	}
	// The tray's message loop needs its own OS thread; the main goroutine waits in it until Quit.
	runtime.LockOSThread()
	systray.Run(a.trayReady, func() {})
	a.shutdown()
}

// start loads the built-in data and the settings, starts the UI thread with its overlays, the link, the settings
// page and the three workers, and opens the settings page when the server or the name isn't set yet.
func start(dir string) (*app, error) {
	ctx, quit := context.WithCancel(context.Background())
	a := &app{ctx: ctx, quit: quit, dir: dir, admin: win.IsAdmin(), keys: make(chan keyEvent, 64),
		snapshots: make(chan struct{}, 1), rebinds: make(chan struct{}, 1), arts: overlay.Arts{}}
	var err error
	if a.lib, err = icons.Library(); err != nil {
		return nil, err
	}
	if a.digits, err = icons.Digits(); err != nil {
		return nil, err
	}
	list, err := icons.MartialArts()
	if err != nil {
		return nil, err
	}
	for _, m := range list {
		a.arts[m.ID] = overlay.ArtInfo{Name: m.Name, Category: m.Category}
	}
	// Names are drawn with Segoe UI, which covers Vietnamese, then Microsoft YaHei for Chinese; the built-in Go font
	// covers neither.
	fonts := win.FontsDir()
	if n := overlay.UseFonts(
		[]string{filepath.Join(fonts, "segoeui.ttf"), filepath.Join(fonts, "msyh.ttc")},
		[]string{filepath.Join(fonts, "segoeuib.ttf"), filepath.Join(fonts, "msyhbd.ttc")}); n < 4 {
		log.Printf("overlay fonts: %d of 4 found in %s; some characters in names may not show", n, fonts)
	}
	if !a.admin {
		log.Print("not running as administrator: hotkeys won't reach zzz while the game is in front")
	}

	a.set = settings.Load(a.settingsPath())
	a.password = a.decrypt(a.set.Password)

	a.ui, err = win.StartUI(a.onKey, a.onMoved)
	if err != nil {
		return nil, err
	}
	for _, o := range []**win.Overlay{&a.chip, &a.commander, &a.debugBox} {
		if *o, err = a.ui.NewOverlay(); err != nil {
			return nil, err
		}
		if !(*o).Excluded {
			log.Print("Windows can't leave zzz's overlays out of captures (it needs Windows 10 2004 or later); keep them off the skill cluster")
		}
	}

	a.link = link.New()
	a.applyLink()
	go a.link.Run(ctx)
	a.page, err = settings.Serve(settings.Hooks{View: a.pageView, Save: a.pageSave, Action: a.pageAction})
	if err != nil {
		return nil, err
	}
	go a.supervise("detection", a.detect)
	go a.supervise("overlays", a.render)
	go a.supervise("hotkeys", a.handleKeys)
	if a.set.ServerAddress == "" || a.set.Name == "" {
		a.openPage()
	}
	return a, nil
}

// supervise runs a worker and restarts it after a crash, waiting longer after each one (up to 30 s), so a bug in
// one frame can't take the overlay down mid-match or flood the log.
func (a *app) supervise(name string, run func(context.Context)) {
	wait := time.Second
	for a.ctx.Err() == nil {
		began := time.Now()
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("%s crashed: %v\n%s", name, r, debug.Stack())
					a.mu.Lock()
					a.restarting = time.Now()
					a.mu.Unlock()
				}
			}()
			run(a.ctx)
		}()
		if a.ctx.Err() != nil {
			return
		}
		// A worker that ran a minute before crashing hit a rare case, not a crash loop: back to a short wait.
		if time.Since(began) > time.Minute {
			wait = time.Second
		}
		select {
		case <-a.ctx.Done():
		case <-time.After(wait):
		}
		wait = min(30*time.Second, wait*2)
	}
}

// shutdown stops the workers and saves the settings one last time.
func (a *app) shutdown() {
	a.quit()
	// Under saveMu: a save from update may still be running, and two saves share the temporary file.
	a.saveMu.Lock()
	err := a.settings().Save(a.settingsPath())
	a.saveMu.Unlock()
	if err != nil {
		log.Printf("saving settings: %v", err)
	}
	a.page.Close()
	// The shortcut holds this run's token, which is useless once the page is closed.
	os.Remove(a.shortcutPath())
	log.Print("zzz stopped")
}

func (a *app) settingsPath() string { return filepath.Join(a.dir, "settings.json") }

// shortcutPath is the Internet Shortcut openPage writes.
func (a *app) shortcutPath() string { return filepath.Join(a.dir, "settings.url") }

// openPage opens the settings page in the member's default browser. Explorer doesn't take the page's address as a
// link (it has the token in its query, and Explorer opens its default folder instead), so zzz writes an Internet
// Shortcut to it and has Explorer open that: a .url file always opens in the default browser, with the member's own
// rights rather than zzz's elevated ones. The file sits in zzz's folder in the member's own profile.
func (a *app) openPage() {
	shortcut := "[InternetShortcut]\r\nURL=" + a.page.URL + "\r\n"
	if err := os.WriteFile(a.shortcutPath(), []byte(shortcut), 0o600); err != nil {
		log.Printf("opening the settings page: %v", err)
		return
	}
	if err := win.Open(a.shortcutPath()); err != nil {
		log.Printf("opening the settings page: %v", err)
	}
}

// decrypt turns the stored password (base64 of a DPAPI blob, which only this Windows account can open) back into
// text, or "" when there is none or it can't be opened.
func (a *app) decrypt(stored string) string {
	if stored == "" {
		return ""
	}
	blob, err := base64.StdEncoding.DecodeString(stored)
	if err != nil {
		return ""
	}
	plain, err := win.DPAPI{}.Unprotect(blob)
	if err != nil {
		// Settings copied from another PC or account can't be decrypted here; the member types it again.
		log.Print("the saved password can't be decrypted on this account; type it again in Settings")
		return ""
	}
	return string(plain)
}

// applyLink gives the link the current settings and UID. A UID typed in Settings wins over the one read from the
// screen, for members whose UID zzz can't read. The link reconnects only when something in it changed.
func (a *app) applyLink() {
	a.mu.Lock()
	s, pw, uid := a.set, a.password, a.set.UID
	if uid == "" {
		uid = a.out.UID
	}
	a.mu.Unlock()
	a.link.SetConfig(link.Config{URL: s.ServerAddress, Password: pw, Name: s.Name, Squad: s.Squad, UID: uid, App: version})
}

// update changes the settings, saves and applies them. Every change goes through it and touches only its own
// fields under the lock, so the page, the tray, a drag and the weapons' hint can't undo each other.
func (a *app) update(change func(*settings.Settings)) error {
	a.mu.Lock()
	change(&a.set)
	a.set = a.set.Normalize()
	a.mu.Unlock()
	// Writes are serialized and always write the newest settings.
	a.saveMu.Lock()
	err := a.settings().Save(a.settingsPath())
	a.saveMu.Unlock()
	if err != nil {
		log.Printf("saving settings: %v", err)
	}
	a.applyLink()
	a.rebind()
	return err
}

// settings is a copy of the current settings.
func (a *app) settings() settings.Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.set
}

// pageView is what the settings page shows: the settings and zzz's status. The password never leaves zzz (only
// whether one is set), and the UID is masked.
func (a *app) pageView() settings.View {
	a.mu.Lock()
	s, pwSet, out, game, gameOK := a.set, a.password != "", a.out, a.game, a.gameOK
	a.mu.Unlock()
	st := a.link.Status()
	v := settings.View{Settings: s, PasswordSet: pwSet, Status: settings.Status{
		Version: version, Connection: st.Text, Online: st.Online, GameFound: gameOK && !game.Minimized, Layout: out.Layout,
	}}
	if u, err := link.Address(s.ServerAddress); err == nil {
		v.Status.ConnectURL, v.Status.Insecure = u, link.Insecure(u)
	}
	for _, w := range out.View.Weapons {
		if w.Art == "" {
			continue
		}
		line := w.Slot + ": " + a.arts[w.Art].Name
		if w.Slot == out.View.Active {
			line += " (in hand)"
		}
		v.Status.Weapons = append(v.Status.Weapons, line)
	}
	switch {
	case s.UID != "":
		v.Status.UIDRead, v.Status.UIDSource = settings.MaskUID(s.UID), "typed in"
	case out.UID != "":
		v.Status.UIDRead, v.Status.UIDSource = settings.MaskUID(out.UID), "read from the screen"
	}
	v.Status.Notes = a.notes(time.Now())
	return v
}

// pageSave applies the fields the page edits. Positions (dragged), the weapons' hint and the stored password stay
// as they are, so a page loaded before a drag can't put an overlay back.
func (a *app) pageSave(f settings.Form) error {
	p := f.Settings
	if err := p.Check(); err != nil {
		return err
	}
	// The password: nil keeps the stored one, "" clears it, anything else is stored encrypted for this account.
	stored := ""
	if f.Password != nil && *f.Password != "" {
		blob, err := win.DPAPI{}.Protect([]byte(*f.Password))
		if err != nil {
			return fmt.Errorf("can't encrypt the password: %w", err)
		}
		stored = base64.StdEncoding.EncodeToString(blob)
	}
	return a.update(func(s *settings.Settings) {
		s.ServerAddress, s.Name, s.Squad, s.UID = p.ServerAddress, p.Name, p.Squad, p.UID
		s.ShowChip, s.Size, s.Opacity = p.ShowChip, p.Size, p.Opacity
		s.HotkeyCommander, s.HotkeyNextView, s.HotkeyMove, s.HotkeySnapshot = p.HotkeyCommander, p.HotkeyNextView, p.HotkeyMove, p.HotkeySnapshot
		s.DebugBoxes, s.Recorder = p.DebugBoxes, p.Recorder
		if f.Password != nil {
			s.Password, a.password = stored, *f.Password
		}
	})
}

// pageAction runs one of the settings page's buttons.
func (a *app) pageAction(name string) error {
	switch name {
	case "reset-positions":
		return a.update(func(s *settings.Settings) { s.Chip, s.Commander = settings.DefaultChip, settings.DefaultCommander })
	case "snapshot":
		a.snapshot()
		return nil
	case "open-folder":
		return win.Open(a.dir)
	}
	return fmt.Errorf("unknown action %q", name)
}

// snapshot asks the detection loop to save its current frame.
func (a *app) snapshot() {
	select {
	case a.snapshots <- struct{}{}:
	default:
	}
}

// setNotice shows a short message on the chip for 4 seconds.
func (a *app) setNotice(s string) {
	a.mu.Lock()
	a.notice, a.noticeUntil = s, time.Now().Add(4*time.Second)
	a.mu.Unlock()
}

// notes are the chip's warnings, most important first.
func (a *app) notes(now time.Time) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var n []string
	if now.Before(a.noticeUntil) {
		n = append(n, a.notice)
	}
	if now.Sub(a.restarting) < 10*time.Second {
		n = append(n, "detection restarting")
	}
	if !a.admin {
		n = append(n, "not running as administrator: hotkeys won't work in game")
	}
	// Only the first of these applies: each one makes the ones after it beside the point.
	v := a.out.View
	switch {
	case !a.gameOK:
		n = append(n, "game not running")
	case a.game.Foreground && !v.HUDFound:
		n = append(n, "HUD not found: open Settings for a snapshot")
	case a.out.Layout == detect.Simple.Name:
		n = append(n, "switch to Advanced display mode for guild skills")
	case v.HUDFound && !v.HUDHidden && v.Weapons[0].Art != "" && !v.InGuildWar:
		n = append(n, "not in Guild War")
	}
	if a.moving {
		n = append(n, "moving overlays: drag them, then press the move hotkey again")
	}
	return n
}

// trayReady builds the tray menu once the tray is up, and handles its clicks in one goroutine. Every 2 s it also
// refreshes the status line and the check marks, which hotkeys and the settings page change too.
func (a *app) trayReady() {
	systray.SetIcon(overlay.ICO(32))
	systray.SetTitle("zzz")
	systray.SetTooltip("zzz")
	status := systray.AddMenuItem("zzz "+version, "")
	status.Disable()
	systray.AddSeparator()
	open := systray.AddMenuItem("Settings", "Open the settings page")
	cmd := systray.AddMenuItemCheckbox("Commander view", "Show everyone's guild skills", false)
	dbg := systray.AddMenuItemCheckbox("Debug boxes", "Show what zzz reads", a.settings().DebugBoxes)
	rec := systray.AddMenuItemCheckbox("Recorder", "Save crops of the skill cluster for a bug report", a.settings().Recorder)
	systray.AddSeparator()
	quit := systray.AddMenuItem("Quit", "Stop zzz")
	go func() {
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-tick.C:
				text := "zzz · " + a.link.Status().Text
				status.SetTitle(text)
				systray.SetTooltip(text)
				a.mu.Lock()
				on := a.commanderOn
				a.mu.Unlock()
				setChecked(cmd, on)
				setChecked(dbg, a.settings().DebugBoxes)
				setChecked(rec, a.settings().Recorder)
			case <-open.ClickedCh:
				a.openPage()
			case <-cmd.ClickedCh:
				a.action(actCommander)
			case <-dbg.ClickedCh:
				a.update(func(s *settings.Settings) { s.DebugBoxes = !s.DebugBoxes })
				setChecked(dbg, a.settings().DebugBoxes)
			case <-rec.ClickedCh:
				a.update(func(s *settings.Settings) { s.Recorder = !s.Recorder })
				setChecked(rec, a.settings().Recorder)
			case <-quit.ClickedCh:
				systray.Quit()
				return
			}
		}
	}()
}

// setChecked changes a check mark only when it differs: each change updates the native menu.
func setChecked(item *systray.MenuItem, on bool) {
	if on != item.Checked() {
		if on {
			item.Check()
		} else {
			item.Uncheck()
		}
	}
}

// output is a copy of the engine's last output and reading, for the overlays.
func (a *app) output() (engine.Output, detect.Reading) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.out, a.reading
}
