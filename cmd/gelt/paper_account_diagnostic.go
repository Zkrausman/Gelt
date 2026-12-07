package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	"gelt/pkg/broker"
	"gelt/pkg/config"
)

const paperAccountHelp = "Usage: gelt paper-account [--json]\n" +
	"Explicit read-only paper account diagnostic (one network request).\n" +
	"Requires APCA_API_BASE_URL, APCA_API_KEY_ID and APCA_API_SECRET_KEY in the process environment.\n" +
	"Only the exact approved HTTPS paper endpoint is accepted; text mode prints no account fields.\n" +
	"--json emits only status, buying_power, equity, cash, options_approved_level and paper_endpoint_verified.\n" +
	"Success validates a read, not trading readiness or execution authority.\n"

const paperAccountSuccess = "Paper account diagnostic: read validated (read-only; not execution authority).\n"

type paperAccountRead func(context.Context, string, string, string) (broker.PaperAccountSnapshot, error)

func readPaperAccount(ctx context.Context, base, key, secret string) (broker.PaperAccountSnapshot, error) {
	reader, err := broker.NewPaperAccountReader(base)
	if err != nil {
		return broker.PaperAccountSnapshot{}, err
	}
	return reader.ReadAccount(ctx, key, secret)
}

func runPaperAccount(args []string, stdout, stderr io.Writer) int {
	return runPaperAccountDiagnostic(context.Background(), args, stdout, stderr, os.Getenv, readPaperAccount)
}

func runPaperAccountDiagnostic(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string, read paperAccountRead) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = io.WriteString(stderr, "paper-account: "+code+"\n")
		}
		return 1
	}
	jsonOutput := len(args) == 1 && args[0] == "--json"
	if len(args) != 0 && !jsonOutput {
		return fail("invalid_arguments")
	}
	if stdout == nil {
		return fail("output_error")
	}
	base, err := config.NormalizePaperAlpacaBaseURL(getenv("APCA_API_BASE_URL"))
	if err != nil {
		return fail("invalid_configuration")
	}
	key, secret := getenv("APCA_API_KEY_ID"), getenv("APCA_API_SECRET_KEY")
	if key == "" || secret == "" {
		return fail("invalid_configuration")
	}
	snapshot, err := read(ctx, base, key, secret)
	if err != nil {
		switch {
		case errors.Is(err, broker.ErrPaperAccountConfig):
			return fail("invalid_configuration")
		case errors.Is(err, broker.ErrPaperAccountResponse):
			return fail("invalid_response")
		default:
			return fail("read_unavailable")
		}
	}
	output := paperAccountSuccess
	if jsonOutput {
		payload, err := json.Marshal(paperAccountJSON{Status: snapshot.Status, BuyingPower: snapshot.BuyingPower, Equity: snapshot.Equity, Cash: snapshot.Cash, OptionsApprovedLevel: snapshot.OptionsApprovedLevel, PaperEndpointVerified: true})
		if err != nil {
			return fail("output_error")
		}
		output = string(payload) + "\n"
	}
	n, err := io.WriteString(stdout, output)
	if err != nil || n != len(output) {
		return fail("output_error")
	}
	return 0
}

// paperAccountJSON deliberately exposes only the user-requested allowlist.
// Snapshot identity, currency, account flags, account numbers and credentials
// are never included in this output.
type paperAccountJSON struct {
	Status                string `json:"status"`
	BuyingPower           string `json:"buying_power"`
	Equity                string `json:"equity"`
	Cash                  string `json:"cash"`
	OptionsApprovedLevel  int    `json:"options_approved_level"`
	PaperEndpointVerified bool   `json:"paper_endpoint_verified"`
}
