//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
	"gelt/pkg/server"
)

func TestForwardDrawdownEpisodesCLI(t *testing.T) {
	tape, frames, now := historyInputs736(t)
	etf := historyETF736(t, tape, 34, 125)
	// The rising crypto sleeve recovers its entry cost, then falls on
	// the July 3 open. July 4 has a crypto mark but no ETF session.
	for i, p := range map[int]string{90: "170", 91: "180"} {
		b := &frames[i].Bars[0]
		b.O, b.H, b.L, b.C = p, p, p, p
	}
	for _, name := range []string{fixedForwardName, inverseForwardName} {
		t.Run(name, func(t *testing.T) {
			input, out := collectorScratch(t), collectorScratch(t)
			ep := digestFixture(t, input, "macro.json", etf)
			inverse := name == inverseForwardName
			path := filepath.Join(out, name)
			run := func(n int) ([]byte, []forwardEpisode) {
				t.Helper()
				crypto := forwardJSON(t, frames[:n])
				cp := digestFixture(t, input, "daily.json", crypto)
				args := []string{"-op", "simulate-barbell-forward", "-etf-tape", ep, "-crypto-tape", cp, "-out", out, "-json"}
				if inverse {
					args = append(args, "-invvol")
				}
				stdout := runOperatorCLI(t, 0, args...)
				raw, err := os.ReadFile(filepath.Clean(path))
				if err != nil || !bytes.Equal(stdout, append(bytes.Clone(raw), '\n')) {
					t.Fatal("CLI and file disagree", err)
				}
				var r struct {
					Episodes []forwardEpisode `json:"drawdown_episodes"`
					Locked   bool             `json:"tier3_locked"`
					Route    string           `json:"route"`
					Status   string           `json:"status"`
					MaxDD    string           `json:"max_dd_pct"`
					Equity   string           `json:"equity"`
					AsOf     time.Time        `json:"as_of"`
				}
				if err := json.Unmarshal(raw, &r); err != nil || r.Episodes == nil || !r.Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
					r.Status != "NOT_QUALIFIED" || r.AsOf != frames[n-1].At {
					t.Fatal(string(raw), err)
				}
				// Independently verify episode endpoints against canonical prefix replays.
				c, err := barbellCrypto(crypto, now)
				if err != nil {
					t.Fatal(err)
				}
				e, err := barbellETF(etf)
				if err != nil {
					t.Fatal(err)
				}
				macro, err := forwardMacro(e, r.AsOf)
				if err != nil {
					t.Fatal(err)
				}
				f, err := barbell500.SimulateForward(macro, c, inverse)
				if err != nil || r.MaxDD != f.MaxDDPct.Fixed(6) || r.Equity != f.Equity.Fixed(2) {
					t.Fatal("summary changed", r, f, err)
				}
				for _, episode := range r.Episodes {
					at := func(date string) money.Decimal {
						t.Helper()
						stamp, err := time.Parse(time.DateOnly, date)
						if err != nil {
							t.Fatal(err)
						}
						i := slices.Index(c.Sessions, stamp.Unix()) + 1
						prefix := c
						prefix.Sessions = c.Sessions[:i]
						prefix.Bars = make(map[string][][]string)
						for symbol, rows := range c.Bars {
							prefix.Bars[symbol] = rows[:i]
						}
						mark, err := barbell500.SimulateForward(macro, prefix, inverse)
						if err != nil {
							t.Fatal(i, err)
						}
						return mark.Equity
					}
					high, low := at(episode.PeakDate), at(episode.TroughDate)
					if high != episode.PeakEquity.Decimal() || low != episode.TroughEquity.Decimal() ||
						high.Sub(low).Quo(high) != episode.DrawdownPct.Decimal() ||
						episode.Recovered && at(episode.RecoveryDate).Cmp(high) < 0 {
						t.Fatal("episode disagrees with canonical marks", episode)
					}
				}
				return raw, r.Episodes
			}
			_, first := run(91)
			if len(first) < 2 || !first[0].Recovered || first[len(first)-1].Recovered ||
				first[len(first)-1].TroughDate != "2025-07-03" {
				t.Fatal(first)
			}
			raw, extended := run(92)
			last := extended[len(extended)-1]
			if !slices.Equal(first[:len(first)-1], extended[:len(extended)-1]) || last.Recovered || last.RecoveryDate != "" ||
				last.TroughDate != "2025-07-03" || last.DurationSessions != 2 || last.PeakToTroughSessions != 1 {
				t.Fatal(first, extended)
			}
			// A shortened history cannot replace the later receipt.
			cp := digestFixture(t, input, "daily.json", forwardJSON(t, frames[:91]))
			args := []string{"-op", barbellForwardOp, "-etf-tape", ep, "-crypto-tape", cp, "-out", out, "-json"}
			if inverse {
				args = append(args, "-invvol")
			}
			var dst bytes.Buffer
			if err := simulateBarbellForward(args, &dst, now); err == nil || dst.Len() != 0 {
				t.Fatal("accepted rollback")
			}
			if saved, err := os.ReadFile(filepath.Clean(path)); err != nil || !bytes.Equal(raw, saved) {
				t.Fatal("prior changed", err)
			}
		})
	}
}

