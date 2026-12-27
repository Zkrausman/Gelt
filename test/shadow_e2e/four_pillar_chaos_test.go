//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
)

const badTape781 = "unsafe or invalid collector tape"

func TestFourPillarChaos(t *testing.T) {
	scratch := matrixDir(t)
	bin, driver := benchBinary704(t), optionsDriver(t, scratch)
	budget := 5 * time.Second
	if info, ok := debug.ReadBuildInfo(); ok && slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"}) {
		budget = 15 * time.Second
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	defer cancel()
	cli := chaosCLI{ctx: ctx, bin: bin, driver: driver, scratch: scratch}
	t.Run("feed", cli.feed)
	t.Run("recovery", cli.recovery)
	t.Run("clock", cli.clock)
	// The full-history floor audit and the four forward books use
	// disjoint directories. Join all before checking the shared deadline.
	t.Run("capital", func(t *testing.T) {
		t.Run("independent-floor", func(t *testing.T) { t.Parallel(); cli.floor(t) })
		for _, book := range chaosBooks {
			t.Run(book.selector, func(t *testing.T) {
				t.Parallel()
				cli.boundaries(t, book)
				cli.freeze(t, book)
				cli.latch(t, book)
			})
		}
	})
	elapsed := time.Since(start)
	t.Logf("four pillars excluding offline builds: %s", elapsed)
	require(t, elapsed < budget && ctx.Err() == nil, "budget exceeded", elapsed)
}

var chaosCutoff = time.Date(2025, 7, 5, 0, 0, 0, 0, time.UTC)

func (c chaosCLI) feed(t *testing.T) {
	etf, frames := chaosTapes(t, chaosCutoff, 6)
	stale, _ := chaosTapes(t, chaosCutoff.AddDate(0, 0, -2), 6)
	p := c.pair(t, chaosBooks[0], stale, frames[:4])
	_, before := p.publish(t, false)
	reject := func() {
		t.Helper()
		p.run(t, badTape781, p.forward(false)...)
		chaosFile(t, p.path(false), before)
	}
	rewrite := func(path string, raw []byte) { t.Helper(); check(t, os.WriteFile(path, raw, 0600)) }
	rewrite(p.etf, matrixJSON(t, etf))
	partial := slices.Clone(frames)
	partial[3].Bars = partial[3].Bars[1:]
	rewrite(p.crypto, matrixJSON(t, partial))
	reject()
	rewrite(p.crypto, matrixJSON(t, slices.Delete(slices.Clone(frames), 3, 4)))
	reject()
	swapped := slices.Clone(frames)
	swapped[2], swapped[3] = swapped[3], swapped[2]
	rewrite(p.crypto, matrixJSON(t, swapped))
	reject()
	rewrite(p.crypto, matrixJSON(t, frames))
	good := matrixJSON(t, etf)
	rewrite(p.etf, good[:len(good)-1])
	reject()
	rewrite(p.etf, matrixJSON(t, stale))
	reject()
	rewrite(p.etf, good)
	check(t, os.Chmod(p.etf, 0644)) // #nosec G302 -- deliberate unsafe synthetic input
	reject()
	check(t, os.Chmod(p.etf, 0600))
	check(t, os.Rename(p.crypto, p.crypto+".saved"))
	check(t, os.Symlink(p.crypto+".saved", p.crypto))
	reject()
	check(t, os.Rename(p.crypto+".saved", p.crypto))
	// A reader opened before replacement must still see the entire old receipt.
	old, err := os.Open(filepath.Clean(p.path(false)))
	check(t, err)
	_, after := p.publish(t, false)
	snapshot, err := io.ReadAll(old)
	check(t, old.Close())
	check(t, err)
	require(t, bytes.Equal(snapshot, before), "prior receipt mutated in place")
	require(t, !bytes.Equal(before, after), "valid extension must advance")
}

func (c chaosCLI) recovery(t *testing.T) {
	etf, frames := chaosTapes(t, chaosCutoff, 6)
	p := c.pair(t, chaosBooks[0], etf, frames)
	_, before := p.publish(t, false)
	// Keep the real publication intact. Inject each damaged prior into
	// a separate restart directory alongside a known-good companion.
	stale := matrixWrite(t, p.out, "barbell.forward.json.tmp", before[:25])
	stage := matrixWrite(t, p.out, ".etf-orphan", before[:20])
	orphan := p
	orphan.etf = stale
	orphan.run(t, badTape781, orphan.forward(false)...)
	chaosFile(t, p.path(false), before)
	_, again := p.publish(t, false)
	require(t, bytes.Equal(before, again), "stale files changed replay")
	chaosFile(t, stale, before[:25])
	chaosFile(t, stage, before[:20])
	digest := chaosSHA(matrixJSON(t, frames))
	forged := bytes.Replace(before, []byte(digest), []byte(strings.Repeat("a", 64)), 1)
	require(t, json.Valid(forged) && !bytes.Equal(before, forged), "missing crypto digest")
	for _, bad := range [][]byte{before[:25], before[:len(before)-1], forged} {
		restart := p
		restart.out = matrixDir(t)
		_, sibling := restart.publish(t, true)
		matrixWrite(t, restart.out, filepath.Base(p.path(false)), bad)
		restart.run(t, badTape781, restart.forward(false)...)
		chaosFile(t, restart.path(false), bad)
		chaosFile(t, restart.path(true), sibling)
		chaosFile(t, p.path(false), before)
		files, err := os.ReadDir(restart.out)
		check(t, err)
		require(t, len(files) == 2, "unexpected staging residue", files)
	}
}

