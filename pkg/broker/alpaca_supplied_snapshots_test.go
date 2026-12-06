package broker

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestSuppliedOptionSnapshotsSharesM7Parser(t *testing.T) {
	body := []byte(chainPage(optionTestCall, optionTestSnapshot, "null"))
	symbols := []string{optionTestPut, optionTestCall}
	got, err := DecodeSuppliedOptionSnapshots(body, symbols, "indicative")
	if err != nil {
		t.Fatal(err)
	}
	want := []SuppliedOptionObservation{
		{Symbol: optionTestCall, Returned: true, Quote: &SuppliedOptionQuote{
			Bid: "0", Ask: "0.25", Timestamp: "2026-08-20T14:03:04.123456789Z",
		}},
		{Symbol: optionTestPut, Returned: false},
	}
	if !reflect.DeepEqual(got.Observations, want) || got.Report.MissingSnapshots != 1 ||
		!strings.Contains(got.Report.Text, "Supplied option snapshots (source unverified)") {
		t.Fatalf("unexpected supplied observations: %+v", got)
	}
	reader, attempts := optionsFixture(t, []optionFixtureStep{
		{"data.alpaca.markets", optionsDataPath, snapshotQuery("indicative", "", symbols...), 0, string(body)},
	})
	networkFixtureReport, err := reader.ReadSnapshots(context.Background(), optionTestKey, optionTestSecret, symbols, "indicative")
	if err != nil || attempts.Load() != 1 {
		t.Fatalf("M7 loopback fixture failed: %v", err)
	}
	expectedText := strings.Replace(networkFixtureReport.Text, "Market-data option snapshots", "Supplied option snapshots (source unverified)", 1)
	if got.Report.Text != expectedText {
		t.Fatal("supplied decoder diverged from M7 reader projection")
	}
}

func TestSuppliedOptionSnapshotsUnknownAndInvalid(t *testing.T) {
	got, err := DecodeSuppliedOptionSnapshots([]byte(chainPage(optionTestCall, `{"latestQuote":null}`, "null")), []string{optionTestCall}, "opra")
	if err != nil || len(got.Observations) != 1 || !got.Observations[0].Returned || got.Observations[0].Quote != nil ||
		!strings.Contains(got.Report.Text, "quote=N/A") {
		t.Fatal("missing quote was not represented as unknown")
	}
	for _, tc := range []struct {
		name, body, feed string
		symbols          []string
		want             error
	}{
		{"nonterminal", chainPage(optionTestCall, optionTestSnapshot, `"next"`), "indicative", []string{optionTestCall}, ErrOptionsReadResponse},
		{"absent-token", `{"snapshots":{}}`, "indicative", []string{optionTestCall}, ErrOptionsReadResponse},
		{"wrong-symbol", chainPage(optionTestPut, optionTestSnapshot, "null"), "indicative", []string{optionTestCall}, ErrOptionsReadResponse},
		{"invalid-observation", chainPage(optionTestCall, `{"latestQuote":{"bp":0}}`, "null"), "indicative", []string{optionTestCall}, ErrOptionsReadResponse},
		{"oversize", strings.Repeat("x", optionsBodyLimit+1), "indicative", []string{optionTestCall}, ErrOptionsReadResponse},
		{"invalid-feed", chainPage(optionTestCall, optionTestSnapshot, "null"), "", []string{optionTestCall}, ErrOptionsReadConfig},
		{"duplicate-selection", chainPage(optionTestCall, optionTestSnapshot, "null"), "indicative", []string{optionTestCall, optionTestCall}, ErrOptionsReadConfig},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeSuppliedOptionSnapshots([]byte(tc.body), tc.symbols, tc.feed)
			if err != tc.want || !reflect.DeepEqual(got, SuppliedOptionsPage{}) {
				t.Fatalf("invalid supplied page produced data or wrong diagnostic: %v", err)
			}
		})
	}
}
