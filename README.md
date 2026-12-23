# zzz: Guild War skill tracker

zzz reads your two Guild War skills off the Where Winds Meet HUD and shares them with your
guild's zzz server, so anyone with the commander view on sees who has which guild skill ready
and who just cast it. It only reads the screen: no game memory, no injection, no input.

Status: in development. Download and run-from-source steps arrive with the first release.

Unofficial fan project, not affiliated with Everstone Studios or NetEase.

## Development

Go 1.26 or later. The detection code is plain Go, so it runs on any OS:

    go run ./cmd/replay -check testdata    # recognition and cooldown numbers on every test crop
    GOOS=windows go build ./cmd/zzz        # the Windows client

`testdata/` holds crops of the game's skill cluster; [AGENTS.md](AGENTS.md) explains the layout and the rules.

## License

[MIT](LICENSE)
