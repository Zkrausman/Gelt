package options

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
)

// ContractTerms is a replay-local attestation for the entire supplied series.
// A zero value covers no symbols. Neither OCC shape nor quotes imply coverage.
type ContractTerms struct {
	standard map[string]bool
}

// ParseContractTerms accepts an OCC-keyed object. Only explicit, complete
// standard terms grant coverage. Unknown fields cannot silently describe
// additional deliverables. Ambiguous object keys invalidate the input.
func ParseContractTerms(data []byte) (ContractTerms, error) {
	rows, err := termsObject(data, maxSnapshotQuotes)
	if err != nil {
		return ContractTerms{}, err
	}
	terms := ContractTerms{standard: make(map[string]bool, len(rows))}
	for symbol, raw := range rows {
		c, err := ParseOCC(symbol)
		if err != nil || strings.Contains(symbol, " ") || (c.Root != "SPY" && c.Root != "QQQ" && c.Root != "IBIT") {
			return ContractTerms{}, errFixture
		}
		if raw[0] != '{' {
			continue
		}
		fields, err := termsObject(raw, 32)
		if err != nil {
			return ContractTerms{}, err
		}
		var multiplier, shares string
		terms.standard[symbol] = len(fields) == 3 && string(fields["adjusted"]) == "false" &&
			json.Unmarshal(fields["multiplier"], &multiplier) == nil && multiplier == "100" &&
			json.Unmarshal(fields["deliverable_shares"], &shares) == nil && shares == "100"
	}
	return terms, nil
}

// Decode names before checking uniqueness, including escaped aliases.
func termsObject(data []byte, limit int) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errFixture
	}
	values := make(map[string]json.RawMessage)
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		var raw json.RawMessage
		if err != nil || !ok || values[name] != nil || len(values) >= limit || dec.Decode(&raw) != nil {
			return nil, errFixture
		}
		values[name] = raw
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, errFixture
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errFixture
	}
	return values, nil
}

type FilteredPortfolioReplay struct {
	PortfolioReplay
	Status     string                       `json:"status"`
	Rejections map[string][]SpreadRejection `json:"rejections"`
}

// ReplayPortfolioFiltered has no evidence of contract terms. It produces
// refusals only. Use ContractTerms.ReplayPortfolioFiltered for funded replay.
func ReplayPortfolioFiltered(records []Snapshot, spots map[string]money.Decimal, roots []string, cash, fee money.Decimal, closeDTE int, limits SpreadLimits) (FilteredPortfolioReplay, error) {
	return ContractTerms{}.ReplayPortfolioFiltered(records, spots, roots, cash, fee, closeDTE, limits)
}

// ReplayPortfolioFiltered verifies both original legs before assessing a
// vertical and again before marking or closing an open position.
func (terms ContractTerms) ReplayPortfolioFiltered(records []Snapshot, spots map[string]money.Decimal, roots []string, cash, fee money.Decimal, closeDTE int, limits SpreadLimits) (FilteredPortfolioReplay, error) {
	return replayFiltered(records, spots, roots, cash, fee, closeDTE, limits, func(time.Time) ContractTerms { return terms })
}

