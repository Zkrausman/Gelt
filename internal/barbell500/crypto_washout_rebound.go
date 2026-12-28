package barbell500

import (
	"math/big"
	"sort"

	"gelt/internal/money"
)

// WashoutReport includes the exact aligned daily series for independent
// checking. BatchWidth counts distinct rules, not venue or fee replicas.
type WashoutReport struct {
	Schema       string              `json:"schema"`
	Status       string              `json:"status"`
	Route        string              `json:"route"`
	Tier3Locked  bool                `json:"tier3_locked"`
	Synthetic    bool                `json:"synthetic"`
	Split        string              `json:"split"`
	First        string              `json:"first_utc"`
	Last         string              `json:"last_utc"`
	BatchWidth   int                 `json:"batch_width"`
	Tapes        map[string]string   `json:"tape_sha256"`
	Lead         string              `json:"lead"`
	Comparisons  []washoutComparison `json:"comparisons"`
	Dispositions map[string]string   `json:"dispositions"`
}

type washoutComparison struct {
	Venue      string                   `json:"venue"`
	Stress     int64                    `json:"stress"`
	Lead       washoutAccount           `json:"lead"`
	Candidates map[string]washoutResult `json:"candidates"`
}

type washoutAccount struct {
	Final   money.Decimal   `json:"final_equity"`
	Net     money.Decimal   `json:"net_return"`
	MaxDD   money.Decimal   `json:"max_dd"`
	Fees    money.Decimal   `json:"fees_usd"`
	Sides   int             `json:"sides"`
	Trips   int             `json:"breaker_trips"`
	Returns []money.Decimal `json:"returns"`
}

type washoutResult struct {
	washoutAccount
	Full       washoutWindow `json:"full"`
	Underwater washoutWindow `json:"lead_drawdown"`
	Pass       bool          `json:"passes"`
}

type washoutWindow struct {
	Days     int     `json:"days"`
	Pearson  *string `json:"pearson"`
	Spearman *string `json:"spearman"`
	Pass     bool    `json:"below_035"`
}

type washoutRule struct {
	id, symbol string
	stop       int
}

var washoutRules = [...]washoutRule{
	{"btc_3", "BTC/USD", 3}, {"btc_5", "BTC/USD", 5},
	{"eth_3", "ETH/USD", 3}, {"eth_5", "ETH/USD", 5},
}

// Trend is a shared signal, not a fill or the gated lead position.
// In particular a failed breakout today need not end an older hold.
func washoutFlat(c panel) []bool {
	c.volCap = false
	flat := make([]bool, len(c.rows["BTC/USD"]))
	held := ""
	for i := 56; i < len(flat); i++ {
		held = c.choose(i, held)
		flat[i] = held == ""
	}
	return flat
}

func exhausted(rows []bar, i int) bool {
	if i < 56 {
		return false
	}
	last := rows[i-1].close
	if last.Mul(money.Int(100)).Cmp(rows[i-4].close.Mul(money.Int(92))) > 0 {
		return false
	}
	for _, r := range rows[i-21 : i-1] {
		if last.Cmp(r.close) >= 0 {
			return false
		}
	}
	return true
}

func washoutPath(c panel, flat []bool, rule washoutRule, stress int64) ([]money.Decimal, Run, error) {
	// The unused $225 ETF book and $50 reserve are never transferred.
	books := invPair(panel{}, c, stress)
	spot := books[1]
	a := audit{Run: Run{Stress: stress}}
	marks := make([]money.Decimal, len(flat))
	for i, idle := range flat {
		target := ""
		if !a.Halted && idle && i < len(flat)-1 {
			if spot.held != "" {
				if i-spot.entered < rule.stop {
					target = spot.held
				}
			} else if exhausted(c.rows[rule.symbol], i) {
				target = rule.symbol
			}
		}
		idx := [2]int{-1, i}
		if err := books.execute(idx, [2]string{"", target}, invLimits{capUSD, capUSD}, false); err != nil {
			return nil, Run{}, err
		}
		marks[i] = books.equity(idx)
		if err := a.record(start+int64(i)*day, marks[i]); err != nil {
			return nil, Run{}, err
		}
		a.Halted = a.Halted || a.hard || a.peak
	}
	if spot.held != "" || !spot.units.IsZero() || spot.cash != spot.mark || spot.sides%2 != 0 {
		return nil, Run{}, errInvalid
	}
	a.Sides[1], a.Fees[1] = spot.sides, spot.fees
	return marks, a.Run, nil
}