func (c chaosCLI) clock(t *testing.T) {
	etf, frames := chaosTapes(t, chaosCutoff, 6)
	p := c.pair(t, chaosBooks[0], etf, frames[:5])
	p.fixedClock = true
	_, prior := p.publish(t, false)
	check(t, os.WriteFile(p.crypto, matrixJSON(t, frames), 0600))
	etf.AsOf = chaosCutoff.Add(2 * time.Hour)
	check(t, os.WriteFile(p.etf, matrixJSON(t, etf), 0600))
	// Same exchange sessions and crypto buckets. Only the snapshot clock
	// is beyond the driver's 01:00 UTC cutoff.
	p.run(t, badTape781, p.forward(false)...)
	chaosFile(t, p.path(false), prior)
	etf.AsOf = chaosCutoff.Add(time.Hour)
	check(t, os.WriteFile(p.etf, matrixJSON(t, etf), 0600))
	_, after := p.publish(t, false)
	require(t, !bytes.Equal(prior, after), "on-time snapshot rejected")

	dir := matrixDir(t)
	capture := func(date, clock string) string {
		t.Helper()
		raw := fmt.Appendf(nil, `{"utc_date":"%[1]s","feed":"indicative","quotes":[{"symbol":"SPY250221C00100000","bid":"3","ask":"3.1","timestamp":"%[1]sT%[2]sZ"},{"symbol":"SPY250221C00105000","bid":"1","ask":"1.1","timestamp":"%[1]sT%[2]sZ"}]}`, date, clock)
		name := chaosSHA(raw) + ".json"
		matrixWrite(t, dir, name, raw)
		return name + "=" + date + "T" + clock + "Z\n"
	}
	a := capture("2025-02-06", "15:00:00")
	b := capture("2025-02-07", "19:45:00")
	sidecar := matrixWrite(t, matrixDir(t), "observed", []byte(a+b))
	replay := func(dte, want string) []byte {
		t.Helper()
		return c.run(t, want, "-op", "replay-options-snapshots", "-dir", dir, "-root", "SPY", "-spot", "101", "-cash", "250", "-fee", "0.65", "-close-dte", dte, "-observed-at-file", sidecar)
	}
	good := replay("2", "")
	require(t, bytes.Contains(good, []byte(a[:64])) && bytes.Contains(good, []byte(b[:64])), "missing observations", string(good))
	for _, dte := range []string{"0", "1"} {
		replay(dte, "invalid offline operator arguments")
	}
	const refused = "options snapshot refused or unavailable"
	set := func(mapping string) {
		t.Helper()
		check(t, os.WriteFile(sidecar, []byte(mapping), 0600))
		replay("2", refused)
	}
	extra := strings.Repeat("b", 64) + ".json=2025-02-06T16:00:00Z\n"
	set(a)
	set(a + b + extra)
	set(a + extra)
	same := capture("2025-02-06", "16:15:00")
	set(a + b)
	set(a + b + same)
	set(a + b + same + extra)
}

// With a flat ETF sleeve and a $225 BTC entry, the exact mark is
// 275 + open/(1+entry fee). The near misses round to identical displays.
func (c chaosCLI) boundaries(t *testing.T, b chaosBook) {
	t.Helper()
	rate := money.MustParse("1.0015")
	if b.selector == "120d-signedvar" || b.selector == "120d-conjunction" {
		rate = money.MustParse("1.0025")
	}
	for _, tc := range []struct{ peak, trough int64 }{{500, 425}, {600, 510}} {
		etf, frames := chaosTapes(t, chaosCutoff, 60)
		price := func(mark money.Decimal) string { return mark.Sub(money.Int(275)).Mul(rate).String() }
		frames[58].Bars[0].O = price(money.Int(tc.peak))
		for _, trip := range []bool{false, true} {
			mark := money.Int(tc.trough)
			if !trip {
				mark = mark.Add(money.MustParse("0.000001"))
			}
			frames[59].Bars[0].O = price(mark)
			r, raw := c.pair(t, b, etf, frames).publish(t, false)
			require(t, r.Equity == mark.Fixed(2) && r.Held == "BTC/USD" && r.Fund == "" && len(r.Episodes) > 0, string(raw))
			e := r.Episodes[len(r.Episodes)-1]
			require(t, string(e.Peak) == fmt.Sprintf(`"%d"`, tc.peak) && string(e.Trough) == `"`+mark.String()+`"`, string(raw))
			if trip {
				require(t, r.State == "breaker_halted" && r.Trips == 1 && r.DD == "15.000000" && string(e.Depth) == `"0.15"`, string(raw))
			} else {
				require(t, r.State == "active" && r.Trips == 0, string(raw))
			}
		}
	}
}

