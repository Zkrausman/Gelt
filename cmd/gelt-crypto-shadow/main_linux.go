// Command gelt-crypto-shadow runs one bounded, read-only paper observation.
// Scheduling and credentials belong to the separately approved systemd unit.
package main

import (
	"os"

	"gelt/pkg/ai"
)

func main() {
	os.Exit(ai.CryptoShadowMain(os.Args[1:], os.Stdout))
}
