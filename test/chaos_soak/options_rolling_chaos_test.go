//go:build linux

package chaos_soak

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/internal/options"
)

// The action is an expectation only. The engine receives ordinary quotes,
// including fully tradable pairs on idle days. Amounts are per vertical.
type pair742 struct {
	root, expiry, action   string
	ask, longBid, shortAsk string
	debit, credit          string
}

func offer742(root, expiry, action string) pair742 {
	p := pair742{root, expiry, action, "1.8", "1.5", "1.1", "80", "40"}
	if root == "SPY" {
		p.ask, p.debit = "1.822", "82.2"
	}
	switch action {
	case "hold":
		// A gain on the still-open spread cannot be spent as free cash.
		p.longBid, p.ask, p.credit = "2.4", "2.5", "130"
	case "close":
		// Natural exit is one cent for the entire contract even though
		// the long ask is $4.90 and a midpoint would show a large gain.
		p.longBid, p.ask, p.shortAsk, p.credit = "1.5001", "4.90", "1.5", "0.01"
	}
	return p
}

type day742 struct {
	at    time.Time
	pairs []pair742
}

func (day day742) snapshot(t *testing.T, omit string) options.Snapshot {
	t.Helper()
	var quotes []portfolioQuote
	stamp := day.at.Format(time.RFC3339)
	for _, p := range day.pairs {
		for _, q := range []portfolioQuote{
			{p.root + p.expiry + "C00100000", p.longBid, p.ask, stamp},
			{p.root + p.expiry + "C00105000", "1", p.shortAsk, stamp},
		} {
			if q.Symbol != omit {
				quotes = append(quotes, q)
			}
		}
	}
	data := encode663(t, struct {
		Date   string           `json:"utc_date"`
		Feed   string           `json:"feed"`
		Quotes []portfolioQuote `json:"quotes"`
	}{day.at.Format(time.DateOnly), "indicative", quotes})
	return options.Snapshot{At: day.at, Name: fmt.Sprintf("%x.json", sha256.Sum256(data)), Data: data}
}

func rolling742(records []options.Snapshot, roots []string, closeDTE, cooldown int) (options.RollingPortfolioReplay, error) {
	spots := make(map[string]money.Decimal)
	for _, root := range roots {
		spots[root] = money.Int(101)
	}
	return options.ReplayRollingPortfolio(records, spots, roots, money.Int(5000), money.MustParse("0.65"), closeDTE, cooldown)
}

