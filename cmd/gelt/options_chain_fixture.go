package main

import (
	"errors"
	"fmt"
	"io"

	"gelt/pkg/broker"
)

const optionsChainFixtureHelp = "Usage: gelt options-chain UNDERLYING EXPIRY FEED PAGE.json [PAGE2.json [PAGE3.json]]\n" +
	"Usage: gelt options-chain --lookup UNDERLYING EXPIRY FEED [--strike-min PRICE] [--strike-max PRICE] [--type call|put] [--max-pages N] [--json]\n" +
	"Usage: gelt options-chain --enrich INPUT.json --spot PRICE --rate RATE --as-of RFC3339 [--max-quote-age DURATION]\n" +
	"Offline fixture viewing and --enrich perform no network request.\n" +
	"Supply one to three local JSON response bodies in declared page order.\n" +
	"EXPIRY is YYYY-MM-DD; FEED is indicative or opra (a declaration only).\n" +
	"Offline fixture pages are limited to 256 KiB; explicit lookup pages are limited to 2 MiB.\n" +
	"Explicit lookup sends at most 100 snapshots per page; --max-pages defaults to 20 and accepts 1 through 50.\n" +
	"Strike bounds are nonnegative decimal prices; minimum must not exceed maximum.\n" +
	"--json emits the validated report and selection metadata as JSON.\n" +
	"Offline mode reads no credentials and has no transport.\n" +
	"Explicit --lookup uses private project-local .env literals APCA_API_BASE_URL, APCA_API_KEY_ID and APCA_API_SECRET_KEY.\n" +
	"The base must be the exact approved HTTPS paper account origin; option snapshots use Alpaca’s separate fixed HTTPS market-data origin.\n" +
	"No order or account operation, provider fallback or entitlement claim.\n"

func runOptionsChainFixture(args []string, stdout, stderr io.Writer) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = fmt.Fprintln(stderr, "options-chain: "+code)
		}
		return 1
	}
	if len(args) < 4 || len(args) > 3+broker.OptionsChainFixtureMaxPages {
		return fail("invalid_arguments")
	}
	if stdout == nil {
		return fail("output_error")
	}
	pages := make([][]byte, 0, len(args)-3)
	for _, path := range args[3:] {
		// Reuse the offline regular-file descriptor admission on Linux, not a
		// path precheck or an unbounded read. No input file is modified.
		f, err := openOfflineCSV(path)
		if err != nil {
			return fail("input_file")
		}
		body, readErr := io.ReadAll(io.LimitReader(f, broker.OptionsChainFixtureMaxPageBytes+1))
		closeErr := f.Close()
		if readErr != nil || closeErr != nil {
			return fail("input_file")
		}
		if len(body) > broker.OptionsChainFixtureMaxPageBytes {
			return fail("invalid_fixture")
		}
		pages = append(pages, body)
	}
	report, err := broker.ReplayOptionsChainFixture(args[0], args[1], args[2], pages)
	if err != nil {
		switch {
		case errors.Is(err, broker.ErrOptionsReadConfig):
			return fail("invalid_arguments")
		case errors.Is(err, broker.ErrOptionsReadPageLimit):
			return fail("page_limit")
		default:
			return fail("invalid_fixture")
		}
	}
	if n, err := io.WriteString(stdout, report.Text); err != nil || n != len(report.Text) {
		return fail("output_error")
	}
	return 0
}
