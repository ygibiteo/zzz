// Command preview draws zzz's overlays from sample data into PNGs, so they can be checked on any OS.
//
//	go run ./cmd/preview [-out dir] [-height 1440] [-icon winres/icon.png]
package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ygibiteo/zzz/internal/detect"
	"github.com/ygibiteo/zzz/internal/icons"
	"github.com/ygibiteo/zzz/internal/overlay"
	"github.com/ygibiteo/zzz/protocol"
)

func main() {
	out := flag.String("out", os.TempDir(), "where to write the PNGs")
	height := flag.Int("height", 1440, "the game's client height in pixels")
	icon := flag.String("icon", "", "also write the app icon here at 256 and 16 px (winres/icon.png, winres/icon16.png)")
	fonts := flag.String("fonts", "", "font files to draw with before the built-in Go font, comma-separated (zzz uses "+
		`C:\Windows\Fonts\segoeui.ttf,C:\Windows\Fonts\msyh.ttc)`)
	boldFonts := flag.String("bold-fonts", "", `the bold ones (zzz: segoeuib.ttf,msyhbd.ttc)`)
	flag.Parse()
	// Without them, the sample's Vietnamese and Chinese names show missing glyphs, as the Go font has neither.
	if *fonts != "" || *boldFonts != "" {
		overlay.UseFonts(paths(*fonts), paths(*boldFonts))
	}
	if *icon != "" {
		write(filepath.Dir(*icon), filepath.Base(*icon), overlay.Icon(256))
		write(filepath.Dir(*icon), "icon16.png", overlay.Icon(16))
	}
	list, err := icons.MartialArts()
	if err != nil {
		fail(err)
	}
	arts := overlay.Arts{}
	for _, a := range list {
		arts[a.ID] = overlay.ArtInfo{Name: a.Name, Category: a.Category}
	}
	// Size 100%, opacity 0.9: the settings' defaults.
	scale := overlay.Scale(*height, 100)
	now := time.Now()

	chip := overlay.Chip(overlay.ChipInput{Online: true, Link: "online", Active: "A", Weapons: [2]overlay.ChipArm{
		{Art: "nameless-sword", Status: "ready"},
		{Art: "strategic-sword", Status: overlay.WeaponStatus(protocol.StatusCooling, 23*time.Second, true)},
	}}, arts, scale, 0.9)
	write(*out, "chip.png", chip)
	write(*out, "chip-offline.png", overlay.Chip(overlay.ChipInput{Link: "can't reach the server, retrying",
		Notes: []string{"HUD not found: open Settings for a snapshot"}}, arts, scale, 0.9))

	in := overlay.CommanderInput{Members: sample(now), Casts: casts(now), Now: now, Online: true, Received: true,
		Hint: "F10 hide · Shift+F10 view"}
	// In the order of overlay's view numbers: BySkill, ByMember, RecentCasts.
	for v, name := range []string{"by-skill", "by-member", "recent-casts"} {
		in.View = v
		write(*out, "commander-"+name+".png", overlay.Commander(in, arts, scale, 0.9))
	}
	in.View, in.Online, in.Link = overlay.BySkill, false, "offline, retrying"
	write(*out, "commander-offline.png", overlay.Commander(in, arts, scale, 0.9))

	// The Advanced layout's capture region (x 0.74–0.88, y 0.82–0.965 of a 16:9 client area).
	r := image.Rect(int(0.74*float64(*height)*16/9), int(0.82*float64(*height)), int(0.88*float64(*height)*16/9), int(0.965*float64(*height)))
	write(*out, "debug.png", overlay.Debug(overlay.DebugInput{Layout: detect.Advanced, ClientW: *height * 16 / 9, ClientH: *height,
		Region: r, Lines: []string{"A nameless-sword (in hand) ready", "B strategic-sword ~23s"}}, scale))
}

// m is one sample member: its weapons in slots A and B, and each one's guild skill time left.
type m struct {
	name     string
	squad    int
	active   string
	a, b     string
	ra, rb   int // seconds until ready, 0 ready
	offline  bool
	hidden   bool // HUD hidden
	notInGvG bool // outside Guild War
}