func replayFiltered(records []Snapshot, spots map[string]money.Decimal, roots []string, cash, fee money.Decimal, closeDTE int, limits SpreadLimits, termsAt func(time.Time) ContractTerms) (FilteredPortfolioReplay, error) {
	var zero FilteredPortfolioReplay
	if len(records) < 2 || len(records) > 256 || closeDTE < 2 || closeDTE >= 45 || !limits.Valid() ||
		!cash.Valid() || cash.Sign() <= 0 || !fee.Valid() || fee.Sign() < 0 ||
		len(roots) == 0 || len(roots) > 3 || len(spots) != len(roots) || !ConsecutiveSnapshotSessions(records) {
		return zero, errFixture
	}
	roots = slices.Clone(roots)
	slices.Sort(roots)
	for i, root := range roots {
		if i > 0 && root == roots[i-1] || (root != "SPY" && root != "QQQ" && root != "IBIT") ||
			!spots[root].Valid() || spots[root].Sign() <= 0 {
			return zero, errFixture
		}
	}
	result := FilteredPortfolioReplay{
		PortfolioReplay: PortfolioReplay{Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", OptionsLiveUnlockUSD: "2500.00",
			CloseDTE: closeDTE, InitialCash: cash, RiskCap: money.Int(250), Marks: []PortfolioMark{}},
		Status:     "NOT_QUALIFIED",
		Rejections: make(map[string][]SpreadRejection),
	}
	if cash.Cmp(result.RiskCap) < 0 {
		result.RiskCap = cash
	}
	fourFees := fee.Mul(money.Int(4))
	if !fourFees.Valid() || fourFees.Cmp(result.RiskCap) >= 0 {
		return zero, errFixture
	}

	first := records[0]
	chain, err := limits.entryChain(first)
	if err != nil {
		return zero, err
	}
	entryTerms := termsAt(first.At)
	var spreads []portfolioSpread
	for _, root := range roots {
		left := result.RiskCap.Sub(result.Committed)
		tape := Tape{Cash: left, Spot: spots[root], Fee: fee, Contracts: 1, CloseDTE: closeDTE}
		frame, refused := entryTerms.selectVertical(chain, root, tape, first.At)
		if len(refused) > 0 {
			result.Rejections[root] = refused
		}
		if frame.Short == nil {
			result.SkippedRoots = append(result.SkippedRoots, root)
			continue
		}
		// Restrict each book to its own debit and both rounds of fees.
		tape.Cash = frame.Long.Ask.Sub(frame.Short.Bid).Mul(money.Int(100)).Add(fourFees)
		if !tape.Cash.Valid() || tape.Cash.Cmp(left) > 0 {
			return zero, errFixture
		}
		result.Committed = result.Committed.Add(tape.Cash)
		tape.Frames = []Frame{frame}
		spreads = append(spreads, portfolioSpread{tape, PortfolioPosition{Root: root, Allocated: tape.Cash}})
	}

	remaining := 128 << 20
	for i, record := range records {
		if len(record.Data) > remaining {
			return zero, errFixture
		}
		remaining -= len(record.Data)
		var legs []leg
		terms := entryTerms
		if i > 0 {
			legs, err = decodeSnapshot(record)
			if err != nil {
				return zero, err
			}
			terms = termsAt(record.At)
		}
		// Even an all-refused series must authenticate every capture.
		if len(spreads) == 0 {
			continue
		}
		last := i == len(records)-1
		idle := cash.Sub(result.Committed)
		mark := PortfolioMark{Name: record.Name, At: record.At, Cash: idle, Equity: idle}
		for j := range spreads {
			spread := &spreads[j]
			b := spread.position.Book
			if b.Remaining != 0 && (!terms.standard[b.Long] || !terms.standard[b.Short]) {
				return zero, errFixture
			}
			if err := spread.observe(legs, record.At, last); err != nil {
				return zero, err
			}
			p := spread.position
			if p.Book.Debit.Add(fourFees) != p.Allocated {
				return zero, errFixture
			}
			mark.Positions = append(mark.Positions, p)
			if p.Book.Remaining != 0 {
				mark.OpenRisk = mark.OpenRisk.Add(p.Allocated)
				mark.ExitReserve = mark.ExitReserve.Add(fee.Mul(money.Int(2)))
			}
			mark.Cash = mark.Cash.Add(p.Book.Cash)
			mark.Basis = mark.Basis.Add(p.Book.Basis)
			mark.Fees = mark.Fees.Add(p.Book.Fees)
			mark.Realized = mark.Realized.Add(p.Book.Realized)
			mark.Unrealized = mark.Unrealized.Add(p.Book.Unrealized)
			mark.Equity = mark.Equity.Add(p.Book.Equity)
		}
		if !mark.conserved(cash, result.RiskCap) || last && !mark.OpenRisk.IsZero() {
			return zero, errFixture
		}
		result.Marks = append(result.Marks, mark)
	}
	return result, nil
}

// Keep original adjacency and trade direction. A missing short attestation
// must veto the pair even when its long also has a poor quote.
func (terms ContractTerms) selectVertical(chain []entryLeg, root string, tape Tape, at time.Time) (Frame, []SpreadRejection) {
	var selected Frame
	var refused []SpreadRejection
	for i := 1; i < len(chain); i++ {
		long, short := chain[i-1], chain[i]
		if long.Root != root || short.Root != root || long.Right != short.Right || long.Expiry != short.Expiry {
			continue
		}
		if long.Right == "P" {
			long, short = short, long
		}
		if !terms.standard[long.OCC] || !terms.standard[short.OCC] {
			leg := long.OCC
			if terms.standard[long.OCC] {
				leg = short.OCC
			}
			refused = append(refused, SpreadRejection{Long: long.OCC, Short: short.OCC, Leg: leg, Reason: "nonstandard_contract"})
			continue
		}
		frame, rejection := assessSpread(long, short, tape, at)
		if rejection.Reason != "" {
			refused = append(refused, rejection)
		} else if selected.Short == nil {
			selected = frame
		}
	}
	return selected, refused
}
