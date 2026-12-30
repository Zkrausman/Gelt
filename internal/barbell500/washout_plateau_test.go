//go:build legacy_batches

package barbell500

import (
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestBatch50RosterAndSignal(t *testing.T) {
	t.Parallel()
	want := [...]reboundRule{
		{"btc_5", 20, 8, 5}, {"drop_6_hold_5", 20, 6, 5}, {"drop_10_hold_5", 20, 10, 5},
		{"drop_8_hold_4", 20, 8, 4}, {"drop_8_hold_7", 20, 8, 7},
		{"low15_drop_8_hold_5", 15, 8, 5}, {"low25_drop_8_hold_5", 25, 8, 5},
	}
	if reboundGrid != want {
		t.Fatal(reboundGrid)
	}
	for _, r := range want {
		c := washoutFixture(t)
		rows := c.rows["BTC/USD"]
		threshold := money.Int(100 - r.Drop)
		rows[55].close = threshold.Add(money.MustParse("0.000000000000000001"))
		if r.signal(rows, 56) {
			t.Fatal("rounded drop", r)
		}
		rows[55].close = threshold
		rows[55-r.Low-1].close = threshold
		if !r.signal(rows, 56) || r.signal(rows, 55) {
			t.Fatal("wrong low window or warmup", r)
		}
		rows[55-r.Low].close = threshold
		if r.signal(rows, 56) {
			t.Fatal("accepted equal low", r)
		}
		rows[55-r.Low].close = money.Int(100)
		rows[56+r.Hold].open = money.Int(110)
		for stress := int64(1); stress <= 3; stress++ {
			p, err := r.replay(c, washoutFlat(c), stress, nil)
			fee := money.Int(stress).Quo(money.Int(400))
			buy := capUSD.Quo(one.Add(fee))
			sale := buy.Mul(money.MustParse("1.1"))
			final := money.Int(275).Add(sale.Mul(one.Sub(fee)))
			if err != nil || len(p.trades) != 1 || p.trades[0].in != 56 || p.trades[0].out != 56+r.Hold ||
				p.marks[55] != money.Int(500) || p.marks[56] != money.Int(275).Add(buy) ||
				p.run.Final != final || p.run.Fees[1] != buy.Add(sale).Mul(fee) || p.run.Halted {
				t.Fatal(r, stress, p.run, err)
			}
		}
	}
}

func TestBatch50OmitAndResize(t *testing.T) {
	t.Parallel()
	c := washoutFixture(t)
	rows := c.rows["BTC/USD"]
	rows[55].close, rows[56].close = money.Int(90), money.Int(80)
	rows[61].open = money.Int(90)
	rows[100].close, rows[106].open = money.Int(90), money.Int(120)
	flat := washoutFlat(c)
	rule := reboundGrid[0]
	p, err := rule.replay(c, flat, 1, nil)
	if err != nil || len(p.trades) != 2 {
		t.Fatal(p.trades, err)
	}
	cell := reboundCell{Stress: 1, Net: p.run.Final.Sub(money.Int(500)).Quo(money.Int(5))}
	if err := cell.checkControl(c, flat, p); err != nil || len(cell.Omissions) != 2 {
		t.Fatal(err, cell)
	}
	// The second buy has the full budget only when the first loss is removed.
	// A new low inside the skipped window must not supply a replacement.
	first, second := cell.Omissions[0], cell.Omissions[1]
	sale := capUSD.Mul(money.MustParse("1.2")).Mul(money.Int(399)).Quo(money.Int(401))
	if first.Entry != "2023-04-30" || first.Exit != "2023-05-05" ||
		first.Replay != sale.Sub(capUSD).Quo(money.Int(5)) || first.Fixed != second.PnL.Quo(money.Int(5)) ||
		first.Replay.Cmp(first.Fixed) <= 0 || second.Fixed != second.Replay ||
		second.Replay != first.PnL.Quo(money.Int(5)) || *cell.Worst != second.Replay {
		t.Fatal(cell)
	}
	p.marks[57] = one
	if cell.checkControl(c, flat, p) == nil {
		t.Fatal("accepted drift from Batch 36")
	}
}

func TestBatch50RiskAndTrend(t *testing.T) {
	t.Parallel()
	c := washoutFixture(t)
	b := c.rows["BTC/USD"]
	b[55].close, b[90].close = money.Int(90), money.Int(85)
	run := func() reboundPath {
		t.Helper()
		p, err := reboundGrid[0].replay(c, washoutFlat(c), 1, nil)
		if err != nil || len(p.trades) == 0 {
			t.Fatal(err, p.run)
		}
		return p
	}
	b[57].open, b[58].open = money.Int(50), money.Int(80)
	if p := run(); !p.run.Halted || len(p.trades) != 1 || p.trades[0].out != 58 || p.marks[57].Cmp(money.Int(425)) >= 0 {
		t.Fatal("breaker did not latch", p.run)
	}
	b[57].open, b[58].open, b[61].open = money.Int(100), money.Int(100), money.MustParse("67.1")
	if p := run(); p.run.Halted || len(p.trades) != 1 || p.run.Final.Cmp(money.Int(425)) <= 0 {
		t.Fatal("gross minimum", p.run)
	}
	c.rows["ETH/USD"][56].close = money.Int(165)
	if p := run(); p.trades[0].out != 57 {
		t.Fatal("trend resumption", p.trades)
	}
	c = washoutFixture(t)
	c.rows["BTC/USD"][918].close = money.Int(85)
	if p := run(); p.trades[0].out != 920 || p.run.Sides[1] != 2 {
		t.Fatal("terminal sale", p.trades)
	}
}

func TestBatch50LocalDSR(t *testing.T) {
	t.Parallel()
	for input, want := range map[string]string{
		"0": "0.500000000", "1": "0.841344746", "-1.96": "0.024997895", "6": "0.999999999",
		"-6.8": "0.000000000", "7": "1.000000000",
	} {
		if got := reboundCDF(money.MustParse(input)); got != want {
			t.Fatal(input, got, want)
		}
	}
	if reboundMoment([]money.Decimal{one, one}) != nil {
		t.Fatal("constant path")
	}
	m := reboundMoment([]money.Decimal{one, money.Int(-1), one, money.Int(-1)})
	if m == nil || m.sharpe.Sign() != 0 || m.variance != one {
		t.Fatal(m)
	}
	huge := &reboundMoments{money.Int(12), one}
	ms := []*reboundMoments{huge, m, m, nil, m, m, m}
	rows := make([]reboundCell, len(ms))
	reboundDSR(rows, ms, 921)
	if rows[0].Hurdle != "0.042864372409" || *rows[0].DSR != "1.000000000" ||
		*rows[1].DSR != "0.096776360" || rows[3].DSR != nil {
		t.Fatal(rows)
	}
	ms[2] = huge
	reboundDSR(rows, ms, 921)
	if rows[1].Hurdle != rows[3].Hurdle || *rows[1].DSR != "0.000000000" {
		t.Fatal("dispersion", rows)
	}
}

func TestBatch50BoundariesAndCoverage(t *testing.T) {
	t.Parallel()
	e, c := conjunctionFixture()
	tapes := [3]Tape{e, c, c}
	for k, tape := range tapes {
		for _, ts := range []int64{end, end + day} {
			bad := tapes
			bad[k].Sessions = slices.Clone(tape.Sessions)
			bad[k].Sessions[len(tape.Sessions)-1] = ts
			if r, err := reboundScreen(bad, nil); err != errCutoff || r.Rows != nil {
				t.Fatal(k, err)
			}
		}
		bad := tapes
		bad[k].Tier3Locked = false
		if _, err := reboundScreen(bad, nil); err == nil {
			t.Fatal("unlocked", k)
		}
	}
	for _, path := range []string{"/tmp/gelt-trainval-HoldOut", "/tmp/holdout/private", "relative"} {
		if _, err := WashoutPlateauScreen(path, path, path); err != errStage {
			t.Fatal(path, err)
		}
	}
}

func TestBatch50AgreementAndScreen(t *testing.T) {
	t.Parallel()
	r := WashoutPlateauReport{Grid: reboundGrid[:], Width: 6}
	for _, v := range []string{"coinbase", "alpaca"} {
		for k := int64(1); k <= 3; k++ {
			for _, rule := range r.Grid {
				r.Rows = append(r.Rows, reboundCell{Venue: v, Stress: k, Rule: rule.ID, Net: one,
					Full: washoutWindow{Pass: true}, Underwater: washoutWindow{Pass: true}})
			}
		}
	}
	r.Rows[21+7+1].Net = money.Decimal{}
	r.Rows[21+7+1].Delta = money.Int(-1)
	r.Rows[14+2].Net = money.Int(-1)
	r.Rows[3].Trips = 1
	r.Rows[4].Underwater.Pass = false
	r.compareRebounds()
	if r.Plateau || r.Screened != 3 || r.Resilient != 2 || r.Rows[8].Agree || r.Rows[29].DeltaAgree ||
		!r.Rows[0].Agree || !r.Rows[0].DeltaAgree {
		t.Fatal(r.Screened, r.Resilient)
	}
}