// sample is a mock guild at one moment: every category, an offline member, one with the HUD hidden, one outside
// Guild War with a weapon not recognized, and off-hand estimates.
func sample(now time.Time) []protocol.MemberView {
	list := []m{
		{"DinhDang", 1, "A", "nameless-sword", "strategic-sword", 0, 34, false, false, false},
		{"nhong", 1, "B", "panacea-fan", "soulshade-umbrella", 12, 0, false, false, false},
		{"Hoshimi", 1, "A", "infernal-twinblades", "mortal-rope-dart", 47, 0, false, false, false},
		{"JohannS", 2, "A", "stormbreaker-spear", "heavenquaker-spear", 8, 52, false, false, false},
		{"Lycheee", 2, "A", "snowparting-blade", "thundercry-blade", 55, 0, false, false, false},
		{"Maisonbl", 2, "B", "inkwell-fan", "vernal-umbrella", 0, 19, false, false, false},
		{"SSR", 3, "A", "trialedge-spear", "peakwane-spear", 0, 26, false, false, false},
		{"Initiate", 3, "B", "nameless-sword", "nameless-spear", 3, 0, false, false, false},
		{"Gerniii", 3, "A", "skystrike-gauntlets", "riven-twinblades", 0, 0, false, false, false},
		{"Lạc Vũ Hoa", 4, "A", "panacea-fan", "museflow-drum", 38, 0, false, true, false},
		{"Hihihehe", 4, "B", "everspring-umbrella", "willowbend-fan", 14, 6, false, false, false},
		{"风离", 4, "A", "phalanxbane-blade", "skygrasp-rope-dart", 0, 0, true, false, false},
		{"Newbie", 5, "A", "heavenwill-gauntlet", "", 0, 0, false, false, true},
	}
	var out []protocol.MemberView
	for i, x := range list {
		v := protocol.MemberView{ID: fmt.Sprintf("id%02d", i), Name: x.name, Squad: x.squad, Online: !x.offline,
			Active: x.active, HUDHidden: x.hidden, InGuildWar: !x.notInGvG}
		for j, art := range []string{x.a, x.b} {
			left := []int{x.ra, x.rb}[j]
			w := protocol.WeaponView{Slot: []string{"A", "B"}[j], MartialArt: art, Status: protocol.StatusReady,
				Estimated: x.active != []string{"A", "B"}[j]}
			if left > 0 {
				w.Status, w.ReadyAt = protocol.StatusCooling, now.Add(time.Duration(left)*time.Second).UnixMilli()
			}
			v.Weapons = append(v.Weapons, w)
		}
		out = append(out, v)
	}
	return out
}

// casts is a recent-casts feed for sample, oldest first, by its members' ids.
func casts(now time.Time) []protocol.CastView {
	return []protocol.CastView{
		{ID: "id03", MartialArt: "stormbreaker-spear", At: now.Add(-52 * time.Second).UnixMilli()},
		{ID: "id00", MartialArt: "strategic-sword", At: now.Add(-26 * time.Second).UnixMilli()},
		{ID: "id09", MartialArt: "panacea-fan", At: now.Add(-22 * time.Second).UnixMilli()},
		{ID: "id02", MartialArt: "infernal-twinblades", At: now.Add(-13 * time.Second).UnixMilli()},
		{ID: "id04", MartialArt: "snowparting-blade", At: now.Add(-5 * time.Second).UnixMilli()},
	}
}

// write saves img as a PNG in dir; any error ends the program.
func write(dir, name string, img image.Image) {
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		fail(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		fail(err)
	}
	fmt.Println("wrote", filepath.Join(dir, name))
}

// paths splits a comma-separated list of files, dropping empty entries.
func paths(list string) []string {
	var out []string
	for _, p := range strings.Split(list, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// fail prints err and exits with status 1.
func fail(err error) {
	fmt.Fprintln(os.Stderr, "preview:", err)
	os.Exit(1)
}
