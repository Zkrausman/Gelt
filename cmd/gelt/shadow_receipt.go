package main

import (
	"encoding/json"
	"fmt"
	"io"

	"gelt/pkg/shadow"
)

const shadowReceiptHelp = "Usage: gelt shadow-receipt JOURNAL.json\n" +
	"Offline synthetic request, acknowledgment and fill receipt replay only.\n" +
	"Supply an explicit 64 KiB-or-smaller fictional JSON journal; no order submission or account access.\n"

func runShadowReceipt(args []string, stdout, stderr io.Writer) int {
	fail := func(code string) int {
		if stderr != nil {
			_, _ = fmt.Fprintln(stderr, "shadow-receipt: "+code)
		}
		return 1
	}
	if len(args) != 1 {
		return fail("invalid_arguments")
	}
	if stdout == nil {
		return fail("output_error")
	}
	f, err := openOfflineCSV(args[0])
	if err != nil {
		return fail("input_file")
	}
	data, readErr := io.ReadAll(io.LimitReader(f, shadow.SyntheticOrderJournalMaxBytes+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil {
		return fail("input_file")
	}
	if len(data) > shadow.SyntheticOrderJournalMaxBytes {
		return fail("resource_limit")
	}
	_, receipt, err := shadow.RoundTripSyntheticOrderJournal(data)
	if err != nil {
		return fail("invalid_journal")
	}
	body, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return fail("invalid_journal")
	}
	body = append(body, '\n')
	if n, err := stdout.Write(body); err != nil || n != len(body) {
		return fail("output_error")
	}
	return 0
}
