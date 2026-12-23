// Package shadowfleet simulates isolated spot strategies on shared bars.
package shadowfleet

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"os"
	"regexp"
	"strings"
	"time"

	"gelt/pkg/rules"
	"gelt/pkg/strategies"
)

type manifest struct {
	Version int               `json:"version"`
	ID      string            `json:"strategy_id"`
	Fee     *int64            `json:"fee_bps"`
	Slip    *int64            `json:"slippage_bps"`
	Cash    string            `json:"starting_cash"`
	Rules   []json.RawMessage `json:"rules"`
}

var idPattern = regexp.MustCompile("^[a-z][a-z0-9_-]{0,63}$")
var decimal = regexp.MustCompile("^[0-9]{1,18}([.][0-9]{1,18})?$")

func number(s string) *big.Rat {
	if !decimal.MatchString(s) {
		return nil
	}
	n, _ := new(big.Rat).SetString(s)
	return n
}

type signal struct {
	v4      func(rules.DayV4) bool
	v5      func(rules.DayV4, time.Time, *big.Rat) bool
	ma      *strategies.DailyState
	daily   *strategies.DailyStateV3
	history []Bar
}

func compile(raw json.RawMessage, mode string) (string, signal, error) {
	var r struct{ Symbol, Sizing, Schema string }
	if json.Unmarshal(raw, &r) == nil {
		if mode == "replay" && r.Schema == "crypto-rules/v5" {
			rule, err := rules.CompileV5(raw)
			if err != nil {
				return "", signal{}, err
			}
			next, err := rule.ShadowSignal()
			return r.Symbol, signal{v5: next}, err
		}
		if mode == "replay" && r.Schema == "crypto-rules/v4" {
			rule, err := rules.CompileV4(raw)
			if err != nil {
				return "", signal{}, err
			}
			next, err := rule.ShadowSignal()
			return r.Symbol, signal{v4: next}, err
		}
		if r.Schema == "crypto-rules/v2" {
			rule, err := strategies.CompileDaily(raw)
			if err == nil {
				return r.Symbol, signal{ma: rule.NewState()}, nil
			}
		} else if r.Sizing == "fixed" {
			rule, err := strategies.CompileDailyV3(raw)
			if err == nil {
				return rule.Symbol(), signal{daily: rule.NewState()}, nil
			}
		}
	}
	return "", signal{}, errors.New("unsupported daily rule")
}

// Daily decisions lag two bars. The hourly open uses only the prior closed hour.
func (s *signal) observe(b Bar) (bool, string, error) {
	h := s.history
	s.history = append(h[max(0, len(h)-61):], b)
	regime := "warming"
	lag := 2
	if s.v5 != nil {
		lag = 1
	}
	if len(h) < lag {
		return false, regime, nil
	}
	prior := h[len(h)-lag]
	closePrice := number(prior.C)
	if len(h) >= 60+lag {
		ratio := new(big.Rat).Quo(closePrice, number(h[len(h)-lag-60].C))
		regime = "chop"
		if ratio.Cmp(big.NewRat(115, 100)) > 0 {
			regime = "bull"
		} else if ratio.Cmp(big.NewRat(85, 100)) < 0 {
			regime = "bear"
		}
	}
	if s.v5 != nil {
		return s.v5(candle(prior), b.T, number(b.O)), regime, nil
	}
	if s.v4 != nil {
		return s.v4(candle(prior)), regime, nil
	}
	end := prior.T.Add(day)
	known := end.Add(time.Minute)
	if s.ma != nil {
		d, err := s.ma.ObservePrice(end, known, b.T, closePrice)
		return d.Ready && d.Long, regime, err
	}
	d, err := s.daily.Observe(strategies.DailyBarV3{Symbol: b.Symbol, End: end, KnownAt: known, High: number(prior.H), Low: number(prior.L), Close: closePrice}, b.T)
	return d.Ready && d.Long, regime, err
}

// Reject repeated keys and case aliases before decoding the outer envelope.
func decodeManifest(raw []byte) (manifest, error) {
	var m manifest
	invalid := errors.New("invalid manifest")
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return manifest{}, invalid
	}
	fields := map[string]any{"version": &m.Version, "strategy_id": &m.ID, "fee_bps": &m.Fee, "slippage_bps": &m.Slip, "starting_cash": &m.Cash, "rules": &m.Rules}
	for d.More() {
		k, e := d.Token()
		name, ok := k.(string)
		if e != nil || !ok || fields[name] == nil || d.Decode(fields[name]) != nil {
			return manifest{}, invalid
		}
		delete(fields, name)
	}
	cash := number(m.Cash)
	if _, e := d.Token(); e != nil || len(fields) != 0 || d.Decode(new(any)) != io.EOF ||
		m.Version != 1 || !idPattern.MatchString(m.ID) || cash == nil || cash.Sign() <= 0 ||
		m.Fee == nil || m.Slip == nil || *m.Fee < 0 || *m.Fee >= 10000 || *m.Slip < 0 || *m.Slip >= 10000 ||
		len(m.Rules) < 1 || len(m.Rules) > 2 {
		return manifest{}, invalid
	}
	return m, nil
}

func parse(raw []byte, mode string) (*book, error) {
	m, err := decodeManifest(raw)
	if err != nil {
		return nil, err
	}
	return m.legacyBook(raw, mode)
}

func (m manifest) legacyBook(raw []byte, mode string) (*book, error) {
	cash := number(m.Cash)
	b := &book{State: State{ID: m.ID, Mode: mode, Config: fmt.Sprintf("%x", sha256.Sum256(raw)), Initial: cash, Peak: cash, Equity: cash, Drawdown: new(big.Rat)}, fee: *m.Fee, slip: *m.Slip}
	for _, r := range m.Rules {
		symbol, s, err := compile(r, mode)
		if err != nil {
			return nil, err
		}
		if len(b.Legs) > 0 && (symbol == b.Legs[0].Symbol || (s.v5 != nil) != (b.signals[0].v5 != nil)) {
			return nil, errors.New("invalid manifest")
		}
		amount := new(big.Rat).Quo(cash, big.NewRat(int64(len(m.Rules)), 1))
		b.Legs = append(b.Legs, position{Symbol: symbol, Initial: amount, Cash: amount, Qty: new(big.Rat), Basis: new(big.Rat), Realized: new(big.Rat), Unrealized: new(big.Rat), Fees: new(big.Rat), Turnover: new(big.Rat), Mark: new(big.Rat)})
		b.signals = append(b.signals, s)
	}
	return b, nil
}

func load(path, mode string) ([]*book, error) {
	dir, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	files, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var books []*book
	counts := map[string]int{}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".json") || !f.Type().IsRegular() {
			continue
		}
		raw, readErr := dir.ReadFile(f.Name())
		b, e := parse(raw, mode)
		if readErr != nil || e != nil {
			slog.Error("manifest quarantined", "file", f.Name())
			continue
		}
		counts[b.ID]++
		books = append(books, b)
	}
	valid := books[:0]
	for _, b := range books {
		if counts[b.ID] != 1 {
			slog.Error("duplicate quarantined", "strategy_id", b.ID)
			continue
		}
		valid = append(valid, b)
	}
	if len(valid) == 0 || len(valid) > 64 {
		return nil, errors.New("need 1 to 64 valid strategies")
	}
	return valid, nil
}
