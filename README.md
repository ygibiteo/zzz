# zzz: Guild War skill tracker

zzz reads your two Guild War skills off the Where Winds Meet HUD and shares them with your guild's zzz server, so
anyone with the commander view on sees who has which guild skill ready and who just cast it. It only reads the
screen: no game memory, no injection, no input.

Unofficial fan project, not affiliated with Everstone Studios or NetEase. How it works, case by case:
[docs/zzz.md](docs/zzz.md).

## Download

Get `zzz.exe` from the newest release on the [Releases](https://github.com/ygibiteo/zzz/releases) page (marked
pre-release while zzz is being tested). Optional check in PowerShell: `(Get-FileHash zzz.exe).Hash` must match the
line for `zzz.exe` in `SHA256SUMS.txt`.

Windows asks for administrator rights when zzz starts: the game runs as administrator, and Windows keeps a
lower-privilege app from seeing your hotkeys while the game is in front. Play in borderless or windowed mode: an
exclusive fullscreen game covers every overlay.

## Connect

Your guild's host gives you the server address, and a password if there is one. zzz opens its settings page on
first run (and from its tray icon): type them in with your name. Your UID is read from the bottom-left of the game
screen; type it only if the page says it can't be read.

Hotkeys: `F10` shows the commander view, `Shift+F10` switches its view, `Ctrl+F10` lets you drag the overlays
(press again to lock them), `Ctrl+Shift+F10` saves a snapshot for a bug report. All can be changed in settings.

## Run from source instead of the downloaded exe

Needs 64-bit Windows 10 (version 2004 or later) or 11, and Go (free, about 70 MB).

1. Install Go: `winget install GoLang.Go`, or https://go.dev/dl. An older Go downloads the version zzz needs by
   itself the first time.
2. Get the code: `git clone https://github.com/ygibiteo/zzz.git`, or Code → Download ZIP.
3. Then either:
   1. Build your own exe: double-click `build.cmd`, then double-click the `zzz.exe` it writes.
   2. Or run it without an exe: open Terminal as administrator (Win+X → Terminal (Admin)), then

          cd <where you put zzz>
          go run ./cmd/zzz

      It has to be an administrator terminal: zzz asks for administrator rights, and Windows refuses to start it
      from a normal one ("The requested operation requires elevation").

zzz keeps its settings, log, snapshots and recordings in `%AppData%\zzz`.

## Development

The detection, tracking, connection and drawing code is plain Go, so it runs and is checked on any OS:

    go run ./cmd/replay -check testdata    # detection and the tracker on every test crop (CI runs this)
    go run ./cmd/replay -time testdata     # what a frame costs at 4K
    go run ./cmd/preview                   # draws the overlays from sample data into PNGs
    GOOS=windows go build ./cmd/zzz        # the Windows client

`testdata/` holds crops of the game's skill cluster; [AGENTS.md](AGENTS.md) explains the layout and the rules, and
[docs/zzz.md](docs/zzz.md) every behavior.

## License

[MIT](LICENSE). The libraries zzz is built with are listed in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).
