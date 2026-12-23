# zzz - Agent Guide

Read this before changing anything. zzz reads the Where Winds Meet skill cluster and shares each member's Guild
War skills with the guild's zzz-server (a private repo, `ygibiteo/zzz-server`, which imports `protocol/` from here).

## Layout

- `protocol/` - messages between client and server. Standard library only: the private server imports it. Change it
  here first, release, then move zzz-server to that tag.
- `internal/detect/` - layouts, icon signatures, the state reader, the digit reader, the martial art decision.
  Plain Go with no Windows calls, so it runs and is checked on any OS.
- `internal/icons/` - built-in data: `library.json` and `digits.json` (made by `cmd/iconlib`), `martial-arts.json`
  (edited by hand).
- `internal/captures/` and `testdata/` - crops of the skill cluster with what each should read as.
- `cmd/iconlib` - maintainer tool: crops, the font, the library. `cmd/replay` - runs detection over the crops.
- `cmd/zzz` - the Windows client.

## Rules that are easy to break

- **Never commit a full screenshot or anything that shows a UID.** `testdata/` holds crops of the skill cluster
  only. `digits.json` is built locally from a UID line passed on the command line and never saved; it keeps only
  averaged character shapes.
- **A frame that doesn't count changes nothing.** A guild skill state needs 2 counted frames, a swap 3, a new
  martial art 5. Unknown is never "ready" or "cooling".
- **A non-match never replaces a weapon.** Keeping the weapon in hand needs one confirming icon; changing it needs
  the full rule in `detect.Identify`, with both icons agreeing.
- **Look-alike icons** (the umbrellas' Specials, Heavenquaker's and Nameless Spear's) never pick a martial art out;
  the other icon does. The library finds them itself.
- **A running cooldown beats "blocked".** Dark with no number means blocked only if the skill was ready.
- Coordinates are shares of the game's client area; only 16:9 is supported.

## Checks

No unit tests, by the owner's choice; the replay check guards detection:

- `go run ./cmd/replay -check testdata` must pass (CI runs it). It also fails when `library.json` is stale.
- After adding or changing a crop: `go run ./cmd/iconlib library`, then the replay check.
- `gofmt -l .` must print nothing; `GOOS=windows go vet ./...` and `GOOS=linux go vet ./...` must pass.

Comments explain the why, in plain English.
