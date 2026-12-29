package barbellpaper

import (
	"context"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const matrixLookup = "https://paper-api.alpaca.markets/v2/orders:by_client_order_id?client_order_id="
const matrixSelector = `{"schema":"gelt.synthetic.recovery_matrix.v1","tier3_locked":true,"mock_lookup_prefix":"` + matrixLookup + `"}`

func TestRecoveryMatrix(t *testing.T) {
	parent := t.TempDir()
	t.Setenv("TMPDIR", parent)
	got, err := VerifyRecoveryMatrix(t.Context(), []byte(matrixSelector))
	if err != nil {
		t.Fatal(err)
	}
	want := []recoveryClose{
		{"mixed", 2, 1, "275.00", "500.00", "0.00", "0.000207247", "0.000207247"},
		{"expired_buy", 1, 0, "275.00", "500.00", "0.00", "0.000207247", "0.000207247"},
		{"rejected_buy", 1, 0, "275.00", "500.00", "0.00", "0.000207247", "0.000207247"},
		{"canceled_buy", 1, 1, "266.00", "499.9775", "0.0225", "0.000297022", "0.000297022"},
		{"fund_btc", 1, 1, "275.00", "500.00", "0.00", "0.002457247", "0.002457247"},
		{"expired_sell", 1, 0, "275.00", "500.00", "0.00", "0.002457247", "0.002457247"},
		{"rejected_sell", 1, 0, "275.00", "500.00", "0.00", "0.002457247", "0.002457247"},
		{"canceled_sell", 1, 1, "490.46", "499.46", "0.54", "0.000297247", "0.000297247"},
	}
	refusals := []string{"stale_history", "corrupt_digest", "truncated_history", "torn_fill",
		"wrong_broker", "short_total", "short_available", "cash_mismatch"}
	if !got.Locked || got.Route != "ROUTE_SHADOW_ONLY" || got.Qualification != "NOT_QUALIFIED" ||
		got.Floor != "0.000207247" || got.Drift != "0.00" || got.DustDeferred != 2 ||
		!slices.Equal(got.Cycles, want) || !slices.Equal(got.Refused, refusals) {
		t.Fatalf("unexpected recovery evidence: %+v", got)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatal("leaked journal", entries, err)
	}
}

func TestRecoveryMatrixFailsWithoutProof(t *testing.T) {
	parent := t.TempDir()
	t.Setenv("TMPDIR", parent)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := VerifyRecoveryMatrix(ctx, []byte(matrixSelector)); err == nil || !reflect.DeepEqual(r, RecoveryReport{}) {
		t.Fatal("canceled matrix provided evidence", r, err)
	}
	for _, damage := range []func(*matrixCase){
		func(c *matrixCase) { c.cash = "99755.000000000000000001" },
		func(c *matrixCase) { c.orders[1].status = "new" },
		func(c *matrixCase) { c.orders[0].qty = "0.9" },
		func(c *matrixCase) { c.units = "0.000000001" },
		func(c *matrixCase) { c.fees = "0.01" },
	} {
		cases := matrixTracks()[0]
		damage(&cases[0])
		var report RecoveryReport
		if err := report.track(t.Context(), matrixLookup, cases); err == nil || len(report.Cycles) != 0 {
			t.Fatal("accepted inconsistent first cycle", cases[0], report, err)
		}
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatal("failed run leaked journal", entries, err)
	}
}

func TestRecoveryMatrixSelector(t *testing.T) {
	for _, raw := range []string{
		"", matrixSelector + "{}", matrixSelector + strings.Repeat(" ", 4096),
		strings.Replace(matrixSelector, "true", "false", 1),
		strings.Replace(matrixSelector, ".v1", ".v2", 1),
		strings.Replace(matrixSelector, "{", `{"tier3_locked":true,`, 1),
		strings.Replace(matrixSelector, "{", `{"mock_submit":"private",`, 1),
		strings.Replace(matrixSelector, "paper-api.alpaca.markets", "fixture.invalid", 1),
		strings.Replace(matrixSelector, "client_order_id=", "id=", 1),
		strings.Replace(matrixSelector, matrixLookup, "https://paper-api.alpaca.markets/v2/orders", 1),
	} {
		if r, err := VerifyRecoveryMatrix(t.Context(), []byte(raw)); err == nil || !reflect.DeepEqual(r, RecoveryReport{}) {
			t.Fatal("accepted unsafe selector", r, err)
		}
	}
}
