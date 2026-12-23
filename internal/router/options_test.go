package router

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

func TestOptionsLocked(t *testing.T) {
	for _, v := range []string{"2499.999999999999999999", "2500.00", "5000"} {
		equity := money.MustParse(v)
		err := optionGate("live_allocated", equity)
		if !errors.Is(err, lifecycle.ErrTier3) || errors.Is(err, ErrOptionsCapital) != (equity.Cmp(money.Int(2500)) < 0) || optionGate("shadow_active", equity) != nil || optionGate("paper_allocated", equity) == nil {
			t.Fatal(v, err)
		}
	}
}

const optionFixture = `{"inventory":{"BTC":"0.000207247"},"sleeves":{"a":{"rule_digest":"one","units":{},"options":{"cash_usd":"%s","entry_spot":"100","fee_per_leg_contract":"0.65","contracts":1,"close_dte":2,"frames":[{"at":"2026-01-05T00:00:00Z","long":{"occ":"ABC260109C00100000","bid":"2","ask":"3","available":1}}]}}}}`

func TestOptionSleeve(t *testing.T) {
	sim := simulation()
	at := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	sim.Snapshot.Generated = at
	delete(sim.Latest, "b")
	delete(sim.Snapshot.Stages, "b")
	sim.Snapshot.Allocations = nil
	sim.Snapshot.Cash = money.Int(1)
	r := sim.Latest["a"]
	r.At = at
	r.From = "shadow_active"
	r.Reason = "HOLD"
	for _, stage := range []string{"live_allocated", "shadow_active", "paper_allocated", "demoted"} {
		r.To = stage
		sim.Latest["a"] = r
		sim.Snapshot.Stages["a"] = stage
		// The unprofiled account stays at its 1000 USD reference even when
		// the isolated shadow sleeve marks at or above 2500 USD.
		for _, cash := range []string{"500", "2600.65", "3000"} {
			p, err := execute(sim, fmt.Appendf(nil, optionFixture, cash))
			if stage != "shadow_active" {
				if err == nil || p.Sleeves != nil || stage == "live_allocated" && (!errors.Is(err, lifecycle.ErrTier3) || !errors.Is(err, ErrOptionsCapital)) {
					t.Fatal(stage, cash, err)
				}
				continue
			}
			s := p.Sleeves["a"]
			if err != nil || !p.Locked || p.MockPaper != nil || p.Inventory["BTC"].String() != OwnerBTCFloor || s.Route != ShadowOnly || !s.Halt || s.Options == nil || s.Options.Book.Remaining != 1 || s.Options.LiveLock != "OPTIONS_BELOW_UNLOCK" {
				t.Fatal(p, err)
			}
		}
	}
}
