// Command zzz is the Windows client: it reads your Guild War skills off the HUD and shares them with your guild's
// zzz-server. It is in development; until the client lands, this build only proves the release pipeline.
package main

import "fmt"

// version is set by CI: -X main.version=1.0.<run number>.
var version = "dev"

func main() {
	fmt.Println("zzz", version, "is in development: nothing to run yet. See https://github.com/ygibiteo/zzz")
}
