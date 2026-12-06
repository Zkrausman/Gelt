package main

import (
	"context"
	"errors"
	"io"
	"os"

	"gelt/pkg/broker"
	"gelt/pkg/config"
)

const paperAccountHelp = "Usage: gelt paper-account\n" +
	"Explicit read-only paper account diagnostic (one network request).\n" +
	"Requires APCA_API_BASE_URL, APCA_API_KEY_ID and APCA_API_SECRET_KEY in the process environment.\n" +
	"Only the exact approved HTTPS paper endpoint is accepted; no account fields are printed.\n" +
	"Success validates a read, not trading readiness or execution authority.\n"

const paperAccountSuccess = "Paper account diagnostic: read validated (read-only; not execution authority).\n"

type paperAccountRead func(context.Context, string, string, string) error

func readPaperAccount(ctx context.Context, base, key, secret string) error {
	reader, err := broker.NewPaperAccountReader(base)
	if err != nil {
		return err
	}
	_, err = reader.ReadAccount(ctx, key, secret)
	return err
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
	if len(args) != 0 {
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
	if err := read(ctx, base, key, secret); err != nil {
		switch {
		case errors.Is(err, broker.ErrPaperAccountConfig):
			return fail("invalid_configuration")
		case errors.Is(err, broker.ErrPaperAccountResponse):
			return fail("invalid_response")
		default:
			return fail("read_unavailable")
		}
	}
	n, err := io.WriteString(stdout, paperAccountSuccess)
	if err != nil || n != len(paperAccountSuccess) {
		return fail("output_error")
	}
	return 0
}