func TestForwardEpisodeHistory(t *testing.T) {
	tape, frames, now := historyInputs736(t)
	etf := historyETF736(t, tape, 34, 125)
	record := func(n int) barbellReceipt {
		t.Helper()
		r, err := barbellRecord(etf, forwardJSON(t, frames[:n]), false, now)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	warm := record(2)
	if !bytes.Contains(forwardJSON(t, warm), []byte(`"drawdown_episodes":[]`)) {
		t.Fatal(warm)
	}
	dir := collectorScratch(t)
	root, err := etfPrivateRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	old, next := record(91), record(92)
	raw := forwardJSON(t, old)
	rows, err := old.episodes()
	if err != nil || len(rows) == 0 || !rows[0].Recovered {
		t.Fatal(rows, err)
	}
	// Preserve a canonical old v1 receipt on disk until a safe update.
	legacy := old
	legacy.DrawdownEpisodes = ""
	path := digestFixture(t, dir, fixedForwardName, forwardJSON(t, legacy))
	if err := publishBarbellForward(dir, fixedForwardName, old, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := priorBarbell(root, fixedForwardName, next); err != nil {
		t.Fatal(err)
	}

	// A revised tape that changes a recovered episode would otherwise
	// pass the original start, end and count checks.
	b := &frames[57].Bars[0]
	b.O, b.H, b.L, b.C = "156", "157", "156", "157"
	revised := record(92)
	if _, err := revised.episodes(); err != nil {
		t.Fatal("bad control", err)
	}
	if revised.DrawdownEpisodes == next.DrawdownEpisodes || publishBarbellForward(dir, fixedForwardName, revised, forwardJSON(t, revised)) == nil {
		t.Fatal("rewrote a recovered episode")
	}
	if after, err := os.ReadFile(filepath.Clean(path)); err != nil || !bytes.Equal(after, raw) {
		t.Fatal("modified history", err)
	}
	for _, change := range [][2]string{
		{string(old.DrawdownEpisodes), "null"},
		{string(old.DrawdownEpisodes), "[]"},
		{`"peak_date":`, `"extra":0,"peak_date":`},
		{`"recovered":true`, `"recovered":false`},
		{`"peak_to_trough_sessions":1`, `"peak_to_trough_sessions":0`},
		{rows[0].TroughDate, "2025-02-30"},
		{string(forwardJSON(t, rows[0].DrawdownPct)), `"0.9"`},
	} {
		bad := bytes.Replace(raw, []byte(change[0]), []byte(change[1]), 1)
		digestFixture(t, dir, fixedForwardName, bad)
		if _, _, err := readBarbellForward(root, fixedForwardName); err == nil || bytes.Equal(bad, raw) {
			t.Fatal(change)
		}
	}
}

func TestForwardEpisodeLegacyReaders(t *testing.T) {
	tape, frames, now := historyInputs736(t)
	etf := historyETF736(t, tape, 34, 125)
	dir := collectorScratch(t)
	t.Setenv("GELT_COBALT_BARBELL_FORWARD", filepath.Join(dir, fixedForwardName))
	t.Setenv("GELT_COBALT_BARBELL_INVVOL", filepath.Join(dir, inverseForwardName))
	for _, key := range []string{"GELT_COBALT_BENCH_SUMMARY", "GELT_COBALT_ETF_FORWARD", "GELT_COBALT_ETF_LOWVOL", "GELT_COBALT_OPTIONS_DIR"} {
		t.Setenv(key, "")
	}
	console := server.NewCobaltConsole(server.CobaltFiles{})
	read := func() []byte {
		t.Helper()
		d, err := readDigest(dir, "", now)
		if err != nil || len(d.Barbell) != 2 || d.Barbell[0].Mode != "fixed" || d.Barbell[1].Mode != "invvol" {
			t.Fatal("missing digest book", d.Barbell, err)
		}
		w := httptest.NewRecorder()
		console.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/state", nil))
		var state struct {
			Forward json.RawMessage `json:"barbell_forward"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &state) != nil ||
			bytes.Contains(state.Forward, []byte("drawdown_episodes")) || bytes.Count(state.Forward, []byte(`"status":"NOT_QUALIFIED"`)) != 2 {
			t.Fatal("unexpected Cobalt projection", string(state.Forward))
		}
		return state.Forward
	}
	names := []string{fixedForwardName, inverseForwardName}
	var updated []barbellReceipt
	for _, name := range names {
		r, err := barbellRecord(etf, forwardJSON(t, frames), name == inverseForwardName, now)
		if err != nil || r.DrawdownEpisodes == "" || r.DrawdownEpisodes == "[]" {
			t.Fatal(r, err)
		}
		updated = append(updated, r)
		// Recreate the pre-enrichment wire bytes from the same tape pins.
		legacy, _, ok := bytes.Cut(forwardJSON(t, r), []byte(`,"drawdown_episodes":`))
		if !ok {
			t.Fatal("missing episodes")
		}
		digestFixture(t, dir, name, append(bytes.Clone(legacy), '}'))
	}
	before := read()
	for i, r := range updated {
		if err := publishBarbellForward(dir, names[i], r, forwardJSON(t, r)); err != nil {
			t.Fatal(err)
		}
		if got := read(); !bytes.Equal(before, got) {
			t.Fatal("changed projection", string(got))
		}
	}
}

func TestForwardEpisodeSubcentLoss(t *testing.T) {
	start := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	episodes, err := barbell500.ComputeDrawdownEpisodes([]int64{start.Unix(), start.AddDate(0, 0, 1).Unix()},
		[]money.Decimal{money.Int(500), money.MustParse("499.999999999")})
	if err != nil || len(episodes) != 1 || episodes[0].DrawdownPct != money.MustParse("0.000000000002") {
		t.Fatal(episodes, err)
	}
	wire, err := episodeWire(episodes)
	if err != nil {
		t.Fatal(err)
	}
	maxDD, err := money.ParseWireDecimal("0.000000")
	if err != nil {
		t.Fatal(err)
	}
	r := barbellReceipt{CryptoFirstDate: start, AsOf: start.AddDate(0, 0, 2), BarsProcessed: 2, MaxDDPct: maxDD, DrawdownEpisodes: wire}
	if _, err := r.episodes(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains([]byte(wire), []byte(`"trough_equity":"499.999999999"`)) ||
		!bytes.Contains([]byte(wire), []byte(`"drawdown_pct":"0.000000000002"`)) {
		t.Fatal("published receipt lost a positive drawdown", wire)
	}
}
