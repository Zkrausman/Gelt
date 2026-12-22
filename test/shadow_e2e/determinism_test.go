//go:build linux

package shadow_e2e

import (
	"bytes"
	"encoding/json"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
	"gelt/pkg/notify"
	"gelt/pkg/store"
)

// Five paired days reach the first fills on the rising fixture. Keep the
// same warmup on the flat control, with a fresh workspace for every replay.
func fiveDays(t *testing.T) []shadowfleet.Bar {
	t.Helper()
	old := http.DefaultTransport
	http.DefaultTransport = noNetwork{t}
	t.Cleanup(func() { http.DefaultTransport = old })
	raw, err := os.ReadFile("testdata/bars.json")
	check(t, err)
	var bars []shadowfleet.Bar
	check(t, json.Unmarshal(raw, &bars))
	require(t, len(bars) >= 10, "short fixture")
	return bars[:10]
}

func tapeBytes(t *testing.T, bars []shadowfleet.Bar) []byte {
	t.Helper()
	raw, err := json.Marshal(bars)
	check(t, err)
	return raw
}

func replayInput(t *testing.T, raw []byte) shadowfleet.Options {
	t.Helper()
	o := options(t)
	o.Tape = filepath.Join(o.Dir, "input.json")
	check(t, os.WriteFile(o.Tape, raw, 0600))
	return o
}

func TestDeterministicSummaryBytes(t *testing.T) {
	raw := tapeBytes(t, fiveDays(t))
	var first []byte
	for range 2 {
		o := replayInput(t, raw)
		result, err := wiring.Replay(t.Context(), o)
		check(t, err)
		published, err := os.ReadFile(filepath.Join(o.Dir, "spine", "reports", "shadow-status.json"))
		check(t, err)
		require(t, bytes.Equal(result.Summary, published), "returned and published summary differ")
		if first == nil {
			first = bytes.Clone(published)
		} else {
			require(t, bytes.Equal(first, published), "independent replays changed summary bytes")
		}
	}

	// Match entire numeric values (quoted or bare), never substrings of
	// the tape digest. Check the small ETH dust value before any conversion.
	exponent := regexp.MustCompile(`[:,\[]\s*"?-?[0-9]+(\.[0-9]+)?[eE][+-]?[0-9]+"?\s*[,}\]]`)
	require(t, !exponent.Match(first), "scientific notation in summary")
	var view summaryView
	check(t, json.Unmarshal(first, &view))
	require(t, len(view.Books) == 2, view.Books)
	require(t, view.Books[0].Ledger.Position == "0.958655287000000000" &&
		view.Books[1].Dust == "0.000000007752000000" &&
		view.Books[1].Net == "-29.985007504000000000", view.Books)
}

func TestFlatTapeNoFills(t *testing.T) {
	bars := fiveDays(t)
	for i := range bars {
		p := bars[i%2].O
		bars[i].O, bars[i].H, bars[i].L, bars[i].C = p, p, p, p
	}
	o := replayInput(t, tapeBytes(t, bars))
	result, err := wiring.Replay(t.Context(), o)
	check(t, err)
	var view summaryView
	check(t, json.Unmarshal(result.Summary, &view))
	require(t, len(result.States) == 2 && len(view.Books) == 2 && view.Plan.Equity == "20000.000000000000000000", "unexpected flat equity")
	const zero = "0.000000000000000000"
	for i, s := range result.States {
		require(t, s.Bars == 5 && s.Equity.Cmp(big.NewRat(10000, 1)) == 0 && s.Equity.Cmp(s.Initial) == 0, s)
		b := view.Books[i]
		require(t, b.ID == s.ID && b.Net == zero && b.Dust == zero && b.Ledger.Position == zero && b.Ledger.Fees == zero && len(b.Ledger.Matches) == 0, b)
	}
	// Hypothetical drift purchases are not fills. Inspect the actual journal.
	db, err := store.OpenFleetStore(filepath.Join(o.Dir, "spine", "fleet.db"))
	check(t, err)
	defer func() { check(t, db.Close()) }()
	var rows bytes.Buffer
	check(t, db.ExportJSONL(t.Context(), &rows))
	points := 0
	for line := range bytes.Lines(rows.Bytes()) {
		var row struct{ Table, Equity, Cash string }
		check(t, json.Unmarshal(line, &row))
		require(t, row.Table != "fills", "phantom fill")
		if row.Table == "equity_points" {
			points++
			require(t, row.Equity == "10000" && row.Cash == "10000", row)
		}
	}
	require(t, points == 10, points)
}

func TestRejectedReplayInputs(t *testing.T) {
	bars := fiveDays(t)
	raw := tapeBytes(t, bars)
	for _, tc := range []struct {
		name string
		data []byte
		gap  bool
	}{
		{"missing paired day", tapeBytes(t, append(bars[:2:2], bars[4:]...)), true},
		{"unpaired final bar", tapeBytes(t, bars[:9]), false},
		{"truncated array", raw[:len(raw)-1], false},
		{"malformed JSON", []byte(`[{"Symbol":}]`), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := replayInput(t, tc.data)
			result, err := wiring.Replay(t.Context(), o)
			require(t, err != nil && result.Summary == nil && result.Console == nil && len(result.States) == 0, "rejected input returned replay data")
			root := filepath.Join(o.Dir, "spine")
			if !tc.gap {
				require(t, strings.Contains(err.Error(), "paired daily JSON bars"), err)
				_, statErr := os.Stat(root)
				require(t, os.IsNotExist(statErr), "invalid tape created state")
				return
			}
			require(t, strings.Contains(err.Error(), "feed gap"), err)
			audit, err := os.ReadFile(filepath.Join(o.Dir, "spine", "alerts.jsonl"))
			check(t, err)
			var alert notify.Event
			check(t, json.Unmarshal(audit, &alert))
			require(t, alert.Type == notify.FeedGap, alert)
			for _, name := range []string{"reports", "fleet.db"} {
				_, err := os.Stat(filepath.Join(root, name))
				require(t, os.IsNotExist(err), "gap published", name)
			}
		})
	}
}
