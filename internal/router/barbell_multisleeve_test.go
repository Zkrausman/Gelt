package router

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

func multiFixture() multiInput {
	return multiInput{multiSchema, true, ShadowOnly, cappedLead, "shadow_active",
		[]benchInput{{orthogonalBench, "QUALIFIED", "0.34999999999999999999", "shadow_active"}}, []multiBar{}}
}

func encodeMulti(t *testing.T, in multiInput) []byte {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func replayMulti(t *testing.T, in multiInput) MultiSleeveReport {
	t.Helper()
	raw := encodeMulti(t, in)
	r, err := RouteMultiSleeve(raw)
	if err != nil || !r.Locked || r.Route != ShadowOnly || r.Floor != "0.000207247" ||
		r.Reserve != "50.00" || r.Halt != "425.00" || r.Lead != cappedLead || len(r.Bars) != len(in.Bars) {
		t.Fatal(r, err)
	}
	for i, c := range append([]multiClose{r.Opening}, r.Bars...) {
		bar := multiBar{ETF: "100", BTC: "75000"}
		if i > 0 {
			bar = in.Bars[i-1]
		}
		parse := money.MustParse
		cash := parse(c.Cash)
		btc := parse(c.LeadBTC).Add(parse(c.BenchBTC))
		equity := cash.Add(btc.Mul(parse(bar.BTC))).Add(parse(c.ETFUnits).Mul(parse(bar.ETF)))
		if cash.Cmp(money.Int(50)) < 0 || parse(c.Inventory) != btc.Add(parse(OwnerBTCFloor)) || parse(c.Equity) != equity {
			t.Fatalf("bar %d cash or ownership mismatch %+v", i, c)
		}
	}
	return r
}

func TestMultiAllocation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ status, corr, stage, decision string }{
		{"", "", "", "ABSENT"},
		{"QUALIFIED", "0.34999999999999999999", "shadow_active", "ADMITTED"},
		{"QUALIFIED", "0.3", "qualified", "ADMITTED"},
		{"NOT_QUALIFIED", "0.3", "qualified", "NOT_QUALIFIED"},
		{"QUALIFIED", "0.35", "qualified", "CORRELATION_REJECTED"},
		{"QUALIFIED", "0.3", "proposed", "INACTIVE"},
		{"QUALIFIED", "0.3", "compiled", "INACTIVE"},
		{"QUALIFIED", "0.3", "paused", "INACTIVE"},
		{"QUALIFIED", "0.3", "retired", "INACTIVE"},
		{"QUALIFIED", "-1", "paper_allocated", "ADMITTED"},
		{"QUALIFIED", "0.35", "shadow_active", "CORRELATION_REJECTED"},
		{"QUALIFIED", "0.35000000000000000001", "shadow_active", "CORRELATION_REJECTED"},
		{"QUALIFIED", "1", "shadow_active", "CORRELATION_REJECTED"},
		{"NOT_QUALIFIED", "-0.6", "shadow_active", "NOT_QUALIFIED"},
		{"QUALIFIED", "0", "demoted", "DEMOTED"},
	} {
		in := multiFixture()
		if tc.status == "" {
			in.Benches = []benchInput{}
		} else {
			in.Benches[0] = benchInput{orthogonalBench, tc.status, tc.corr, tc.stage}
		}
		r := replayMulti(t, in)
		c := r.Opening
		if r.BenchDecision != tc.decision || c.Cash != "50" || c.Equity != "500" || c.Halted || len(c.Exits) != 0 {
			t.Fatal(tc, r)
		}
		want := multiAllocation{"225.00", "225.00", "0.00"}
		if tc.decision == "ADMITTED" {
			want = multiAllocation{"150.00", "150.00", "150.00"}
		}
		if c.Allocations != want {
			t.Fatal(tc, c)
		}
		etf := money.MustParse(c.ETFUnits).Mul(money.Int(100))
		lead := money.MustParse(c.LeadBTC).Mul(money.Int(75000))
		bench := money.MustParse(c.BenchBTC).Mul(money.Int(75000))
		if etf.Fixed(2) != want.ETF || lead.Fixed(2) != want.Crypto || bench.Fixed(2) != want.Bench ||
			etf.Add(lead).Add(bench) != money.Int(450) || etf.Cmp(money.Int(100)) < 0 ||
			lead.Cmp(money.Int(150)) < 0 || !bench.IsZero() && bench.Cmp(money.Int(150)) < 0 {
			t.Fatal(tc, c)
		}
	}
}