func washoutSummary(marks []money.Decimal, r Run) washoutAccount {
	prev := money.Int(500)
	s := washoutAccount{Final: r.Final, Net: r.Final.Quo(prev).Sub(one), MaxDD: r.MaxDD,
		Fees: r.Fees[0].Add(r.Fees[1]), Sides: r.Sides[0] + r.Sides[1], Returns: make([]money.Decimal, len(marks))}
	if r.Halted {
		s.Trips = 1
	}
	for i, m := range marks {
		s.Returns[i] = m.Quo(prev).Sub(one)
		prev = m
	}
	return s
}

func belowPeak(marks []money.Decimal) []int {
	peak := money.Int(500)
	var indices []int
	for i, m := range marks {
		if m.Cmp(peak) < 0 {
			indices = append(indices, i)
		} else {
			peak = m
		}
	}
	return indices
}

// Double midranks avoid fractions. Re-rank within each window.
func washoutRanks(v []money.Decimal) []money.Decimal {
	order := make([]int, len(v))
	for i := range v {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool { return v[order[i]].Cmp(v[order[j]]) < 0 })
	ranks := make([]money.Decimal, len(v))
	for i := 0; i < len(v); {
		j := i + 1
		for j < len(v) && v[order[j]] == v[order[i]] {
			j++
		}
		for _, k := range order[i:j] {
			ranks[k] = money.Int(int64(i + j + 1))
		}
		i = j
	}
	return ranks
}

// Daily account returns can have unrelated, very large denominators.
// Binary splitting avoids repeated GCDs on a growing rational sum.
// Sums use scales dx, dy, dx², dy² and dx*dy respectively. Both
// scales cancel exactly in the final correlation.
type washoutSums struct {
	dx, dy, x, y, xx, yy, xy *big.Int
}

func washoutProduct(a, b *big.Int) *big.Int { return new(big.Int).Mul(a, b) }

func combineSum(a, b, da, db *big.Int) *big.Int {
	return new(big.Int).Add(washoutProduct(a, db), washoutProduct(b, da))
}

func washoutMoments(x, y []money.Decimal) washoutSums {
	if len(x) == 1 {
		a, _ := new(big.Rat).SetString(x[0].String())
		b, _ := new(big.Rat).SetString(y[0].String())
		u, v := a.Num(), b.Num()
		return washoutSums{a.Denom(), b.Denom(), u, v, washoutProduct(u, u), washoutProduct(v, v), washoutProduct(u, v)}
	}
	mid := len(x) / 2
	a, b := washoutMoments(x[:mid], y[:mid]), washoutMoments(x[mid:], y[mid:])
	return washoutSums{
		washoutProduct(a.dx, b.dx), washoutProduct(a.dy, b.dy),
		combineSum(a.x, b.x, a.dx, b.dx), combineSum(a.y, b.y, a.dy, b.dy),
		combineSum(a.xx, b.xx, washoutProduct(a.dx, a.dx), washoutProduct(b.dx, b.dx)),
		combineSum(a.yy, b.yy, washoutProduct(a.dy, a.dy), washoutProduct(b.dy, b.dy)),
		combineSum(a.xy, b.xy, washoutProduct(a.dx, a.dy), washoutProduct(b.dx, b.dy)),
	}
}

// Pearson is signed. Compare against 7/20 before taking any roots.
// Only the displayed magnitude is truncated, to nine decimal places.
func washoutPearson(x, y []money.Decimal) (*string, bool) {
	if len(x) < 2 || len(x) != len(y) {
		return nil, false
	}
	s := washoutMoments(x, y)
	n := big.NewInt(int64(len(x)))
	centered := func(sum, a, b *big.Int) *big.Int {
		return new(big.Int).Sub(washoutProduct(n, sum), washoutProduct(a, b))
	}
	cross := centered(s.xy, s.x, s.y)
	norm := washoutProduct(centered(s.xx, s.x, s.x), centered(s.yy, s.y, s.y))
	if norm.Sign() <= 0 {
		return nil, false
	}
	sq := washoutProduct(cross, cross)
	pass := cross.Sign() < 0 || washoutProduct(big.NewInt(400), sq).Cmp(washoutProduct(big.NewInt(49), norm)) < 0
	scaled := washoutProduct(sq, big.NewInt(1_000_000_000_000_000_000))
	scaled.Quo(scaled, norm)
	scaled.Sqrt(scaled)
	if cross.Sign() < 0 {
		scaled.Neg(scaled)
	}
	display := money.Int(scaled.Int64()).Quo(money.Int(1_000_000_000)).Fixed(9)
	return &display, pass
}

