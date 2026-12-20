// Command gelt-qualify reads a pinned offline holdout from stdin.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"gelt/pkg/backtest"
)

func main() {
	if len(os.Args) != 5 {
		fmt.Fprintln(os.Stderr, "usage: gelt-qualify packet.json plan.json PLAN_SHA256 TAPE_SHA256 < tape.json")
		os.Exit(2)
	}
	root, err := os.OpenRoot(".")
	if err != nil {
		os.Exit(2)
	}
	packet, e1 := root.ReadFile(os.Args[1])
	plan, e2 := root.ReadFile(os.Args[2])
	if root.Close() != nil || e1 != nil || e2 != nil {
		fmt.Fprintln(os.Stderr, "cannot read packet or plan")
		os.Exit(2)
	}
	r := backtest.Qualify(packet, plan, os.Args[3], os.Args[4], os.Stdin)
	if json.NewEncoder(os.Stdout).Encode(r) != nil {
		os.Exit(2)
	}
	if r.Status != "PASS" {
		os.Exit(1)
	}
}