func TestMultiIsolatedExits(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"ALPHA_DECAY", "FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT"} {
		for _, victim := range []string{leadBarbell, orthogonalBench} {
			in := multiFixture()
			trigger := multiBar{ETF: "110", BTC: "76000"}
			if victim == leadBarbell {
				trigger.LeadReason = reason
			} else {
				trigger.BenchReason = reason
			}
			in.Bars = []multiBar{trigger, trigger, {ETF: "120", BTC: "90000"}}
			r := replayMulti(t, in)
			first := r.Bars[0]
			if !slices.Equal(first.Exits, []multiExit{{victim, "FLATTEN_TO_ZERO", reason}}) ||
				len(r.Bars[1].Exits)+len(r.Bars[2].Exits) != 0 {
				t.Fatal(r)
			}
			for _, c := range r.Bars {
				if c.Halted || c.Inventory != "0.002207247" || len(c.Dust) != 0 {
					t.Fatal(c)
				}
				if victim == leadBarbell {
					if c.Cash != "367" || c.ETFUnits != "0" || c.LeadBTC != "0" || c.BenchBTC != r.Opening.BenchBTC ||
						c.Allocations != (multiAllocation{"0.00", "0.00", "150.00"}) {
						t.Fatal(c)
					}
				} else if c.Cash != "202" || c.BenchBTC != "0" || c.LeadBTC != r.Opening.LeadBTC ||
					c.ETFUnits != r.Opening.ETFUnits || c.Allocations != (multiAllocation{"150.00", "150.00", "0.00"}) {
					t.Fatal(c)
				}
			}
		}
	}
}

func TestMultiLatch(t *testing.T) {
	t.Parallel()
	in := multiFixture()
	in.Bars = []multiBar{
		{ETF: "100", BTC: "56250.00025"},
		{ETF: "100", BTC: "56250", BenchReason: "ALPHA_DECAY"},
		{ETF: "300", BTC: "100000"},
	}
	r := replayMulti(t, in)
	a, b, c := r.Bars[0], r.Bars[1], r.Bars[2]
	if a.Equity != "425.000001" || a.Halted || len(a.Exits) != 0 || a.Allocations != r.Opening.Allocations ||
		!slices.Equal(b.Exits, []multiExit{{leadBarbell, "FLATTEN_TO_ZERO", "ACCOUNT_BREAKER"},
			{orthogonalBench, "FLATTEN_TO_ZERO", "ACCOUNT_BREAKER"}}) || len(c.Exits) != 0 {
		t.Fatal(r)
	}
	for _, close := range r.Bars[1:] {
		if !close.Halted || close.Cash != "425" || close.Equity != "425" || close.Inventory != OwnerBTCFloor ||
			close.ETFUnits != "0" || close.LeadBTC != "0" || close.BenchBTC != "0" ||
			close.Allocations != (multiAllocation{"0.00", "0.00", "0.00"}) {
			t.Fatal(close)
		}
	}
	in.Benches = []benchInput{}
	in.Bars = []multiBar{{ETF: "100", BTC: "49999"}}
	x := replayMulti(t, in).Bars[0]
	if !x.Halted || x.Cash != "424.997" || x.Inventory != OwnerBTCFloor || len(x.Exits) != 1 {
		t.Fatal(x)
	}
}