func washoutCorrelation(x, y []money.Decimal) washoutWindow {
	p, linear := washoutPearson(x, y)
	r, ranked := washoutPearson(washoutRanks(x), washoutRanks(y))
	return washoutWindow{len(x), p, r, linear && ranked}
}

func selectDays(v []money.Decimal, days []int) []money.Decimal {
	out := make([]money.Decimal, len(days))
	for i, k := range days {
		out[i] = v[k]
	}
	return out
}

func (report *WashoutReport) compareWashout(e, c panel, plan defensePlan, venue string) error {
	flat := washoutFlat(c)
	policy := pathPolicy{defense: &plan, window: 20, gate: btcSignedGate(c.rows["BTC/USD"])}
	for stress := int64(1); stress <= 3; stress++ {
		marks, run, err := policy.path(e, c, plan.symbols, nil, "invvol", EnforceBreaker, stress)
		if err != nil {
			return err
		}
		row := washoutComparison{venue, stress, washoutSummary(marks, run), make(map[string]washoutResult)}
		dd := belowPeak(marks)
		underwater := selectDays(row.Lead.Returns, dd)
		for _, rule := range washoutRules {
			series, r, err := washoutPath(c, flat, rule, stress)
			if err != nil {
				return err
			}
			result := washoutResult{washoutAccount: washoutSummary(series, r)}
			result.Full = washoutCorrelation(row.Lead.Returns, result.Returns)
			result.Underwater = washoutCorrelation(underwater, selectDays(result.Returns, dd))
			result.Pass = result.Full.Pass && result.Underwater.Pass && !r.Halted && (stress != 2 || result.Net.Sign() > 0)
			if !result.Pass {
				report.Dispositions[rule.id] = "rejected"
			}
			row.Candidates[rule.id] = result
		}
		report.Comparisons = append(report.Comparisons, row)
	}
	return nil
}

// CryptoWashoutScreen authenticates all three exports before scoring.
// Only the frozen center is evaluated. No ETF-only stress or grid paths.
func CryptoWashoutScreen(etf, cb, ap string) (WashoutReport, error) {
	if err := defensePaths(etf, cb, ap); err != nil {
		return WashoutReport{}, err
	}
	t, h, err := stagedTape(etf, nil)
	if err != nil || t.Source != "synthetic" && (t.Source != "macro" || h != macroDigest) {
		return WashoutReport{}, errInvalid
	}
	e, err := parse(t, false)
	if err != nil {
		return WashoutReport{}, err
	}
	report := WashoutReport{
		Schema: "gelt.batch36.washout.v1", Status: "NOT_QUALIFIED",
		Route: Route, Tier3Locked: true, Synthetic: t.Source == "synthetic",
		Split: "trainval", First: "2023-03-05", Last: "2025-09-10",
		BatchWidth: len(washoutRules), Tapes: map[string]string{"macro": h},
		Lead:         cappedCore + "/signedvar_volcap_55_20/invvol",
		Dispositions: make(map[string]string),
	}
	for _, rule := range washoutRules {
		report.Dispositions[rule.id] = "active"
	}
	venues := []string{"coinbase", "alpaca"}
	var panels [2]panel
	for i, path := range []string{cb, ap} {
		tape, pin, err := stagedTape(path, nil)
		if err != nil || !defenseInputs(t, tape, h, pin, venues[i]) {
			return WashoutReport{}, errInvalid
		}
		panels[i], err = parse(tape, true)
		if err != nil {
			return WashoutReport{}, err
		}
		panels[i].volCap = true
		report.Tapes[venues[i]] = pin
	}
	winners := make([]string, len(t.Sessions))
	for _, j := range e.index {
		winners[j] = lowVolWinner(e, j)
	}
	plan := corePlan(winners, e.rows["SPY"], 200, true)
	for i, venue := range venues {
		if err := report.compareWashout(e, panels[i], plan, venue); err != nil {
			return WashoutReport{}, err
		}
	}
	return report, nil
}
