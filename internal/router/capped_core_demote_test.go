package router

import (
	"bytes"
	"errors"
	"os"
	"testing"
	"time"

	"gelt/internal/lifecycle"
)

func cappedPolicy(t *testing.T) []byte {
	t.Helper()
	p, err := os.ReadFile("../../cmd/gelt-lifecycle/policy.simulated.json")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Rename only the lead in the synthetic oracle. The second sleeve still
// exercises the ordinary dispatcher on the same inventory.
func cappedInputs(t *testing.T, id string, day int, lead shock) ([]byte, []byte, time.Time, []byte) {
	t.Helper()
	f, e, at := oracleBar(t, day, []shock{lead, {}}, []int{1, 0})
	rename := func(raw []byte) []byte {
		return bytes.ReplaceAll(raw, []byte(`"a"`), []byte(`"`+id+`"`))
	}
	return rename(f), rename(e), at, rename(oracleBook(t, 2, 3))
}

func TestCappedCoreNativeOneBarExits(t *testing.T) {
	p := cappedPolicy(t)
	for _, id := range []string{"lowvol-capped-core", "barbell500-lowvol-capped-core-fixed", cappedLead} {
		t.Run(id, func(t *testing.T) {
			dir := t.TempDir()
			f, e, at, _ := cappedInputs(t, id, 0, shock{})
			if n, err := lifecycle.Run(dir, p, f, e, at); err != nil || n != 2 {
				t.Fatal(n, err)
			}
			for _, event := range []shock{
				{Reason: "CUSUM", Days: 10, Return: "-0.0175"},
				{Reason: "FAST_BREAK", Days: 5, Return: "0.037"},
				{Reason: "FAST_BREAK", Days: 5, Return: "-0.037"},
				{Reason: "DRAWDOWN_BREACH", Drawdown: "0.25000000000000000001"},
				{Reason: "SLIPPAGE_DRIFT", Slip: "15.00000000000000000001"},
			} {
				f, e, at, pos := cappedInputs(t, id, 1, event)
				plan, err := Simulate(dir, p, f, e, at, pos)
				if err != nil {
					t.Fatal(event, err)
				}
				s, b := plan.Sleeves[id], plan.Sleeves["b"]
				if s.Action != "FLATTEN_TO_ZERO" || s.Reason != event.Reason || s.ReceiptKey == "" ||
					s.Route != ShadowOnly || !s.Halt || !s.Weight.IsZero() || len(s.Positions) != 0 ||
					s.Flattened["BTC"].String() != "0.000000001" || s.CleanBars != 0 {
					t.Fatal(event, s)
				}
				if !plan.Locked || plan.Floor.String() != "0.000207247" || b.Action != "HOLD" ||
					b.Positions["BTC"].String() != "0.000000002" || plan.Inventory["BTC"].Sub(b.Positions["BTC"]) != plan.Floor {
					t.Fatal("sibling or floor touched", plan)
				}
			}
		})
	}
}

func TestCappedCoreReplayCannotSkipOutstandingExit(t *testing.T) {
	dir := t.TempDir()
	p := cappedPolicy(t)
	var cache lifecycle.ReplayHistory
	var key string
	for day := 0; day <= 24; day++ {
		x := shock{Days: 5 + day, Return: "0"}
		if day == 1 {
			x.Slip = "16"
		}
		f, e, at, pos := cappedInputs(t, cappedLead, day, x)
		path := dir
		if day == 0 {
			path = ""
		}
		plan, err := SimulateWithHistory(&cache, path, p, f, e, at, pos)
		if err != nil {
			t.Fatal(day, err)
		}
		s := plan.Sleeves[cappedLead]
		if day == 1 {
			key = s.ReceiptKey
		}
		if day > 0 && (key == "" || s.ReceiptKey != key || s.Action != "FLATTEN_TO_ZERO" ||
			s.Reason != "SLIPPAGE_DRIFT" || len(s.Positions) != 0) {
			t.Fatal("residual position escaped", day, s)
		}
		if n, err := cache.Run(dir, p, f, e, at); err != nil || n != 2 {
			t.Fatal(day, n, err)
		}
	}
}

func TestCappedCoreFailClosed(t *testing.T) {
	p := cappedPolicy(t)
	f, e, at, pos := cappedInputs(t, cappedLead, 0, shock{Slip: "16"})
	short := bytes.ReplaceAll(pos, []byte("0.000207250"), []byte("0.0002072499999999999999"))
	if plan, err := Simulate("", p, f, e, at, short); err == nil || plan.Inventory != nil || plan.Sleeves != nil {
		t.Fatal("reserved balance spent", plan, err)
	}
	f, e, at, pos = cappedInputs(t, cappedLead, 0, shock{Target: "live_allocated"})
	if plan, err := Simulate("", p, f, e, at, pos); !errors.Is(err, lifecycle.ErrTier3) || plan.Sleeves != nil {
		t.Fatal("live target", plan, err)
	}
	f, e, at, pos = cappedInputs(t, cappedLead, 0, shock{})
	unlocked := bytes.ReplaceAll(p, []byte("true"), []byte("false"))
	if plan, err := Simulate("", unlocked, f, e, at, pos); !errors.Is(err, lifecycle.ErrTier3) || plan.Sleeves != nil {
		t.Fatal("unlocked policy", plan, err)
	}
	plan, err := Simulate("", p, f, e, at, pos)
	if err != nil || plan.Sleeves[cappedLead].Action != "HOLD" || plan.Sleeves["b"].Action != "PROMOTE" {
		t.Fatal("missing detector evidence or unrelated routing", plan, err)
	}
}

func TestCappedCoreRetryRechecksTenBPS(t *testing.T) {
	dir := t.TempDir()
	p := bytes.ReplaceAll(cappedPolicy(t), []byte(`"max_slippage_drift_bps": "10"`), []byte(`"max_slippage_drift_bps": "15"`))
	f, e, at, _ := cappedInputs(t, cappedLead, 0, shock{Days: 5, Return: "0"})
	if n, err := lifecycle.Run(dir, p, f, e, at); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	for _, tc := range []struct{ slip, want string }{
		{"15", "HOLD"}, {"15.00000000000000000001", "FLATTEN_TO_ZERO"},
	} {
		f, e, at, pos := cappedInputs(t, cappedLead, 0, shock{Days: 5, Return: "0", Slip: tc.slip})
		plan, err := Simulate(dir, p, f, e, at, pos)
		if err != nil || plan.Sleeves[cappedLead].Action != tc.want {
			t.Fatal(tc, plan, err)
		}
	}
}

func TestCappedCoreCooldownCompletion(t *testing.T) {
	p := cappedPolicy(t)
	dir := t.TempDir()
	for day, want := range []string{"PAPER_ELIGIBLE", "FLATTEN_TO_ZERO", "COOLDOWN", "PAPER_ELIGIBLE"} {
		x := shock{Days: 5 + day, Return: "0", Slip: "15"}
		if day == 1 {
			x.Slip = "16"
		}
		f, e, at, _ := cappedInputs(t, cappedLead, day, x)
		if day == 3 {
			// Burn-in is a separate next-stage gate. This completed bar
			// supplies no new forward days on either observation.
			e = bytes.ReplaceAll(e, []byte(`"shadow_forward_days":14`), []byte(`"shadow_forward_days":0`))
		}
		pos := bytes.ReplaceAll(oracleBook(t, 2, 2), []byte(`"a"`), []byte(`"`+cappedLead+`"`))
		path := dir
		if day == 0 {
			path = ""
		}
		plan, err := Simulate(path, p, f, e, at, pos)
		s := plan.Sleeves[cappedLead]
		if err != nil || s.Action != want || s.CleanBars != max(0, day-1) ||
			!s.Halt || s.Route != ShadowOnly || !s.Weight.IsZero() {
			t.Fatal(day, want, s, err)
		}
		if n, err := lifecycle.Run(dir, p, f, e, at); err != nil || n != 2 {
			t.Fatal(day, n, err)
		}
		if day >= 2 {
			retry, err := Simulate(dir, p, f, e, at, pos)
			got := retry.Sleeves[cappedLead]
			if err != nil || got.Action != s.Action || got.CleanBars != s.CleanBars || got.ReceiptKey != s.ReceiptKey {
				t.Fatal("retry changed recovery", day, s, got, err)
			}
		}
	}
}