func TestMultiDust(t *testing.T) {
	t.Parallel()
	in := multiFixture()
	in.Bars = []multiBar{{ETF: "300", BTC: "5000", BenchReason: "FAST_BREAK"},
		{ETF: "300", BTC: "4999.999", LeadReason: "ALPHA_DECAY"}}
	r := replayMulti(t, in)
	a, b := r.Bars[0], r.Bars[1]
	if len(a.Dust) != 0 || a.Cash != "60" || a.LeadBTC != "0.002" || a.BenchBTC != "0" ||
		!slices.Equal(b.Dust, []string{leadCrypto}) || b.Inventory != OwnerBTCFloor || b.Cash != "519.999998" || b.Halted {
		t.Fatal(r)
	}
	in.Bars = []multiBar{{ETF: "0.01", BTC: "1"}}
	c := replayMulti(t, in).Bars[0]
	if !c.Halted || !slices.Equal(c.Dust, []string{leadETF, leadCrypto, orthogonalBench}) ||
		c.Inventory != OwnerBTCFloor || c.Cash != "50.019" || len(c.Exits) != 2 {
		t.Fatal(c)
	}
}

func TestMultiRefusals(t *testing.T) {
	t.Parallel()
	in := multiFixture()
	in.Bars = []multiBar{{ETF: "100", BTC: "75000"}, {ETF: "101", BTC: "90000", LeadReason: "FAST_BREAK"}}
	raw := string(encodeMulti(t, in))
	check := func(input string, tier3 bool) {
		t.Helper()
		r, err := RouteMultiSleeve([]byte(input))
		if err == nil || tier3 && !errors.Is(err, lifecycle.ErrTier3) || !r.Locked || r.Route != ShadowOnly ||
			r.Floor != OwnerBTCFloor || r.Bars != nil || r.Opening.Cash != "" {
			t.Fatal(input, r, err)
		}
	}
	for _, edit := range [][2]string{
		{"QUALIFIED", ""}, {"QUALIFIED", "qualified"}, {"QUALIFIED", "UNVERIFIED"},
		{`"qualification_status":"QUALIFIED",`, ""}, {"orthogonal_bench", cappedLead}, {cappedLead, "lead"},
		{"shadow_active", "demoted"}, {`"stage":"shadow_active"`, `"stage":"unknown"`},
		{"ROUTE_SHADOW_ONLY", "ROUTE_PAPER"}, {"lead_stage", "Lead_Stage"}, {"FAST_BREAK", "halt"},
		{`"btc_usd":"90000"`, `"btc_usd":"90000","btc_usd":"1"`}, {`"101"`, "null"},
		{`"101"`, `101`}, {"101", "0"}, {"90000", "-1"}, {"101", "1e2"}, {"101", "101.00"},
		{"0.34999999999999999999", "1.01"}, {"0.34999999999999999999", "-1.01"},
		{"0.34999999999999999999", "-0"}, {"0.34999999999999999999", "1/4"},
		{`"lead":`, `"cash":1000,"lead":`},
	} {
		changed := strings.Replace(raw, edit[0], edit[1], 1)
		if changed == raw {
			t.Fatal(edit)
		}
		check(changed, false)
	}
	check(raw+"{}", false)
	check(strings.Replace(raw, "true", "false", 1), true)
	check(strings.ReplaceAll(raw, "shadow_active", "live_allocated"), true)
	check(strings.Replace(raw, `"stage":"shadow_active"`, `"stage":"live_allocated"`, 1), true)
	in.Benches = append(in.Benches, in.Benches[0])
	check(string(encodeMulti(t, in)), true)
	in.Benches = []benchInput{}
	in.Bars[1].BenchReason = "FAST_BREAK"
	check(string(encodeMulti(t, in)), false)
	check(string(bytes.Repeat([]byte(" "), MultiSleeveLimit+1)), false)
}

