package lifecycle

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"time"

	"gelt/internal/money"
)

// decayEvidence supplies the frozen backtest moments and the daily forward
// prefix through this bar. Sigma is supplied, never estimated from that prefix.
type decayEvidence struct {
	Days    int        `json:"backtest_days"`
	End     time.Time  `json:"backtest_end"`
	Mean    *decimal   `json:"backtest_mean"`
	Sigma   *decimal   `json:"backtest_sigma"`
	Forward []decayDay `json:"forward"`
}

type decayDay struct {
	Bar    time.Time `json:"bar_ts"`
	Return *decimal  `json:"return"`
	Slip   *decimal  `json:"slippage_bps"`
}

const slipDays = 5

// Store a numeric fingerprint because receipt metrics are canonical decimals.
// Later observations may extend the prefix but cannot refit the baseline or
// change already committed observations.
func (d decayEvidence) fingerprint(modeled decimal) (string, error) {
	raw, err := json.Marshal(struct {
		decayEvidence
		Modeled decimal
	}{d, modeled})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return new(big.Int).SetBytes(sum[:]).String(), nil
}

func decayMidnight(t time.Time) bool {
	_, offset := t.Zone()
	return !t.IsZero() && offset == 0 && t.Equal(t.UTC().Truncate(24*time.Hour))
}

func decaySignal(e evidence, prior Receipt, bar time.Time, m map[string]string, p policy) (string, error) {
	pin := prior.Metrics["decay_prefix"]
	if e.Decay == nil {
		if pin != "" {
			m["decay_prefix"], m["decay_days"] = pin, prior.Metrics["decay_days"]
			return "INSUFFICIENT_EVIDENCE", nil
		}
		return "", nil
	}
	d := *e.Decay
	n := len(d.Forward)
	if d.Days < 160 || !decayMidnight(d.End) ||
		d.Mean == nil || d.Mean.Cmp(money.Int(-1)) < 0 || d.Sigma == nil || d.Sigma.Sign() <= 0 || e.Modeled == nil ||
		n == 0 || !d.End.Before(d.Forward[0].Bar) || !d.Forward[n-1].Bar.Equal(bar) {
		return "", errors.New("invalid decay baseline or horizon")
	}
	if pin != "" {
		count, err := strconv.Atoi(prior.Metrics["decay_days"])
		if err != nil || count < 1 || count > n {
			return "", errors.New("invalid decay prefix length")
		}
		old := d
		old.Forward = d.Forward[:count]
		got, err := old.fingerprint(*e.Modeled)
		if err != nil || got != pin {
			return "", errors.New("decay history or baseline changed")
		}
	}

	var slow, down, up, z, cost decimal
	slowAllowance, fastAllowance := money.MustParse("0.35"), money.MustParse("1.5")
	for i, row := range d.Forward {
		if !decayMidnight(row.Bar) ||
			i > 0 && !row.Bar.Equal(d.Forward[i-1].Bar.AddDate(0, 0, 1)) ||
			row.Return == nil || row.Return.Cmp(money.Int(-1)) < 0 || row.Slip == nil {
			return "", errors.New("invalid daily decay observation")
		}
		if n < slipDays {
			continue
		}
		z = row.Return.Sub(*d.Mean).Quo(*d.Sigma)
		slow = positive(slow.Sub(z).Sub(slowAllowance))
		down = positive(down.Sub(z).Sub(fastAllowance))
		up = positive(up.Add(z).Sub(fastAllowance))
		if i >= n-slipDays {
			cost = cost.Add(*row.Slip)
		}
		if !z.Valid() || !slow.Valid() || !up.Valid() || !down.Valid() || !cost.Valid() {
			return "", errors.New("decay arithmetic out of range")
		}
	}
	key, err := d.fingerprint(*e.Modeled)
	if err != nil {
		return "", err
	}
	m["decay_prefix"], m["decay_days"] = key, strconv.Itoa(n)
	// Pin short prefixes without treating a partial window as clean
	// evidence or blocking an explicit safety exit.
	if n < slipDays {
		return "INSUFFICIENT_EVIDENCE", nil
	}
	realized := cost.Quo(money.Int(slipDays))
	drift := realized.Sub(*e.Modeled)
	limit := e.Modeled.Abs().Mul(money.MustParse("0.75"))
	if limit.Cmp(one) < 0 {
		limit = one
	}
	if !realized.Valid() || !drift.Valid() || !limit.Valid() {
		return "", errors.New("decay slippage out of range")
	}
	m["return_z"], m["slow_loss"], m["fast_down"], m["fast_up"] = z.String(), slow.String(), down.String(), up.String()
	m["decay_realized_slippage_bps"], m["decay_slippage_drift_bps"], m["slippage_threshold_bps"] = realized.String(), drift.String(), limit.String()
	if drift.Cmp(limit) >= 0 {
		m["slippage_watch"] = "1"
	}
	if slow.Cmp(money.Int(11)) >= 0 {
		m["loss_watch"] = "1"
	}
	switch {
	case up.Cmp(money.Int(11)) >= 0 || down.Cmp(money.Int(11)) >= 0:
		return "FAST_BREAK", nil
	case slow.Cmp(money.Int(14)) >= 0:
		return "ALPHA_DECAY", nil
	case drift.Cmp(p.Drift) > 0:
		return "SLIPPAGE_DRIFT", nil
	}
	return "", nil
}

func positive(v decimal) decimal {
	if v.Sign() < 0 {
		return decimal{}
	}
	return v
}