// Post the planned fills to a cash ledger independently of the returned
// positions. Charge two leg fees on each actual side. Exit reserves are
// still cash until the sale. The mark never supplies an expected price.
func verifyRolling742(t *testing.T, days []day742, closeDTE, cooldown int) []options.Snapshot {
	t.Helper()
	var records []options.Snapshot
	for _, day := range days {
		records = append(records, day.snapshot(t, ""))
	}
	roots := []string{"SPY", "QQQ", "IBIT"}
	result, err := rolling742(records, roots, closeDTE, cooldown)
	check(t, err)
	initial := money.Int(5000)
	if !result.Tier3Locked || result.Route != "ROUTE_SHADOW_ONLY" ||
		result.OptionsLiveUnlockUSD != "2500.00" || result.InitialCash != initial ||
		result.CloseDTE != closeDTE || result.CooldownSessions != cooldown || result.RiskCap != money.Int(250) ||
		len(result.Marks) != len(days) || !slices.Equal(roots, []string{"SPY", "QQQ", "IBIT"}) {
		t.Fatalf("incorrect replay envelope or modified root order: %+v", result)
	}
	cash := initial
	var fees, realized money.Decimal
	cycles := map[string]int{"SPY": 0, "QQQ": 0, "IBIT": 0}
	open := map[string]pair742{}
	side := money.MustParse("1.30")
	round := money.MustParse("2.60")
	for i, day := range days {
		m := result.Marks[i]
		if !m.At.Equal(day.at) || m.Name != records[i].Name {
			t.Fatalf("mark %d detached from input", i)
		}
		var risk, reserve, basis, unrealized, liquidation money.Decimal
		positions := 0
		for _, pair := range day.pairs {
			entry, held := open[pair.root]
			credit := money.MustParse(pair.credit)
			switch pair.action {
			case "idle":
				if held {
					t.Fatalf("invalid schedule: %s went missing at %d", pair.root, i)
				}
				continue
			case "open":
				if held {
					t.Fatalf("invalid schedule: duplicate buy at %d", i)
				}
				entry, open[pair.root] = pair, pair
				cash = cash.Sub(money.MustParse(pair.debit)).Sub(side)
				fees, realized = fees.Add(side), realized.Sub(side)
			case "hold", "close":
				if !held || entry.expiry != pair.expiry {
					t.Fatalf("invalid scheduled position at %d: %+v", i, pair)
				}
			default:
				t.Fatalf("unknown action %q", pair.action)
			}
			debit := money.MustParse(entry.debit)
			stake := debit.Add(round)
			book := options.Book{Long: pair.root + pair.expiry + "C00100000", Short: pair.root + pair.expiry + "C00105000",
				Debit: debit, MaxLoss: debit}
			if pair.action == "close" {
				cash, fees = cash.Add(credit).Sub(side), fees.Add(side)
				realized = realized.Add(credit).Sub(debit).Sub(side)
				cycles[pair.root]++
				delete(open, pair.root)
				book.Cash, book.Equity, book.Fees = credit, credit, round
				book.Realized = credit.Sub(stake)
			} else {
				risk, reserve = risk.Add(stake), reserve.Add(side)
				basis, liquidation = basis.Add(debit), liquidation.Add(credit)
				unrealized = unrealized.Add(credit.Sub(debit))
				book.Remaining, book.Cash, book.Basis, book.Fees = 1, side, debit, side
				book.Equity, book.Unrealized, book.Realized = side.Add(credit), credit.Sub(debit), money.Int(0).Sub(side)
			}
			want := options.PortfolioPosition{Root: pair.root, Allocated: stake, Book: book}
			if positions >= len(m.Positions) || m.Positions[positions] != want {
				t.Fatalf("session %d %s %s: want %+v, got %+v", i, pair.root, pair.action, want, m.Positions)
			}
			positions++
		}
		if len(m.Positions) != positions || m.Cash != cash || m.Basis != basis || m.Fees != fees ||
			m.Realized != realized || m.Unrealized != unrealized || m.OpenRisk != risk || m.ExitReserve != reserve ||
			m.Equity != cash.Add(liquidation) || m.Cash.Add(m.Basis) != initial.Add(m.Realized) ||
			m.Equity != initial.Add(m.Realized).Add(m.Unrealized) || m.Cash.Cmp(m.ExitReserve) < 0 ||
			m.OpenRisk.Cmp(money.Int(250)) > 0 {
			t.Fatalf("mark %d expected cash %s basis %s fees %s realized %s unrealized %s risk %s reserve %s: %+v",
				i, cash, basis, fees, realized, unrealized, risk, reserve, m)
		}
	}
	if len(open) != 0 || !reflect.DeepEqual(result.Cycles, cycles) || cash != initial.Add(realized) {
		t.Fatalf("unsettled book or wrong cycles: %v %v want %v", open, result.Cycles, cycles)
	}
	return records
}

// Each group opens for three observations and then presents an affordable
// replacement on every cooldown day. DTE uses calendar days; cooldown uses
// exchange sessions. The February 17 holiday does not consume a session.
func cooldown742(t *testing.T, cooldown int) []day742 {
	t.Helper()
	calendar, err := etfshadow.Sessions(time.Date(2025, 7, 31, 22, 0, 0, 0, time.UTC))
	check(t, err)
	var days []day742
	for _, session := range calendar {
		if !session.Before(time.Date(2025, 2, 3, 0, 0, 0, 0, time.UTC)) {
			days = append(days, day742{at: session.Truncate(24 * time.Hour).Add(16 * time.Hour)})
		}
	}
	period := 3 + cooldown
	observations := days[:5*period]
	for i := range observations {
		start := i - i%period
		action := "idle"
		switch i % period {
		case 0:
			action = "open"
		case 1:
			action = "hold"
		case 2:
			action = "close"
		default:
			start += period
		}
		// Extend the quote schedule into the last idle interval, without
		// feeding any extra observations to the engine.
		expiry := days[start+2].at.AddDate(0, 0, 14).Format("060102")
		for _, root := range []string{"IBIT", "QQQ", "SPY"} {
			days[i].pairs = append(days[i].pairs, offer742(root, expiry, action))
		}
	}
	return observations
}

func TestRollingCooldown742(t *testing.T) {
	for _, cooldown := range []int{1, 2, 4} {
		t.Run(fmt.Sprintf("idle-%d", cooldown), func(t *testing.T) {
			days := cooldown742(t, cooldown)
			// $82.60 + $82.60 + $84.80 uses the entire risk budget.
			verifyRolling742(t, days, 14, cooldown)
		})
	}
}

