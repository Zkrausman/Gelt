//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
	optionbook "gelt/internal/options"
)

func TestOptionsPortfolioFilterE2E(t *testing.T) {
	bin := benchBinary704(t)
	dir, sidecars := matrixDir(t), matrixDir(t)
	type quote struct {
		Symbol    string `json:"symbol"`
		Bid       string `json:"bid"`
		Ask       string `json:"ask"`
		Timestamp string `json:"timestamp"`
	}
	type terms struct {
		Multiplier string `json:"multiplier"`
		Shares     string `json:"deliverable_shares"`
		Adjusted   bool   `json:"adjusted"`
	}
	coverage := map[string]terms{}
	var clocks strings.Builder
	for i, day := range []string{"2025-02-07", "2025-02-10"} {
		stamp := day + "T19:00:00Z"
		var quotes []quote
		if i == 0 {
			// IBIT sorts first. The first vertical would otherwise consume
			// exactly half of the shared cap.
			quotes = []quote{
				{"IBIT250221C00100000", "1.7", "2.224", stamp},
				{"IBIT250221C00105000", "1", "1.1", day + "T18:44:59Z"},
				{"IBIT250221C00110000", "0.8", "0.9", stamp},
				{"IBIT250221C00115000", "0.6", "0.7", stamp},
			}
		}
		for _, root := range []string{"QQQ", "SPY"} {
			ask := "2.224"
			if i == 1 {
				ask = "4"
			} // 11 DTE, over both entry limits.
			quotes = append(quotes, quote{root + "250221C00100000", "2", ask, stamp}, quote{root + "250221C00105000", "1", "1.1", stamp})
		}
		for _, q := range quotes {
			coverage[q.Symbol] = terms{"100", "100", false}
		}
		data := matrixJSON(t, struct {
			Day    string  `json:"utc_date"`
			Feed   string  `json:"feed"`
			Quotes []quote `json:"quotes"`
		}{day, "indicative", quotes})
		name := fmt.Sprintf("%x.json", sha256.Sum256(data))
		matrixWrite(t, dir, name, data)
		fmt.Fprintf(&clocks, "%s=%s\n", name, stamp)
	}
	coverage["IBIT250221C00115000"] = terms{"100", "75", false}
	path := matrixWrite(t, sidecars, "terms.json", matrixJSON(t, coverage))
	observed := matrixWrite(t, sidecars, "observed.txt", []byte(clocks.String()))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	op := matrixOperator{ctx: ctx, bin: bin}
	args := []string{"-op", "replay-options-portfolio", "-dir", dir, "-observed-at-file", observed,
		"-roots", "SPY,IBIT,QQQ", "-spots", "SPY=101,QQQ=101,IBIT=101", "-cash", "5000", "-fee", "0.65", "-close-dte", "2",
		"-filter-spreads", "-contract-terms-file", path}
	raw := op.run(t, args...)
	args[7] = "QQQ,SPY,IBIT"
	require(t, bytes.Equal(raw, op.run(t, args...)), "nondeterministic replay")
	var got struct {
		Feed string `json:"feed"`
		optionbook.FilteredPortfolioReplay
	}
	check(t, json.Unmarshal(raw, &got))
	d := money.MustParse
	require(t, got.Feed == "indicative" && got.Status == "NOT_QUALIFIED" && got.Tier3Locked && got.Route == "ROUTE_SHADOW_ONLY" &&
		got.OptionsLiveUnlockUSD == "2500.00" && got.RiskCap == d("250") && got.Committed == got.RiskCap &&
		slices.Equal(got.SkippedRoots, []string{"IBIT"}) && len(got.Marks) == 2, string(raw))
	want := []optionbook.SpreadRejection{
		{Long: "IBIT250221C00100000", Short: "IBIT250221C00105000", Leg: "IBIT250221C00100000", Reason: "absolute_spread"},
		{Long: "IBIT250221C00105000", Short: "IBIT250221C00110000", Leg: "IBIT250221C00105000", Reason: "stale_quote"},
		{Long: "IBIT250221C00110000", Short: "IBIT250221C00115000", Leg: "IBIT250221C00115000", Reason: "nonstandard_contract"},
	}
	require(t, len(got.Rejections) == 1 && slices.Equal(got.Rejections["IBIT"], want), "incorrect diagnostics", got.Rejections)
	open, closed := got.Marks[0], got.Marks[1]
	require(t, len(open.Positions) == 2 && open.OpenRisk == d("250") && open.Cash == d("4752.60") && open.ExitReserve == d("2.60"), "bad allocation", open)
	for i, root := range []string{"QQQ", "SPY"} {
		p := open.Positions[i]
		require(t, p.Root == root && p.Allocated == d("125") && p.Book.Debit == d("122.40") && p.Book.Remaining == 1, "bad book", p)
	}
	require(t, closed.OpenRisk.IsZero() && closed.ExitReserve.IsZero() && closed.Fees == d("5.20") &&
		closed.Realized == d("-70") && closed.Cash == d("4930") && closed.Equity == closed.Cash, "bad close", closed)
}
