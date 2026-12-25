//go:build legacy_parked

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

const cryptoBase = "https://paper-api.alpaca.markets"

type fakeCrypto struct {
	account  broker.PaperAccountSnapshot
	btc, eth broker.CryptoWindow
	fail     string
	reads    []string
	afterBTC func()
}

func (f *fakeCrypto) mockCryptoReady() bool { return f != nil }

func (f *fakeCrypto) ReadAccount(context.Context) (broker.PaperAccountSnapshot, error) {
	f.reads = append(f.reads, "account")
	if f.fail == "account" {
		return f.account, errors.New("private fixture detail")
	}
	return f.account, nil
}

func (f *fakeCrypto) ReadCryptoBars(_ context.Context, pair string, n int) (broker.CryptoWindow, error) {
	f.reads = append(f.reads, pair)
	if n != 1 || (pair != "BTC/USD" && pair != "ETH/USD") || f.fail == pair {
		return broker.CryptoWindow{}, errors.New("private fixture detail")
	}
	if pair == "BTC/USD" {
		if f.afterBTC != nil {
			f.afterBTC()
		}
		return f.btc, nil
	}
	return f.eth, nil
}

func cryptoBarAt(pair string, end time.Time, price json.Number) broker.CryptoWindow {
	return broker.CryptoWindow{
		Pair:       pair,
		MarketRead: broker.MarketRead{Started: end, Receipts: []time.Time{end.Add(time.Second)}, AsOf: end.Add(time.Second)},
		Bars:       []broker.CryptoBar{{Start: end.Add(-cryptoStep), Page: 1, Open: price, Close: price, Low: price, High: price, Volume: "0"}},
	}
}

type cryptoFixture struct {
	restartFixture
	runner cryptoRunner
	in     cryptoCycle
	feed   *fakeCrypto
	at     time.Time
}

// Derive a different synthetic paper identity per disposable database.
func cryptoFixtureFor(f restartFixture) cryptoFixture {
	at := restartAt.Add(10 * time.Second)
	id := f.identity
	account := fmt.Sprintf("%s-%s-%s-%s-%s", id[:8], id[8:12], id[12:16], id[16:20], id[20:32])
	feed := &fakeCrypto{
		account: broker.PaperAccountSnapshot{ID: account, Status: "ACTIVE", Currency: "USD", Equity: "50000"},
		btc:     cryptoBarAt("BTC/USD", restartAt, "60001.03"), eth: cryptoBarAt("ETH/USD", restartAt, "2400.017"),
	}
	return cryptoFixture{
		restartFixture: f, feed: feed, at: at,
		runner: cryptoRunner{paper: shadow.NewStore(filepath.Join(f.dir, "synthetic.json"), ""), budget: f.store,
			now: func() time.Time { return at }},
		in: cryptoCycle{mode: "paper", base: cryptoBase, replay: feed, maxAge: time.Minute,
			flat: true, reconciled: true, accountAt: at,
			coverage: cryptoCoverage{asOf: at, scope: account, month: "2026-12", complete: true, lagCovered: true,
				limit: 100_000_000, other: 10_000_000, next: 1_000_000}},
	}
}

