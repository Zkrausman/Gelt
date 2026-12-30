//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gelt/internal/barbellpaper"
	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

func TestHolidayBoundaryChaos(t *testing.T) {
	start := time.Now()
	ctx, cancel := context.WithDeadline(t.Context(), start.Add(5*time.Second))
	defer cancel()

	// Only the runtime budget uses wall time. All marks and bars are invented.
	closeNY := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
	breach := time.Date(2027, 1, 1, 14, 30, 0, 0, time.UTC)
	openNY := time.Date(2027, 1, 4, 14, 30, 0, 0, time.UTC)
	require(t, openNY.Sub(closeNY) == 89*time.Hour+30*time.Minute && openNY.Sub(breach) == 72*time.Hour,
		"exchange closure and rebound clocks")
	receipts := holidayReceipts(t, closeNY, openNY)
	dir := matrixDir(t)
	path := filepath.Join(dir, rehearsalLatch)
	const trigger = `{"schema":"gelt.barbell.paper.breaker-latch.v1","latched_at_utc":"2027-01-01T14:30:00Z",` +
		`"reason":"account_equity","trigger_equity":"425.00","receipt_bar_utc":"2027-01-01T00:00:00Z","receipt_state":"active"}`
	latch := fmt.Appendf(nil, `{"trigger":%s,"sha256":"%s"}`, trigger, chaosSHA([]byte(trigger)))
	for _, tick := range []struct {
		at     time.Time
		btc    int64
		equity string
	}{
		{closeNY, 80100, "425.01"},
		{breach, 80000, "425.00"},
		{breach.Add(time.Second), 80100, "425.01"},
		{breach.Add(24 * time.Hour), 85000, "425.50"},
		{breach.Add(48 * time.Hour), 90000, "426.00"},
		{openNY.Add(-time.Second), 95000, "426.50"},
		{openNY, 100000, "427.00"},
	} {
		bar := tick.at.Truncate(24 * time.Hour)
		raw := receipts[bar]
		account := holidayAccount(t, tick.at, tick.btc)
		fresh, err := barbellpaper.Reconcile(raw, account)
		check(t, err)
		require(t, fresh.Locked && fresh.Breaker == tick.at.Equal(breach), "unlatched control", tick.at, fresh)
		short := bytes.ReplaceAll(account, []byte(holidayBTC), []byte("0.000307246"))
		_, err = barbellpaper.Reconcile(raw, short)
		require(t, err != nil, "accepted one tick of reserved BTC as strategy inventory", tick.at)

		// Reopen the same journal for every snapshot. Only at the open
		// can GLD exit and the strategy's BTC mark reach the $10 minimum.
		open := tick.at.Equal(openNY)
		btc := expectedExit(t, bar.Format(time.RFC3339), "crypto", "BTC/USD", "gtc", "0.000100000")
		gld := expectedExit(t, bar.Format(time.RFC3339), "etf", "GLD", "day", "1.000000000")
		script := []soakReply{}
		if open {
			script = append(script, soakLookup(btc, 200), soakLookup(gld, 200))
		}
		var out bytes.Buffer
		check(t, barbellpaper.Simulate(ctx, raw, account, matrixJSON(t, script), dir, &out))
		var result struct {
			Plan barbellpaper.Plan
			Mock map[string]string `json:"mock_results"`
		}
		check(t, json.Unmarshal(out.Bytes(), &result))
		p := result.Plan
		require(t, p.At.Equal(tick.at) && p.Bar.Equal(bar) && p.Locked && p.Breaker == !tick.at.Before(breach) &&
			p.Sleeve != nil && p.Sleeve.VirtualEquity == tick.equity && p.Remaining.String() == "50.00" &&
			len(p.Intents) == 2 && len(result.Mock) == len(script), out.String())
		if !p.Breaker {
			_, err := os.Lstat(path)
			require(t, errors.Is(err, os.ErrNotExist) && reflect.DeepEqual(p, fresh) &&
				p.Intents[0].Symbol == "GLD" && p.Intents[0].Deferred == "NYSE_CLOSED", "early latch", p)
			continue
		}
		chaosFile(t, path, latch)
		coin, fund := p.Intents[0], p.Intents[1]
		require(t, coin.Symbol == "BTC/USD" && fund.Symbol == "GLD" && coin.Priority && fund.Priority &&
			coin.Target.String() == "0.00" && fund.Target.String() == "0.00", out.String())
		if !open {
			require(t, coin.Order == nil && coin.Deferred == "CRYPTO_MINIMUM" &&
				fund.Order == nil && fund.Deferred == "NYSE_CLOSED", out.String())
			continue
		}
		require(t, reflect.DeepEqual(coin.Order, &btc) && reflect.DeepEqual(fund.Order, &gld) &&
			result.Mock[btc.ID] == "existing" && result.Mock[gld.ID] == "existing", out.String())
		left := money.MustParse(holidayBTC).Sub(money.MustParse(coin.Order.Qty.String()))
		require(t, left.Fixed(9) == "0.000207247" && barbellpaper.OwnerBTCFloor == left.Fixed(9), "owner BTC", left)
	}
	elapsed := time.Since(start)
	t.Logf("holiday replay including setup: %s", elapsed)
	require(t, elapsed < 5*time.Second && ctx.Err() == nil, "holiday replay exceeded budget", elapsed)
}

