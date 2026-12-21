package wiring

import (
	"strings"
	"time"

	"gelt/internal/money"
	"gelt/pkg/notify"
	"gelt/pkg/risk"
	"gelt/pkg/store"
)

var ownerFloor = money.MustParse("0.000207247")

type portfolio struct {
	governor       *risk.Governor
	bars           uint64
	previous, peak money.Decimal
	books          map[string]store.VirtualBook
}

func (p *portfolio) init() error {
	p.books = map[string]store.VirtualBook{}
	one := money.Int(1)
	g, err := risk.NewGovernor(risk.GovernorPolicy{
		MaxGrossExposure: one, MaxAssetWeight: one, MaxClusterWeight: one,
		MaxDailyLossBPS: money.Int(500), MaxRollingDrawdownBPS: money.Int(1500),
		CooldownBars: 2, MaxSnapshotAgeSeconds: 60, OwnerBTCFloor: ownerFloor,
	})
	p.governor = g
	return err
}

// Only the governor sees the additional owner lot. It is marked once using
// BTC's own price and can never become a strategy's balance or sell quantity.
func (p *portfolio) snapshot(steps []store.BarStep, at time.Time, closeBar bool) risk.GovernorSnapshot {
	s := risk.GovernorSnapshot{AsOf: at, Bar: p.bars, Positions: map[string]risk.SpotMark{}}
	for _, step := range steps {
		symbol := step.Bar.Symbol
		book := p.books[symbol]
		price := step.Bar.Open
		if closeBar {
			price = step.Bar.Close
		}
		qty := book.Qty
		if symbol == "BTC/USD" {
			qty = qty.Add(ownerFloor)
		}
		s.Positions[symbol] = risk.SpotMark{Qty: qty, Price: price}
		s.Cash = s.Cash.Add(book.Cash)
		s.Equity = s.Equity.Add(qty.Mul(price)).Add(book.Cash)
	}
	if p.previous.IsZero() {
		p.previous = s.Equity
	}
	if s.Equity.Cmp(p.peak) > 0 {
		p.peak = s.Equity
	}
	s.DayOpenEquity = p.previous
	s.RollingPeakEquity = p.peak
	return s
}

func (r *replay) evaluate(steps []store.BarStep) error {
	p := &r.risk
	p.bars++
	at := steps[0].Bar.Timestamp
	if p.bars == 1 {
		for _, step := range steps {
			p.books[step.Bar.Symbol] = store.VirtualBook{Cash: *step.Initial}
		}
	}
	// Maintain a single chronological governor. A rejected or scaled fill
	// cannot be substituted into the original shadow book.
	for _, step := range steps {
		open := p.snapshot(steps, at, false)
		for _, f := range step.Fills {
			d := p.governor.PreTrade(at, open, risk.SpotProposal{Symbol: step.Bar.Symbol, Side: strings.ToUpper(f.Side), Qty: f.Qty})
			if d.Action != risk.Allow || d.ApprovedQty != f.Qty {
				return r.stop(notify.CircuitBreakerTripped, step.Book.StrategyID, string(d.Action)+" "+strings.Join(d.ReasonCodes, ","))
			}
		}
		p.books[step.Bar.Symbol] = step.Book
	}
	// Bar timestamps are UTC starts. Keep the close strictly before the
	// following open so the governor's time and bar watermarks both advance.
	end := at.Add(24*time.Hour - time.Nanosecond)
	closeMark := p.snapshot(steps, end, true)
	d := p.governor.PostClose(end, closeMark)
	if d.Action != risk.Allow {
		return r.stop(notify.CircuitBreakerTripped, "", string(d.Action)+" "+strings.Join(d.ReasonCodes, ","))
	}
	p.previous = closeMark.Equity
	stress, err := p.governor.EvaluateStress(end, closeMark)
	if err != nil {
		return err
	}
	return r.reports.Encode(struct {
		At     time.Time
		Stress []risk.GovernorStress
	}{end, stress})
}
