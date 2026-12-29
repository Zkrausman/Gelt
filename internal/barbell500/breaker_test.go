package barbell500

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"gelt/internal/money"
)

func TestInclusiveBreakersAndPermanentHalt(t *testing.T) {
	t.Parallel()
	// The real account starts at 500, so the floor necessarily also trips
	// peak loss. Assert each episode independently and exercise a peak-only
	// trip above the floor, with the adjacent exact decimal on each side.
	for _, tc := range []struct {
		high       int64
		equity     string
		hard, peak bool
	}{
		{500, "425.000001", false, false},
		{500, "425", true, true},
		{500, "424.999999", true, true},
		{600, "510.000001", false, false},
		{600, "510", false, true},
		{600, "509.999999", false, true},
	} {
		a := audit{}
		if err := a.record(start, money.Int(500)); err != nil {
			t.Fatal(err)
		}
		if err := a.record(start+day, money.Int(tc.high)); err != nil {
			t.Fatal(err)
		}
		left, right := book(panel{}, 1), book(panel{}, 1)
		left.mark = money.MustParse(tc.equity).Sub(money.Int(275))
		if err := a.advance(start+2*day, left, right, EnforceBreaker); err != nil {
			t.Fatal(err)
		}
		if a.hard != tc.hard || a.peak != tc.peak || a.Halted != (tc.hard || tc.peak) ||
			(len(a.Hard) == 1) != tc.hard || (len(a.Peak) == 1) != tc.peak {
			t.Fatalf("%+v: %+v", tc, a)
		}
		left.mark = money.Int(400)
		if err := a.advance(start+3*day, left, right, EnforceBreaker); err != nil || a.peak || a.hard || a.Halted != (tc.hard || tc.peak) {
			t.Fatalf("recovery: %+v", a)
		}
	}
}

func TestEnforcedTerminalAndDust(t *testing.T) {
	t.Parallel()
	e, c := synthetic(false), synthetic(true)
	// Leave only the ETH breakout for the penultimate open.
	for _, rows := range e.Bars {
		for _, row := range rows {
			row[0], row[1] = "100", "100"
		}
	}
	for _, rows := range c.Bars {
		for i := range 58 {
			rows[i] = []string{"100", "100"}
		}
	}
	last := len(c.Sessions) - 1
	eth := c.Bars["ETH/USD"]
	if _, err := ReplayWithMode(e, c, Mode(99)); err == nil {
		t.Fatal("unknown mode")
	}
	ordinary, err := Replay(e, c)
	if err != nil {
		t.Fatal(err)
	}
	enforced, err := ReplayWithMode(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	x, err := json.Marshal(ordinary)
	if err != nil {
		t.Fatal(err)
	}
	y, err := json.Marshal(enforced)
	if err != nil || !bytes.Equal(x, y) {
		t.Fatal("no-breach report changed")
	}
	eth[last][0] = "50"
	terminal, err := ReplayWithMode(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range terminal.Runs {
		if !r.Halted || !slices.Equal(r.Hard, []string{"2025-09-10"}) || len(r.Flattened) != 0 || r.Sides != [2]int{0, 2} {
			t.Fatalf("must be flat before terminal mark: %+v", r)
		}
	}
	// Enter one day earlier so the penultimate mark now forces the last
	// available open. No extra fill, price extrapolation or stranded dust.
	eth[last-3][1] = "110"
	eth[last-1][0] = "50"
	eth[last][0] = "120"
	forced, err := ReplayWithMode(e, c, EnforceBreaker)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range forced.Runs {
		if !r.Halted || !slices.Equal(r.Hard, []string{"2025-09-09"}) || r.Flattened["ETH/USD"] != "2025-09-10" || r.Sides != [2]int{0, 2} {
			t.Fatal(r)
		}
	}
	eth[last][0] = "1"
	if r, err := ReplayWithMode(e, c, EnforceBreaker); err == nil || len(r.Runs) != 0 {
		t.Fatal("dust must reject the entire replay")
	}
}
