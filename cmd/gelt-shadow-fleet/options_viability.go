package main

import (
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"gelt/internal/money"
	"gelt/internal/options"
)

const optionsViabilityOp = "evaluate-options-viability"

func evaluateOptionsViability(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsViabilityOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "dir", "observed-at-file", "contract-terms-file", "max-collateral-usd", "close-dte", "fee", "out"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsViabilityOp {
		return errOperator
	}
	dir, clocks, termsPath, path := values["dir"], values["observed-at-file"], values["contract-terms-file"], values["out"]
	for _, p := range []string{dir, clocks, termsPath, path} {
		name := filepath.Base(p)
		if !filepath.IsAbs(p) || filepath.Clean(p) != p || p == "/" || name == "HEAD" ||
			strings.HasPrefix(name, ".") || strings.HasSuffix(strings.ToLower(name), ".env") ||
			strings.Contains(strings.ToUpper(p), "SEALED-HOLDOUT") || strings.Contains(p+"/", "/gelt-datalake/") {
			return errOperator
		}
	}
	if clocks == termsPath || path == clocks || path == termsPath || snapshotName.MatchString(filepath.Base(path)) {
		return errOperator
	}
	for _, file := range []string{clocks, termsPath, path} {
		if file == dir || strings.HasPrefix(file, dir+"/") {
			return errOperator
		}
	}
	dte, err := strconv.Atoi(values["close-dte"])
	if err != nil || strconv.Itoa(dte) != values["close-dte"] || dte < 5 || dte > 14 {
		return errOperator
	}
	fee, err := money.Parse(values["fee"])
	if err != nil || !optionPrice.MatchString(values["fee"]) || fee.Sign() <= 0 {
		return errOperator
	}
	cfg := options.ViabilityConfig{CloseDTE: dte, FeePerContractUSD: fee}
	if raw := values["max-collateral-usd"]; raw != "" {
		cfg.MaxCollateralUSD, err = money.Parse(raw)
		if err != nil || !optionPrice.MatchString(raw) || cfg.MaxCollateralUSD.IsZero() {
			return errOperator
		}
	}
	report, err := readViabilityCorpus(dir, clocks, termsPath, cfg)
	if err != nil {
		return errSnapshot
	}
	data, err := marshalViability(report)
	if err != nil {
		return errSnapshot
	}
	data = append(data, '\n')
	if publishViability(path, data) != nil {
		return errSnapshot
	}
	_, err = out.Write(data)
	return err
}

// Create a new receipt only. commitAudit pins the staged bytes and parent
// and atomically refuses any existing destination, even a racing writer.
func publishViability(path string, data []byte) error {
	parent := filepath.Dir(path)
	root, err := etfPrivateRoot(parent)
	if err != nil {
		return errSnapshot
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		return errSnapshot
	}
	defer func() { _ = dir.Close() }()
	if syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errSnapshot
	}
	update := forwardUpdate{name: filepath.Base(path), data: data}
	defer func() {
		if update.tmp != "" {
			_ = root.Remove(update.tmp)
		}
	}()
	if update.stage(root) != nil {
		return errSnapshot
	}
	return commitAudit(root, parent, dir, &update, nil)
}

// Only the CLI rounds. Preserve null metrics and keep all decisions in
// the exact evaluator, including when a displayed value rounds to a limit.
type viabilityStatsJSON struct {
	Status                 string             `json:"status"`
	Pairs                  int                `json:"pairs"`
	MissingExits           int                `json:"missing_exits"`
	Pending                int                `json:"pending"`
	BreakevenWinRatePct    *money.WireDecimal `json:"breakeven_win_rate_pct"`
	MedianDragPctMaxProfit *money.WireDecimal `json:"median_drag_pct_max_profit"`
	MeanNetChangeUSD       *money.WireDecimal `json:"mean_net_change_usd"`
}

type viabilityTierJSON struct {
	Multiplier int                `json:"fee_multiplier"`
	Fee        money.WireDecimal  `json:"fee_per_leg_contract"`
	Debit      viabilityStatsJSON `json:"debit"`
	Credit     viabilityStatsJSON `json:"credit"`
}

type viabilityRootJSON struct {
	SmallAccountVerdict string               `json:"small_account_verdict"`
	FeeStress           [2]viabilityTierJSON `json:"fee_stress"`
}

func viabilityDisplay(s options.ViabilityStats) (viabilityStatsJSON, error) {
	out := viabilityStatsJSON{Status: s.Status, Pairs: s.Pairs, MissingExits: s.MissingExits, Pending: s.Pending}
	for _, field := range []struct {
		value *money.Decimal
		dst   **money.WireDecimal
	}{
		{s.BreakevenWinRatePct, &out.BreakevenWinRatePct},
		{s.MedianDragPctMaxProfit, &out.MedianDragPctMaxProfit},
		{s.MeanNetChangeUSD, &out.MeanNetChangeUSD},
	} {
		if field.value == nil {
			continue
		}
		v, err := money.NewWireDecimal(*field.value, 18)
		if err != nil {
			return viabilityStatsJSON{}, err
		}
		*field.dst = &v
	}
	return out, nil
}

func marshalViability(r options.ViabilityReport) ([]byte, error) {
	capUSD, err := money.NewWireDecimal(r.MaxCollateralUSD, 2)
	if err != nil {
		return nil, err
	}
	roots := make(map[string]viabilityRootJSON, len(r.Roots))
	for root, result := range r.Roots {
		row := viabilityRootJSON{SmallAccountVerdict: result.SmallAccountVerdict}
		for i, tier := range result.FeeStress {
			dst := &row.FeeStress[i]
			dst.Multiplier = tier.Multiplier
			dst.Fee, err = money.NewWireDecimal(tier.Fee, 16)
			if err != nil {
				return nil, err
			}
			dst.Debit, err = viabilityDisplay(tier.Debit)
			if err != nil {
				return nil, err
			}
			dst.Credit, err = viabilityDisplay(tier.Credit)
			if err != nil {
				return nil, err
			}
		}
		roots[root] = row
	}
	return json.Marshal(struct {
		Tier3Locked          bool                            `json:"tier3_locked"`
		Route                string                          `json:"route"`
		Qualification        string                          `json:"qualification"`
		OptionsLiveUnlockUSD string                          `json:"options_live_unlock_usd"`
		Feed                 string                          `json:"feed"`
		Disclaimer           string                          `json:"disclaimer"`
		ContractTermsStatus  string                          `json:"contract_terms_status"`
		MaxCollateralUSD     money.WireDecimal               `json:"max_collateral_usd"`
		CloseDTE             int                             `json:"close_dte"`
		Observations         []options.ComparisonObservation `json:"observations"`
		Roots                map[string]viabilityRootJSON    `json:"roots"`
	}{r.Tier3Locked, r.Route, r.Qualification, r.OptionsLiveUnlockUSD, r.Feed, r.Disclaimer, r.ContractTermsStatus, capUSD, r.CloseDTE, r.Observations, roots})
}