func newCryptoFixture(t *testing.T) cryptoFixture {
	t.Helper()
	f := cryptoFixtureFor(newRestartFixture(t))
	clear := false
	state := shadow.PaperRunnerControlState{
		SchemaVersion: shadow.PaperRunnerControlSchemaVersion, Initialized: true,
		AccountID: f.feed.account.ID, UpdatedAt: f.at, SessionDate: "2026-12-14",
		DayStartEquityUSD: 50000, HighWaterEquityUSD: 50000, OperatorKillSwitchLatched: &clear,
	}
	if err := f.runner.paper.SavePaperRunnerControl(state); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.Exec(cryptoCheckpointSchema, state.AccountID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.Exec("INSERT INTO ai_monthly_budget VALUES (?, 0, 0)", f.in.coverage.month); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f cryptoFixture) checkSlot(t *testing.T, slot int64, btc, eth string) {
	t.Helper()
	var got int64
	var b, e string
	err := f.store.db.QueryRow("SELECT slot_end,btc_close,eth_close FROM offline_crypto_checkpoint WHERE singleton=1").Scan(&got, &b, &e)
	if err != nil || got != slot || b != btc || e != eth {
		t.Fatalf("checkpoint (%d, %q, %q) %v, want (%d, %q, %q)", got, b, e, err, slot, btc, eth)
	}
}

func (f cryptoFixture) run(t *testing.T, want error) {
	t.Helper()
	got, err := f.runner.run(t.Context(), f.in)
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
	if want != nil {
		if got != (cryptoDecision{}) {
			t.Fatalf("decision leaked on rejection: %+v", got)
		}
		return
	}
	expected := cryptoDecision{Basis: "synthetic_observation", SlotEnd: f.at.UTC().Truncate(cryptoStep),
		BTC: f.feed.btc.Bars[0].Close, ETH: f.feed.eth.Bars[0].Close}
	if got != expected {
		t.Fatalf("decision %+v, want %+v", got, expected)
	}
	f.checkSlot(t, expected.SlotEnd.Unix(), expected.BTC.String(), expected.ETH.String())
}

func TestCryptoRunnerPairedSlot(t *testing.T) {
	f := newCryptoFixture(t)
	f.in.base += "/v2/"
	f.in.maxAge = 10 * time.Second
	f.runner.now = func() time.Time { return f.at.In(time.FixedZone("west", -8*3600)) }
	f.run(t, nil)
	if got := fmt.Sprint(f.feed.reads); got != "[account BTC/USD ETH/USD]" {
		t.Fatalf("unexpected transport calls %s", got)
	}
	// A correction, a new read time and a new handle cannot create a new decision.
	f.feed.btc = cryptoBarAt("BTC/USD", restartAt, "59800")
	f.at = f.at.Add(time.Second)
	f.in.maxAge = time.Minute
	f.runner.budget = openAIBudgetStoreWithSafeURI(t, filepath.Join(f.dir, knownOverrunChildDatabase), "rw")
	f.run(t, errCryptoRepeat)
	f.checkSlot(t, restartAt.Unix(), "60001.03", "2400.017")
	f.totals(t, 0, 0, 0, 0)
	// Both inputs and the durable control must be fresh at the next step.
	f.at = f.at.Add(cryptoStep)
	end := restartAt.Add(cryptoStep)
	f.in.accountAt, f.in.coverage.asOf = f.at, f.at
	f.feed.btc, f.feed.eth = cryptoBarAt("BTC/USD", end, "60200"), cryptoBarAt("ETH/USD", end, "2500")
	f.run(t, errCryptoInput)
	state, err := f.runner.paper.LoadPaperRunnerControl()
	if err != nil {
		t.Fatal(err)
	}
	state.UpdatedAt = f.at
	if err := f.runner.paper.SavePaperRunnerControl(state); err != nil {
		t.Fatal(err)
	}
	f.run(t, nil)
}

func TestCryptoRunnerDenials(t *testing.T) {
	for _, tc := range []struct {
		name   string
		want   error
		change func(*cryptoFixture)
	}{
		{"live mode", errCryptoMode, func(f *cryptoFixture) { f.in.mode = "live" }},
		{"unset mode", errCryptoMode, func(f *cryptoFixture) { f.in.mode = "" }},
		{"wrong origin", errCryptoMode, func(f *cryptoFixture) { f.in.base = "https://api.alpaca.markets" }},
		{"ambiguous", errCryptoMode, func(f *cryptoFixture) { f.in.base = cryptoBase + "/v2?paper=1" }},
		{"no feed", errCryptoInput, func(f *cryptoFixture) { f.in.replay = nil }},
		{"typed nil", errCryptoInput, func(f *cryptoFixture) { f.in.replay = (*fakeCrypto)(nil) }},
		{"unknown positions", errCryptoInput, func(f *cryptoFixture) { f.in.flat = false }},
		{"unreconciled", errCryptoInput, func(f *cryptoFixture) { f.in.reconciled = false }},
		{"account read", errCryptoInput, func(f *cryptoFixture) { f.feed.fail = "account" }},
		{"account identity", errCryptoControl, func(f *cryptoFixture) { f.feed.account.ID = "other" }},
		{"inactive", errCryptoInput, func(f *cryptoFixture) { f.feed.account.Status = "INACTIVE" }},
		{"no equity", errCryptoInput, func(f *cryptoFixture) { f.feed.account.Equity = "" }},
		{"malformed equity", errCryptoInput, func(f *cryptoFixture) { f.feed.account.Equity = "Inf" }},
		{"negative equity", errCryptoInput, func(f *cryptoFixture) { f.feed.account.Equity = "-1" }},
		{"blocked account", errCryptoInput, func(f *cryptoFixture) { f.feed.account.AccountBlocked = true }},
		{"blocked", errCryptoInput, func(f *cryptoFixture) { f.feed.account.TradingBlocked = true }},
		{"nonUSD", errCryptoInput, func(f *cryptoFixture) { f.feed.account.Currency = "EUR" }},
		{"stale account", errCryptoInput, func(f *cryptoFixture) { f.in.accountAt = f.at.Add(-f.in.maxAge - time.Nanosecond) }},
		{"future account", errCryptoInput, func(f *cryptoFixture) { f.in.accountAt = f.at.Add(time.Nanosecond) }},
		{"BTC missing", errCryptoInput, func(f *cryptoFixture) { f.feed.btc.Bars = nil }},
		{"ETH unavailable", errCryptoInput, func(f *cryptoFixture) { f.feed.fail = "ETH/USD" }},
		{"pair swap", errCryptoInput, func(f *cryptoFixture) { f.feed.btc, f.feed.eth = f.feed.eth, f.feed.btc }},
		{"invalid volume", errCryptoInput, func(f *cryptoFixture) { f.feed.eth.Bars[0].Volume = "-0.001" }},
		{"bad price", errCryptoInput, func(f *cryptoFixture) { f.feed.btc.Bars[0].Close = "0" }},
		{"missing receipt", errCryptoInput, func(f *cryptoFixture) { f.feed.eth.Receipts = nil }},
		{"future receipt", errCryptoInput, func(f *cryptoFixture) { f.feed.eth.AsOf = f.at.Add(time.Nanosecond) }},
		{"different completed slots", errCryptoInput, func(f *cryptoFixture) { f.feed.eth = cryptoBarAt("ETH/USD", restartAt.Add(-cryptoStep), "2000") }},
		{"both old", errCryptoInput, func(f *cryptoFixture) {
			f.feed.eth = cryptoBarAt("ETH/USD", restartAt.Add(-cryptoStep), "2000")
			f.feed.btc = cryptoBarAt("BTC/USD", restartAt.Add(-cryptoStep), "59000")
		}},
		{"boundary during read", errCryptoInput, func(f *cryptoFixture) { f.feed.eth.AsOf = restartAt.Add(cryptoStep) }},
		{"stale at decision", errCryptoInput, func(f *cryptoFixture) { f.in.maxAge = 10*time.Second - time.Nanosecond }},
		{"clock rollback", errCryptoInput, func(f *cryptoFixture) {
			f.feed.afterBTC = func() { f.at = f.at.Add(-time.Second) }
			f.runner.now = func() time.Time { return f.at }
		}},
		{"slot changed under lock", errCryptoInput, func(f *cryptoFixture) {
			reads := 0
			f.runner.now = func() time.Time {
				reads++
				if reads > 2 {
					return restartAt.Add(cryptoStep)
				}
				return f.at
			}
		}},
		{"missing budget", errCryptoBudget, func(f *cryptoFixture) { f.runner.budget = nil }},
		{"unknown cap", errCryptoBudget, func(f *cryptoFixture) { f.in.coverage.complete = false }},
		{"no lag coverage", errCryptoBudget, func(f *cryptoFixture) { f.in.coverage.lagCovered = false }},
		{"wrong month", errCryptoBudget, func(f *cryptoFixture) { f.in.coverage.month = "2026-11" }},
		{"stale cap", errCryptoBudget, func(f *cryptoFixture) { f.in.coverage.asOf = f.at.Add(-f.in.maxAge - time.Nanosecond) }},
		{"future cap", errCryptoBudget, func(f *cryptoFixture) { f.in.coverage.asOf = f.at.Add(time.Nanosecond) }},
		{"limit above cap", errCryptoBudget, func(f *cryptoFixture) { f.in.coverage.limit++ }},
		{"negative outside", errCryptoBudget, func(f *cryptoFixture) { f.in.coverage.other = -1 }},
		{"no maximum", errCryptoBudget, func(f *cryptoFixture) { f.in.coverage.next = 0 }},
		{"overflow", errCryptoBudget, func(f *cryptoFixture) { f.in.coverage.next = math.MaxInt64 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCryptoFixture(t)
			tc.change(&f)
			f.run(t, tc.want)
			if tc.want == errCryptoMode && len(f.feed.reads) > 0 {
				t.Fatal("read before mode check")
			}
			f.checkSlot(t, 0, "", "")
			f.totals(t, 0, 0, 0, 0)
		})
	}
}

func TestCryptoRunnerIsolation(t *testing.T) {
	f, other := newCryptoFixture(t), newCryptoFixture(t)
	f.in.coverage = other.in.coverage
	f.run(t, errCryptoBudget)
	f.checkSlot(t, 0, "", "")
}

func TestCryptoRunnerZeroAccount(t *testing.T) {
	f := newCryptoFixture(t)
	const empty = "00000000-0000-0000-0000-000000000000"
	f.feed.account.ID, f.in.coverage.scope = empty, empty
	state, err := f.runner.paper.LoadPaperRunnerControl()
	if err != nil {
		t.Fatal(err)
	}
	state.AccountID = empty
	if err := f.runner.paper.SavePaperRunnerControl(state); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.Exec("UPDATE offline_crypto_checkpoint SET account=?", empty); err != nil {
		t.Fatal(err)
	}
	f.run(t, errCryptoInput)
	f.checkSlot(t, 0, "", "")
}

func TestCryptoRunnerPreexistingHalt(t *testing.T) {
	f := newCryptoFixture(t)
	if err := f.runner.stop(); err != nil {
		t.Fatal(err)
	}
	f.run(t, errCryptoControl)
	if len(f.feed.reads) != 0 {
		t.Fatal("started collecting new inputs while halted")
	}
}
