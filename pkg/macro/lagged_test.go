package macro_test

import (
	"strings"
	"testing"
	"time"

	"gelt/pkg/macro"
)

func TestLaggedReleaseFence(t *testing.T) {
	for format, input := range map[string]string{
		"csv":  "series_id,obs_date,known_at_utc,value\nVIX,2026-12-10,2026-12-12T15:00Z,20\n",
		"json": `[{"series_id":"VIX","obs_date":"2026-12-10","known_at_utc":"2026-12-12T15:00Z","value":20}]`,
	} {
		t.Run(format, func(t *testing.T) {
			l, err := macro.LoadLagged(strings.NewReader(input), format, "VIX", 72*time.Hour, 20)
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				at   string
				want macro.MacroState
			}{
				{"2026-12-11T00:00:00Z", macro.UnknownMacro},
				{"2026-12-12T14:59:59Z", macro.UnknownMacro},
				{"2026-12-12T15:00:00Z", macro.MacroStress},
				{"2026-12-13T00:00:00Z", macro.MacroStress},
				{"2026-12-13T00:00:01Z", macro.UnknownMacro},
			} {
				at, err := time.Parse(time.RFC3339, tc.at)
				if err != nil {
					t.Fatal(err)
				}
				obs, state := l.AsOf(at)
				if state != tc.want || (state == macro.UnknownMacro && obs != (macro.Observation{})) || (state == macro.MacroStress && obs.Value != 20) {
					t.Fatalf("%s: %+v %s", at, obs, state)
				}
			}
		})
	}
}

func TestLaggedRevisions(t *testing.T) {
	input := `series_id,obs_date,known_at_utc,value
VIX,2026-12-10,2026-12-12T15:00Z,30
VIX,2026-12-09,2026-12-12T16:00:00Z,5
VIX,2026-12-10,2026-12-10T15:00:00Z,15
OTHER,2026-12-11,2026-12-11T15:00:00Z,40`
	l, err := macro.LoadLagged(strings.NewReader(input), "csv", "VIX", 96*time.Hour, 20)
	if err != nil {
		t.Fatal(err)
	}
	for day, want := range map[int]float64{11: 15, 13: 30} {
		obs, _ := l.AsOf(time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC))
		if obs.Value != want {
			t.Fatalf("day %d: %+v", day, obs)
		}
	}
}

func TestInvalidLaggedRows(t *testing.T) {
	for _, input := range []string{"VIX,2026-12-10,2026-12-12T15:00Z,NaN", "VIX,2026-12-10,,10", "VIX,2026-12-10"} {
		if _, err := macro.LoadLagged(strings.NewReader("series_id,obs_date,known_at_utc,value\n"+input), "csv", "VIX", time.Hour, 20); err == nil {
			t.Fatal(input)
		}
	}
}
