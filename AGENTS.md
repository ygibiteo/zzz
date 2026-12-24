# zzz - Agent Guide

Read this before changing anything. zzz reads the Where Winds Meet skill cluster and shares each member's Guild
War skills with the guild's server, which imports `protocol/` from here. Every behavior, rule and threshold is described in [docs/zzz.md](docs/zzz.md): **update it in the same commit as
any behavior change.**

## Layout

- `protocol/` - messages between client and server. Standard library only, so the server imports it without the
  client's dependencies. Change it here first and release; the server then moves to that tag.
- `internal/detect/` - layouts, icon signatures, the state reader, the digit and UID readers, the martial art
  decision (`Identify`, and `Compare` for keeping the weapon in hand), and the per-frame `Reader`.
- `internal/track/` - the runtime rules: counted frames, swaps, countdowns, guild skill states and timers.
- `internal/engine/` - frames to the tracker's view: layout choice, the UID, the regions to capture.
- `internal/link/` - the WebSocket connection to the server.
- `internal/overlay/` - draws the chip, the commander view and the debug boxes into images.
- `internal/settings/`, `internal/hotkey/`, `internal/recorder/`, `internal/applog/` - settings and their local
  page, hotkey matching, recordings and snapshots, the log.
- `internal/win/` - Windows only: the game window, capture, overlay windows, Raw Input, system calls.
- `internal/icons/` - built-in data: `library.json` and `digits.json` (made by `cmd/iconlib`), `martial-arts.json`
  (edited by hand).
- `internal/captures/` and `testdata/` - crops of the skill cluster with what each should read as.
- `cmd/zzz` - the Windows client. `cmd/replay` - the checks. `cmd/preview` - overlay PNGs. `cmd/iconlib` -
  maintainer tool: crops, the font, the library.

Everything except `internal/win` and `cmd/zzz`'s `*_windows.go` is plain Go and runs on any OS.

## Rules that are easy to break

- **The server is private.** Never name or link its repository here, in code, docs, commit messages or releases:
  it's "the server".
- **Never commit a full screenshot or anything that shows a UID.** `testdata/` holds crops of the skill cluster
  only. `digits.json` is built locally from a UID line passed on the command line and never saved; it keeps only
  averaged character shapes. The recorder saves cluster crops only, never the UID strip. Never log a UID or a
  password; the settings page shows the UID masked.
- **A frame that doesn't count changes nothing.** A guild skill state needs 2 counted frames, a swap 3, a new
  martial art 5. Unknown is never "ready" or "cooling".
- **A non-match never replaces a weapon.** Keeping the weapon in hand needs one confirming icon (or numbers that
  continue its countdowns); changing it needs the full rule in `detect.Identify`, with both icons agreeing, from
  icons at most half covered.
- **Look-alike icons** (the umbrellas' Specials, Heavenquaker's and Nameless Spear's) never pick a martial art out;
  the other icon does. The library finds them itself.
- **A running cooldown beats "blocked".** Dark with no number means blocked only if the skill was ready.
- **Under a second the HUD shows tenths ("0.7").** The decimal point must survive reading, or it becomes 7 seconds;
  the tracker uses whole seconds only.
- **A cast is only a cast from a state read on the HUD.** A cooldown zzz didn't see start (at start, after a swap or
  a gap) is read, not reported as a cast.
- **Guild War only after the guild skill's own face** (`detect.GuildFace`): outside it the same spot reads as
  anything, ready and cooling included.
- **TAB isn't read**: it shows the weapon you'd swap to, some martial arts share it, and it goes dark after a TAB
  swap. Covered icons are told apart by their cooldown numbers instead.
- **Every zzz window is excluded from capture** (`WDA_EXCLUDEFROMCAPTURE`); zzz reads the screen it draws on.
- **Hotkeys come from Raw Input**, not `RegisterHotKey`, which doesn't fire with the game in front. The manifest
  asks for administrator rights because the game runs elevated. zzz reads no gameplay keys and sends no input.
- **One goroutine owns the engine and tracker; capture never waits for detection, detection never waits for the
  network** (the link keeps only the newest state). The UI thread only draws and hands keys over; never call
  `UI.DoWait` from it.
- **Settings change only through `app.update`**, which touches its caller's fields under the lock; the settings page
  never writes positions, so a page loaded before a drag can't undo it.
- Coordinates are shares of the game's client area; only 16:9 is supported.

## Checks

No unit tests, by the owner's choice; the replay check guards detection and the tracker:

- `go run ./cmd/replay -check testdata` must pass (CI runs it). It also fails when `library.json` is stale.
- After adding or changing a crop: `go run ./cmd/iconlib library`, then the replay check.
- `go run ./cmd/replay -time testdata`: a frame must stay under 1 ms and 50 KB at 4K.
- `gofmt -l .` must print nothing; `GOOS=windows go vet ./...` and `GOOS=linux go vet ./...` must pass.
- After changing the manifest or icon: `cd cmd/zzz && go run github.com/tc-hib/go-winres@v0.3.3 make --in
  ../../winres/winres.json --arch amd64` (the icon PNGs come from `go run ./cmd/preview -icon winres/icon.png`).

## Commits

- **No co-author trailers.** Commits are the owner's alone: no `Co-authored-by:` or `Made-with:` lines. Cursor's
  agent adds `Co-authored-by: … <cursoragent@cursor.com>` to every `git commit` while its Commit Attribution setting
  is on, so check `git log -1 --format=%B` after committing and amend it away before pushing.

## Comments

Comments explain the why, in plain English, for a reader who knows Go but not this code. Every package, type and
function that isn't obvious says what it's for; tricky steps (thresholds, ordering, concurrency, Windows quirks)
say why they're done that way. Don't restate the code, and don't describe history ("now", "used to"): that
belongs in the commit message.
