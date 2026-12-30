// Command gelt-qualify evaluates offline qualification inputs and Train+Val manifests.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"gelt/internal/buildinfo"
	"gelt/pkg/backtest"
	_ "gelt/pkg/notify"    // Bind the default alert dispatcher.
	_ "gelt/pkg/robinhood" // Bind read-only market data.
)

func main() {
	if buildinfo.PrintVersion("gelt-qualify") {
		return
	}
	if batch50Requested(os.Args[1:]) {
		os.Exit(batch50(os.Args[1:]))
	}
	if batch49Requested(os.Args[1:]) {
		os.Exit(batch49(os.Args[1:]))
	}
	if batch48Requested(os.Args[1:]) {
		os.Exit(batch48(os.Args[1:]))
	}
	if batch46Requested(os.Args[1:]) {
		os.Exit(batch46(os.Args[1:]))
	}
	if batch45Requested(os.Args[1:]) {
		os.Exit(batch45(os.Args[1:]))
	}
	if sizingRequested(os.Args[1:]) {
		os.Exit(cryptoSizing(os.Args[1:]))
	}
	if vetoCrisisRequested(os.Args[1:]) {
		os.Exit(vetoCrisisScreen(os.Args[1:]))
	}
	if compressionRequested(os.Args[1:]) {
		os.Exit(cryptoCompression(os.Args[1:]))
	}
	if weeklyRequested(os.Args[1:]) {
		os.Exit(weeklyCadence(os.Args[1:]))
	}
	if shyRequested(os.Args[1:]) {
		os.Exit(shyCarryScreen(os.Args[1:]))
	}
	if overlayRequested(os.Args[1:]) {
		os.Exit(combinedOverlay(os.Args[1:]))
	}
	if crisisRequested(os.Args[1:]) {
		os.Exit(crisisScreen(os.Args[1:]))
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-crypto-washout-screen":
			os.Exit(washoutScreen(os.Args[2:]))
		case "-capped-core-ablation":
			os.Exit(cappedCoreAblation(os.Args[2:]))
		case "-voltarget-stress":
			os.Exit(volTargetStress(os.Args[2:]))
		case "-plateau-120d", "-plateau-signedvar", "-plateau-conjunction":
			os.Exit(plateau(os.Args[1], os.Args[2:]))
		case "-dossier":
			os.Exit(dossier(os.Args[2:]))
		case "-barbell-manifest", "-etf-tape", "-crypto-tape", "-out":
			os.Exit(barbellManifest(os.Args[1:]))
		}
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
