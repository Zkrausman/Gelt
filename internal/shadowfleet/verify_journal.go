package shadowfleet

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"gelt/internal/money"
)

// VerifyConfig pins the original manifest bytes (including whitespace).
// Empty Mode selects the writer mode by the first state hash.
type VerifyConfig struct {
	Manifest []byte
	Mode     string
}

// VerifyReport contains no prefix statistics on rejection.
type VerifyReport struct {
	Valid      bool
	LineNumber int
	Code       string
	Events     int
	StateHash  string
	Drift      money.Decimal
}

const (
	truncated         = "TRUNCATED_JSON"
	hashMismatch      = "HASH_MISMATCH"
	nonMonotonic      = "NON_MONOTONIC_TS"
	duplicateBar      = "DUPLICATE_BAR"
	negativeBalance   = "NEGATIVE_BALANCE"
	conservationDrift = "CONSERVATION_DRIFT"
)

// Keep untrusted rational text out of big.Rat.UnmarshalText, which accepts
// exponents and non-decimal bases that the journal writer never emits.
type journalFill struct {
	Symbol, Side                                    string
	Price, Qty, Gross, FeeUSD, SlippageUSD, DustUSD string
}

type journalEntry struct {
	Bars      []Bar
	Fills     []journalFill
	StateHash string
}

func rejectJournal(n int, code string) (VerifyReport, error) {
	return VerifyReport{LineNumber: n, Code: code}, fmt.Errorf("journal line %d: %s", n, code)
}

// VerifyJournal replays from inception without invoking recover, which can
// truncate an unfinished tail. Even a complete JSON value needs its commit LF.
func VerifyJournal(r io.Reader, cfg VerifyConfig) (VerifyReport, error) {
	if r == nil {
		return rejectJournal(1, truncated)
	}
	in := bufio.NewReaderSize(r, 64<<10)
	var b *book
	var lastHash string
	for n := 1; ; n++ {
		line, err := in.ReadSlice('\n')
		if err == io.EOF && len(line) == 0 && b != nil {
			return VerifyReport{Valid: true, Events: n - 1, StateHash: lastHash}, nil
		}
		var ev journalEntry
		if err != nil || json.Unmarshal(line, &ev) != nil || len(ev.Bars) == 0 || ev.StateHash == "" {
			return rejectJournal(n, truncated)
		}
		// Recovery requires byte identity. This also rejects duplicate keys,
		// aliases, omitted fields, unknown fields and noncanonical UTC times.
		raw, err := json.Marshal(ev)
		if err != nil || !bytes.Equal(raw, line[:len(line)-1]) {
			return rejectJournal(n, truncated)
		}
		if code := ev.sequence(b); code != "" {
			return rejectJournal(n, code)
		}
		var code string
		if b == nil {
			b, code = cfg.first(ev, line)
		} else {
			code = ev.advance(b, line)
		}
		if code != "" {
			return rejectJournal(n, code)
		}
		lastHash = ev.StateHash
	}
}

func (ev journalEntry) sequence(b *book) string {
	seen := make(map[string]bool)
	for _, bar := range ev.Bars {
		if bar.T.IsZero() || bar.T.Location() != time.UTC || !bar.T.Equal(ev.Bars[0].T) {
			return nonMonotonic
		}
		if seen[bar.Symbol] || (b != nil && bar.T.Equal(b.Last)) {
			return duplicateBar
		}
		seen[bar.Symbol] = true
		if b != nil && !bar.T.Equal(b.next()) {
			return nonMonotonic
		}
	}
	if len(ev.Bars) > 2 {
		return truncated
	}
	return ""
}

// State hashes commit to Mode and TradeFrom. The first bar is b.next()
// even during the 152-day forward warmup. Never read mutable snapshots.
func (cfg VerifyConfig) first(ev journalEntry, line []byte) (*book, string) {
	for _, mode := range []string{"replay", "live-forward"} {
		if cfg.Mode != "" && cfg.Mode != mode {
			continue
		}
		b, err := parse(cfg.Manifest, mode)
		if err != nil {
			continue
		}
		b.TradeFrom = ev.Bars[0].T
		if mode == "live-forward" {
			b.TradeFrom = b.TradeFrom.Add(152 * day)
		}
		if code := ev.advance(b, line); code != hashMismatch {
			return b, code
		}
	}
	return nil, hashMismatch
}