func TestMultiExecutionIsolation(t *testing.T) {
	wide := &lifecycle.ExecutionObservation{WideSpreadDeferred: true}
	low := &lifecycle.ExecutionObservation{Intended: "150", Unfinished: "30.0000000000000000001", Completion: "8000.00"}
	ok := &lifecycle.ExecutionObservation{Intended: "150", Unfinished: "30", Completion: "8000"}
	in := multiFixture()
	in.Bars = []multiBar{
		{ETF: "100", BTC: "75000", LeadExecution: wide},
		{ETF: "100", BTC: "75000", LeadExecution: low, BenchExecution: wide},
		{ETF: "100", BTC: "75000", LeadExecution: ok, BenchExecution: ok},
		{ETF: "100", BTC: "75000", LeadExecution: ok, BenchExecution: wide},
		{ETF: "100", BTC: "75000", BenchExecution: wide},
	}
	r := replayMulti(t, in)
	first := r.Bars[1]
	if len(r.Bars[0].Exits) != 0 || first.LeadExecution.Reason != lifecycle.ExecutionStarvation ||
		!slices.Equal(first.Exits, []multiExit{{leadBarbell, "FLATTEN_TO_ZERO", lifecycle.ExecutionStarvation}}) ||
		first.LeadBTC != "0" || first.ETFUnits != "0" || first.BenchBTC != r.Opening.BenchBTC ||
		first.Cash != "350" || first.Inventory != "0.002207247" {
		t.Fatal(r)
	}
	if r.Bars[2].LeadExecution.Reason != "COOLDOWN" || r.Bars[3].LeadExecution.Reason != "COOLDOWN_COMPLETE" ||
		r.Bars[3].LeadBTC != "0" || len(r.Bars[3].Exits) > 0 || r.Bars[4].Inventory != OwnerBTCFloor ||
		!slices.Equal(r.Bars[4].Exits, []multiExit{{orthogonalBench, "FLATTEN_TO_ZERO", lifecycle.ExecutionStarvation}}) {
		t.Fatal(r)
	}
}

func TestMultiExecutionSafetyPriority(t *testing.T) {
	wide := &lifecycle.ExecutionObservation{WideSpreadDeferred: true}
	for _, tc := range []struct{ price, reason, want string }{
		{"75000", "FAST_BREAK", "FAST_BREAK"},
		{"75000", "SLIPPAGE_DRIFT", "SLIPPAGE_DRIFT"},
		{"56250", "DRAWDOWN_BREACH", "ACCOUNT_BREAKER"},
	} {
		in := multiFixture()
		in.Bars = []multiBar{
			{ETF: "100", BTC: "75000", LeadExecution: wide, BenchExecution: wide},
			{ETF: "100", BTC: tc.price, LeadReason: tc.reason, LeadExecution: wide, BenchExecution: wide},
		}
		c := replayMulti(t, in).Bars[1]
		if len(c.Exits) != 2 || c.Exits[0].Reason != tc.want || c.LeadExecution.Reason != tc.want || c.Inventory != OwnerBTCFloor ||
			c.Halted != (tc.want == "ACCOUNT_BREAKER") || c.Halted && (c.Cash != "425" || c.Exits[1].Reason != tc.want) {
			t.Fatal(c)
		}
	}
}

func TestMultiExecutionRefusal(t *testing.T) {
	in := multiFixture()
	in.Benches = []benchInput{}
	for _, bar := range []multiBar{
		{LeadReason: lifecycle.ExecutionStarvation},
		{BenchExecution: &lifecycle.ExecutionObservation{WideSpreadDeferred: true}},
		{LeadExecution: &lifecycle.ExecutionObservation{Intended: "100", Unfinished: "90", Completion: "10000"}},
	} {
		bar.ETF, bar.BTC = "100", "75000"
		in.Bars = []multiBar{{ETF: "100", BTC: "75000"}, bar}
		if report, err := RouteMultiSleeve(encodeMulti(t, in)); err == nil || report.Bars != nil || !report.Locked {
			t.Fatal(report, err)
		}
	}
}