func TestRollingMissingLeg742(t *testing.T) {
	t.Parallel()
	// Corrupt a hold after several settled cycles. Recompute the hash
	// and keep the other roots valid, so a decoder failure cannot pass.
	days := cooldown742(t, 1)
	records := verifyRolling742(t, days, 14, 1)
	i := 3*4 + 1
	for _, pair := range days[i].pairs {
		for _, leg := range []string{"C00100000", "C00105000"} {
			symbol := pair.root + pair.expiry + leg
			fault := slices.Clone(records)
			fault[i] = days[i].snapshot(t, symbol)
			if fault[i].Name == records[i].Name {
				t.Fatal("missing leg failed to change the capture", symbol)
			}
			others := slices.DeleteFunc([]string{"IBIT", "QQQ", "SPY"}, func(s string) bool { return s == pair.root })
			// A funded independent pair must survive the same partial
			// chain through the following observation.
			control, err := rolling742(fault[i-1:i+2], others, 14, 1)
			if err != nil || len(control.Marks) != 3 || len(control.Marks[1].Positions) != 2 {
				t.Fatalf("fault is not isolated to %s: %v %+v", symbol, err, control)
			}
			got, err := rolling742(fault, []string{"SPY", "IBIT", "QQQ"}, 14, 1)
			if err == nil || !reflect.DeepEqual(got, options.RollingPortfolioReplay{}) {
				t.Fatalf("missing held %s published partial results: %v %+v", symbol, err, got)
			}
		}
	}
}

// One ten-quadrillionth of a dollar per share beyond the exact budget
// displaces SPY. When QQQ settles, SPY can use the released risk that
// same session. QQQ must then wait for both cooldown and enough capital.
func TestRollingRiskContention742(t *testing.T) {
	var days []day742
	for i, date := range []int{6, 7, 10, 11, 12, 13} {
		day := day742{at: time.Date(2025, 2, date, 16, 0, 0, 0, time.UTC)}
		ibit := offer742("IBIT", "250228", []string{"open", "hold", "hold", "hold", "hold", "close"}[i])
		qqq := offer742("QQQ", "250221", []string{"open", "close", "idle", "idle", "open", "close"}[i])
		spy := offer742("SPY", "250228", []string{"idle", "open", "hold", "hold", "hold", "close"}[i])
		if i <= 1 {
			spy.ask, spy.debit = "1.8220000000000001", "82.20000000000001"
		}
		if i >= 2 {
			qqq.expiry = "250228"
		}
		if i == 2 || i == 4 {
			// Exact fit on both days. Only the first is in cooldown.
			qqq.ask, qqq.debit = "1.7999999999999999", "79.99999999999999"
		}
		day.pairs = []pair742{ibit, qqq, spy}
		days = append(days, day)
	}
	records := verifyRolling742(t, days, 14, 1)
	lex, err := rolling742(records, []string{"IBIT", "QQQ", "SPY"}, 14, 1)
	check(t, err)
	reverse, err := rolling742(records, []string{"SPY", "QQQ", "IBIT"}, 14, 1)
	if err != nil || !reflect.DeepEqual(lex, reverse) {
		t.Fatalf("root order changed risk allocation: %v", err)
	}
}

func TestRollingForcedNaturalExit742(t *testing.T) {
	// Friday entry is 14 DTE. On Wednesday the two-DTE rule must
	// force a one-cent natural exit despite the widened spread. A later
	// bounce cannot change that sale. The last record is deliberately
	// after the exit so final-session liquidation cannot mask a failure.
	var days []day742
	for _, date := range []int{7, 10, 11, 12, 13, 14, 18, 19, 20} {
		action := "hold"
		switch date {
		case 7:
			action = "open"
		case 19:
			action = "close"
		case 20:
			action = "idle"
		}
		day := day742{at: time.Date(2025, 2, date, 16, 0, 0, 0, time.UTC)}
		for _, root := range []string{"IBIT", "QQQ", "SPY"} {
			p := offer742(root, "250221", action)
			if date == 20 {
				p.longBid, p.ask, p.credit = "3.5", "3.6", "240"
			}
			day.pairs = append(day.pairs, p)
		}
		days = append(days, day)
	}
	records := verifyRolling742(t, days, 2, 1)
	// Keep every quote and change only the forbidden threshold.
	got, err := rolling742(records, []string{"IBIT", "SPY", "QQQ"}, 1, 1)
	if err == nil || !reflect.DeepEqual(got, options.RollingPortfolioReplay{}) {
		t.Fatalf("accepted close below 2 DTE: %v %+v", err, got)
	}
}