func (ev journalEntry) advance(b *book, line []byte) string {
	if len(ev.Bars) != len(b.Legs) {
		return truncated
	}
	for i, bar := range ev.Bars {
		if bar.Symbol != b.Legs[i].Symbol || !bar.validFor(b.interval()) {
			return truncated
		}
	}
	next, want, err := b.record(ev.Bars)
	if err != nil {
		return conservationDrift
	}
	// record hashes exactly json.Marshal(next), then encodes the actual
	// fills. Check both commitments, including order, fees and rounding dust.
	var expected struct{ StateHash string }
	if !bytes.Equal(line, want) && (json.Unmarshal(want, &expected) != nil || expected.StateHash != ev.StateHash) {
		return hashMismatch
	}
	if len(ev.Fills) > len(next.Legs) {
		return conservationDrift
	}
	for i, p := range next.Legs {
		if code := ev.reconcile(b.Legs[i], p, ev.Bars[i]); code != "" {
			return code
		}
	}
	if !bytes.Equal(line, want) {
		return conservationDrift
	}
	b.State = next
	return ""
}

var journalRatio = regexp.MustCompile(`^(0|-?[1-9][0-9]{0,255}(/[1-9][0-9]{0,255})?)$`)

func receiptDecimal(s string) (money.Decimal, bool) {
	if !journalRatio.MatchString(s) {
		return money.Decimal{}, false
	}
	num, den, fraction := strings.Cut(s, "/")
	n, err := money.Parse(num)
	if err != nil || !fraction {
		return n, err == nil
	}
	d, err := money.Parse(den)
	if err != nil {
		return money.Decimal{}, false
	}
	return n.Quo(d), true
}

// Independently post the recorded receipts against the opening balances.
// At the same open mark the only value lost is fees, slippage and dust.
func (ev journalEntry) reconcile(before, after position, bar Bar) string {
	cash, cOK := receiptDecimal(before.Cash.RatString())
	qty, qOK := receiptDecimal(before.Qty.RatString())
	open, oOK := receiptDecimal(number(bar.O).RatString())
	endCash, ecOK := receiptDecimal(after.Cash.RatString())
	endQty, eqOK := receiptDecimal(after.Qty.RatString())
	if !cOK || !qOK || !oOK || !ecOK || !eqOK {
		return conservationDrift
	}
	value := cash.Add(qty.Mul(open))
	for _, f := range ev.Fills {
		if f.Symbol != before.Symbol {
			continue
		}
		var price, units, gross, fee, slip, dust money.Decimal
		for _, field := range []struct {
			text string
			dst  *money.Decimal
		}{
			{f.Price, &price}, {f.Qty, &units}, {f.Gross, &gross}, {f.FeeUSD, &fee}, {f.SlippageUSD, &slip}, {f.DustUSD, &dust},
		} {
			d, ok := receiptDecimal(field.text)
			if !ok {
				return truncated
			}
			if d.Sign() < 0 {
				return negativeBalance
			}
			*field.dst = d
		}
		switch f.Side {
		case "buy":
			cash, qty = cash.Sub(gross), qty.Add(units)
		case "sell":
			cash, qty = cash.Add(gross).Sub(fee).Sub(dust), qty.Sub(units)
		default:
			return conservationDrift
		}
		if cash.Sign() < 0 || qty.Sign() < 0 {
			return negativeBalance
		}
		if units.Mul(open.Sub(price).Abs()) != slip {
			return conservationDrift
		}
		value = value.Sub(fee).Sub(slip).Sub(dust)
	}
	if after.Cash.Sign() < 0 || after.Qty.Sign() < 0 {
		return negativeBalance
	}
	if !value.Sub(cash.Add(qty.Mul(open))).IsZero() || cash != endCash || qty != endQty {
		return conservationDrift
	}
	return ""
}
