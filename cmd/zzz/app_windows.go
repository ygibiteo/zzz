//go:build windows

package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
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

// app holds what the workers share; everything behind mu.
type app struct {
	ctx  context.Context
	quit context.CancelFunc
	dir  string

	lib    *detect.Library
	digits []detect.GlyphTemplate
	arts   overlay.Arts
	link   *link.Link
	ui     *win.UI
	page   *settings.Page
	admin  bool

	chip, commander, debugBox *win.Overlay

	keys      chan keyEvent
	snapshots chan struct{}
	binds     chan map[string]string

	mu          sync.Mutex
	set         settings.Settings
	password    string // decrypted; in memory only
	out         engine.Output
	reading     detect.Reading // a copy of the last reading's states, for the debug boxes
	region      engine.Region
	game        win.Game
	gameOK      bool
	commanderOn bool
	view        int
	moving      bool
	restarting  time.Time // a worker recovered from a crash recently
	notice      string    // a short message for the chip ("snapshot saved")
	noticeUntil time.Time
}

func main() {
	win.SetDPIAware()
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

func start(dir string) (*app, error) {
	ctx, quit := context.WithCancel(context.Background())
	a := &app{ctx: ctx, quit: quit, dir: dir, admin: win.IsAdmin(), keys: make(chan keyEvent, 64),
		snapshots: make(chan struct{}, 1), binds: make(chan map[string]string, 1), arts: overlay.Arts{}}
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
		if *o, err = a.ui.NewOverlay(""); err != nil {
			return nil, err
		}
	}
	a.chip.Name, a.commander.Name, a.debugBox.Name = "chip", "commander", "debug"

	a.link = link.New()
	a.applyLink()
	go a.link.Run(ctx)
	a.page, err = settings.Serve(settings.Hooks{View: a.pageView, Save: a.pageSave, Action: a.pageAction})
	if err != nil {
		return nil, err
	}
	a.sendBinds()
	go a.supervise("detection", a.detect)
	go a.supervise("overlays", a.render)
	go a.supervise("hotkeys", a.handleKeys)
	if a.set.ServerAddress == "" || a.set.Name == "" {
		win.Open(a.page.URL)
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

func (a *app) shutdown() {
	a.quit()
	a.mu.Lock()
	s := a.set
	a.mu.Unlock()
	if err := s.Save(a.settingsPath()); err != nil {
		log.Printf("saving settings: %v", err)
	}
	a.page.Close()
	log.Print("zzz stopped")
}

func (a *app) settingsPath() string { return filepath.Join(a.dir, "settings.json") }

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

// applyLink gives the link the current settings and UID.
func (a *app) applyLink() {
	a.mu.Lock()
	s, pw, uid := a.set, a.password, a.set.UID
	if uid == "" {
		uid = a.out.UID
	}
	a.mu.Unlock()
	a.link.SetConfig(link.Config{URL: s.ServerAddress, Password: pw, Name: s.Name, Squad: s.Squad, UID: uid, App: version})
}

// save writes the settings and applies them.
func (a *app) save(s settings.Settings) error {
	a.mu.Lock()
	a.set = s
	a.mu.Unlock()
	err := s.Save(a.settingsPath())
	a.applyLink()
	a.sendBinds()
	return err
}

func (a *app) settings() settings.Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.set
}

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

func (a *app) pageSave(f settings.Form) error {
	if err := f.Settings.Check(); err != nil {
		return err
	}
	cur := a.settings()
	next := f.Settings
	// The page never sees the stored password, the hint or the positions' history; keep them.
	next.Password, next.LastArts = cur.Password, cur.LastArts
	if f.Password != nil {
		next.Password = ""
		if *f.Password != "" {
			blob, err := win.DPAPI{}.Protect([]byte(*f.Password))
			if err != nil {
				return fmt.Errorf("can't encrypt the password: %w", err)
			}
			next.Password = base64.StdEncoding.EncodeToString(blob)
		}
		a.mu.Lock()
		a.password = *f.Password
		a.mu.Unlock()
	}
	return a.save(next)
}

func (a *app) pageAction(name string) error {
	switch name {
	case "reset-positions":
		s := a.settings()
		s.Chip, s.Commander = settings.DefaultChip, settings.DefaultCommander
		return a.save(s)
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
				win.Open(a.page.URL)
			case <-cmd.ClickedCh:
				a.action(actCommander)
			case <-dbg.ClickedCh:
				s := a.settings()
				s.DebugBoxes = !s.DebugBoxes
				a.save(s)
				setChecked(dbg, s.DebugBoxes)
			case <-rec.ClickedCh:
				s := a.settings()
				s.Recorder = !s.Recorder
				a.save(s)
				setChecked(rec, s.Recorder)
			case <-quit.ClickedCh:
				systray.Quit()
				return
			}
		}
	}()
}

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
