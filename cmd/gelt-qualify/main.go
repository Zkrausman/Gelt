// Command gelt-qualify evaluates offline qualification inputs and Train+Val manifests.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"gelt/pkg/backtest"
	_ "gelt/pkg/notify"    // Bind the default alert dispatcher.
	_ "gelt/pkg/robinhood" // Bind read-only market data.
)

func main() {
	if slices.Contains(os.Args[1:], "-barbell-manifest") {
		os.Exit(barbellManifest(os.Args[1:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "-dossier" {
		os.Exit(dossier(os.Args[2:]))
	}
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
	if e1 != nil || e2 != nil {
		_ = root.Close()
		fmt.Fprintln(os.Stderr, "cannot read packet or plan")
		os.Exit(2)
	}
	r := backtest.QualifyOnce(root, packet, plan, os.Args[3], os.Args[4], os.Stdin)
	if root.Close() != nil {
		os.Exit(2)
	}
	if json.NewEncoder(os.Stdout).Encode(r) != nil {
		os.Exit(2)
	}
	if r.Status != "PASS" {
		os.Exit(1)
	}
}

func dossier(args []string) int {
	if len(args) != 2 && (len(args) != 3 || args[2] != "markdown") {
		fmt.Fprintln(os.Stderr, "usage: gelt-qualify -dossier DIR MANIFEST_SHA256 [markdown]")
		return 2
	}
	root, err := os.OpenRoot(args[0])
	if err == nil {
		defer func() { _ = root.Close() }()
	}
	report := backtest.ReadDossier(root, args[1])
	if len(args) == 3 {
		_, err = fmt.Fprint(os.Stdout, report.Markdown)
	} else {
		err = json.NewEncoder(os.Stdout).Encode(report)
	}
	if err != nil {
		return 2
	}
	if report.Status != "PASS" {
		return 1
	}
	return 0
}
