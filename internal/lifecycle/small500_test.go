package lifecycle

import (
	"gelt/internal/money"
	"os"
	"strings"
	"testing"
)

func TestSmall500Profile(t *testing.T) {
	raw, err := os.ReadFile("../../cmd/gelt-lifecycle/capital.small500.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := parsePolicy(raw)
	if err != nil || p.Capital == nil || *p.Capital != Small500() || p.Capital.ReserveUSD() != money.Int(50) {
		t.Fatal(p, err)
	}
	for _, pair := range [][2]string{{"500.00", "501.00"}, {"0.10", "0.09"}, {"0.90", "1"}, {"425.00", "424.99"}, {"2500.00", "0"}, {"top_k_concentrated", "equal_weight"}, {"true", "false"}, {"sleeves\": 2", "sleeves\": 3"}, {"150.00", "10"}, {"sessions\": 1", "sessions\": 0"}, {"5d\": 2", "5d\": 4"}} {
		if _, err := parsePolicy([]byte(strings.Replace(string(raw), pair[0], pair[1], 1))); err == nil {
			t.Fatal(pair)
		}
	}
	if p.Capital.OptionsLock(money.MustParse("2499.99999999999999")) != "OPTIONS_BELOW_UNLOCK" || p.Capital.OptionsLock(money.Int(2500)) != ErrTier3.Error() || p.Capital.OptionsLock(money.Int(25000)) != ErrTier3.Error() {
		t.Fatal("options unlocked")
	}
}
func TestSmall500RankAndRotate(t *testing.T) {
	c := Small500()
	p := policy{Capital: &c}
	latest := map[string]Receipt{}
	for i, id := range []string{"c", "b", "a", "d"} {
		r := Receipt{To: paper, Metrics: map[string]string{"net_expectancy_bps_2x": "100"}}
		if id == "d" {
			r.Metrics["net_expectancy_bps_2x"] = "100.000000000000000001"
		}
		latest[id] = r
		w, cash, err := allocate(p, latest)
		n := min(i+1, 2)
		if err != nil || len(w) != n || cash.Mul(c.Equity) != money.Int(50) || w[id].IsZero() {
			t.Fatal(w, cash, err)
		}
		for _, v := range w {
			if v.Mul(c.Equity) != money.Int(450/int64(n)) {
				t.Fatal(v)
			}
		}
		if i == 3 && (w["a"].IsZero() || !w["b"].IsZero()) {
			t.Fatal(w)
		}
	}
	for id := range latest {
		latest[id] = Receipt{To: demoted}
	}
	w, cash, err := allocate(p, latest)
	if err != nil || len(w) != 0 || cash != one {
		t.Fatal(w, cash, err)
	}
	latest["a"] = Receipt{To: live}
	if _, _, err = allocate(p, latest); err != ErrTier3 {
		t.Fatal(err)
	}
}
