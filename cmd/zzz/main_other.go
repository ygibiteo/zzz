//go:build !windows

package main

import (
	"fmt"
	"os"
)

// zzz reads a Windows game's screen. On other systems, go run ./cmd/replay checks detection and
// go run ./cmd/preview draws the overlays. This file keeps the command building there, so GOOS=linux go vet ./...
// passes.
func main() {
	fmt.Fprintf(os.Stderr, "zzz %s runs on Windows. Here, try go run ./cmd/replay testdata or go run ./cmd/preview.\n", version)
	os.Exit(1)
}