func (c chaosCLI) latch(t *testing.T, b chaosBook) {
	etf, frames := chaosTapes(t, chaosCutoff, 60)
	frames[58].Bars[0].O = "10"
	frames[59].Bars[0].O = "400"
	p := c.pair(t, b, etf, frames)
	var receipts [2][]byte
	for i := range receipts {
		r, raw := p.publish(t, i == 1)
		require(t, r.Trips == 1 && r.State == "breaker_halted" && r.Held == "" && money.MustParse(r.Equity).Cmp(money.Int(500)) > 0, string(raw))
		receipts[i] = raw
	}
	p.demotion(t, receipts)
}

func (c chaosCLI) freeze(t *testing.T, b chaosBook) {
	// Monday's GLD gain covers the BTC gap at a new account high. A
	// pending exit below $10 must not resize the retained position.
	etf, frames := chaosTapes(t, time.Date(2025, 7, 15, 0, 0, 0, 0, time.UTC), 93)
	for i := range etf.Bars["GLD"] {
		etf.Bars["GLD"][i].Close = money.Int(int64(100 + i))
	}
	etf.Bars["GLD"][130].Open = money.Int(200)
	for i := 89; i <= 91; i++ {
		frames[i].Bars[0].O = "227.25"
	}
	frames[91].Bars[0].C = "1"
	// A $225 entry at $225 with a 25 bp fee holds 1/1.0025 BTC.
	frames[92].Bars[0].O = "10.024999"
	r, raw := c.pair(t, b, etf, frames).publish(t, true)
	want := money.Int(50).Add(money.Int(450).Quo(money.MustParse("1.0005"))).Add(money.MustParse("10.024999").Quo(money.MustParse("1.0025")))
	require(t, r.State == "active" && r.Trips == 0 && r.Held == "BTC/USD" && r.Fund == "GLD" && r.Equity == want.Fixed(2), string(raw))
	// Legacy lowvol updates the displayed limits at highs even though
	// the blocked sale freezes actual sizing. The 120d books freeze both.
	if b.selector == "lowvol" {
		require(t, r.CryptoCap == "150.00" && r.ETFCap == "300.00", string(raw))
	} else {
		require(t, r.CryptoCap == "225.00" && r.ETFCap == "225.00", string(raw))
	}
	frames[92].Bars[0].O = "10.025"
	r, raw = c.pair(t, b, etf, frames).publish(t, true)
	require(t, r.State == "active" && r.Held == "" && r.Fund == "GLD" && r.CryptoCap == "150.00" && r.ETFCap == "300.00", string(raw))
}

// Forward exposes a combined latch. The audit-mode bench records each
// predicate separately and keeps marking the position after a peak breach.
func (c chaosCLI) floor(t *testing.T) {
	etf, crypto := benchTapes704()
	friday := slices.Index(crypto.Sessions, time.Date(2023, 5, 5, 0, 0, 0, 0, time.UTC).Unix())
	require(t, friday >= 0, "missing Friday session")
	// GLD carries $200 through the weekend. With $50 reserve and 1/1.0015
	// BTC, mark $600 on Friday, $425.000001 Saturday, exactly $425 Sunday.
	btc := crypto.Bars["BTC/USD"]
	btc[friday][0] = "350.525"
	btc[friday+1] = []string{"175.2625010015", "107"}
	btc[friday+2][0] = "175.2625"
	dir := matrixDir(t)
	left := matrixWrite(t, dir, "etf.json", matrixJSON(t, etf))
	right := matrixWrite(t, dir, "crypto.json", matrixJSON(t, crypto))
	path := filepath.Join(dir, "audit.json")
	receipt := c.run(t, "", "-op", "replay-barbell500-bench", "-etf-tape", left, "-crypto-tape", right, "-out", path)
	raw, err := os.ReadFile(filepath.Clean(path))
	check(t, err)
	chaosFile(t, path, raw)
	require(t, string(receipt) == fmt.Sprintf("{\"sha256\":%q}\n", chaosSHA(raw)), "audit digest mismatch")
	checkMatrixLocks(t, raw)
	var audit struct {
		Status string
		Runs   []struct {
			Stress     int
			Hard, Peak []string
			Halted     bool
		}
	}
	check(t, json.Unmarshal(raw, &audit))
	require(t, audit.Status == "NOT_QUALIFIED" && len(audit.Runs) == 3, string(raw))
	base := audit.Runs[0]
	require(t, base.Stress == 1 && !base.Halted && len(base.Peak) > 0 && base.Peak[0] == "2023-05-06" &&
		len(base.Hard) > 0 && base.Hard[0] == "2023-05-07", "independent breaker dates", base)
}