func holidayReceipts(t *testing.T, closeNY, openNY time.Time) map[time.Time][]byte {
	t.Helper()
	for _, at := range []time.Time{closeNY, openNY, openNY.Add(6*time.Hour + 30*time.Minute)} {
		dates, err := etfshadow.Sessions(at)
		check(t, err)
		want := closeNY
		if at.After(openNY) {
			want = openNY
		}
		require(t, dates[len(dates)-1].Format(time.DateOnly) == want.Format(time.DateOnly), "wrong completed session", at)
	}

	// Five exclusive UTC bucket ends. Dec 31's ETF close joins at Jan 1
	// midnight and stays the latest completed session through Monday open.
	end := openNY.Truncate(24 * time.Hour)
	etf, frames := chaosTapes(t, end, 65)
	receipts := make(map[time.Time][]byte)
	warmup := len(frames) - 5
	for offset, frame := range frames[warmup:] {
		cutoff := closeNY.Truncate(24*time.Hour).AddDate(0, 0, offset)
		require(t, frame.At.Equal(cutoff), "missing crypto close", cutoff)
		for j, symbol := range []string{"BTC/USD", "ETH/USD"} {
			b := frame.Bars[j]
			require(t, b.Symbol == symbol && b.Closed && b.T.Add(24*time.Hour).Equal(cutoff), symbol, cutoff)
		}
		remaining := 0
		if cutoff.Before(closeNY) {
			remaining = 1
		}
		raw := forward872(t, etf, frames[:warmup+offset+1], cutoff, remaining)
		checkMatrixLocks(t, raw)
		receipts[cutoff] = raw
	}

	return receipts
}

const holidayBTC = "0.000307247"

// $50 cash + $367 frozen GLD + 0.0001 strategy BTC. Account equity
// includes the owner's units, so only the sleeve touches the breaker.
func holidayAccount(t *testing.T, at time.Time, price int64) []byte {
	t.Helper()
	mark := money.Int(price)
	equity := money.Int(417).Add(money.MustParse(holidayBTC).Mul(mark))
	return matrixJSON(t, struct {
		rehearsalAccount
		Budget barbellpaper.SleeveBudget `json:"sleeve_budget"`
	}{
		rehearsalAccount{at.Format(time.RFC3339), equity.Fixed(2), "50.00", []rehearsalPosition{
			{"BTC/USD", holidayBTC, holidayBTC, mark.Fixed(9)},
			{"GLD", "1.000000000", "1.000000000", "367.000000000"},
		}},
		barbellpaper.SleeveBudget{RealizedPnLUSD: "0.00", FeesPaidUSD: "0.00", Positions: []barbellpaper.SleevePosition{
			{Symbol: "BTC/USD", Qty: "0.0001", CostBasisUSD: "10.00"},
			{Symbol: "GLD", Qty: "1", CostBasisUSD: "440.00"},
		}},
	})
}
