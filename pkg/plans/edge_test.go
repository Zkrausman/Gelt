package plans

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEdgePlanYAML(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"syntax", "strategies: [", "failed to parse plan YAML"},
		{"weight type", "strategies: [{name: example, weight: heavy}]", "failed to parse plan YAML"},
		{"unknown strategy", "plan_name: Example\nstrategies: [{name: MissingFixture, weight: 1}]", `strategy "MissingFixture" not found in catalog`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "plan.yaml")
			if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			if p, err := LoadPlanFromYAML(path); p != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("plan=%v err=%v, want rejection containing %q", p, err, tc.want)
			}
		})
	}
}

func TestEdgeRegistryReplacement(t *testing.T) {
	r := NewPlanRegistry()
	r.Register(NewBasePlan("A", "original", nil))
	r.Register(NewBasePlan("B", "other", nil))
	replacement := NewBasePlan("A", "replacement", nil)
	r.Register(replacement)
	if p, err := r.Active(); err != nil || p != replacement {
		t.Fatalf("active=%v err=%v, want replacement", p, err)
	}
	if got := len(r.List()); got != 2 {
		t.Fatalf("registered %d plans, want 2", got)
	}
}

func TestEdgeLegacyPromotion(t *testing.T) {
	for _, tc := range []struct {
		name      string
		auto      bool
		positions int
		rejection string
	}{
		{"alert flat", false, 0, ""},
		{"alert occupied", false, 1, "1 active positions exist"},
		{"automatic flat", true, 0, "automatic plan promotion is unavailable"},
		{"automatic occupied", true, 1, "1 active positions exist"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewPlanRegistry()
			initial := NewBasePlan("initial", "", nil)
			r.Register(initial)
			r.Register(NewBasePlan("candidate", "", nil))
			err := NewPlanHotSwapper(r, tc.auto).ProposePromotion(t.Context(), "candidate", tc.positions)
			if tc.rejection == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.rejection) {
				t.Fatalf("got %v, want %q", err, tc.rejection)
			}
			if p, err := r.Active(); err != nil || p != initial {
				t.Fatalf("active=%v err=%v, want initial", p, err)
			}
		})
	}
}
