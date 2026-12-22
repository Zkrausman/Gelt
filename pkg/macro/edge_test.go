package macro_test

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gelt/pkg/macro"
)

func TestEdgeFutureRowsCannotChangeHistory(t *testing.T) {
	// The revision waits for publication. The preannounced next observation
	// waits for its observation date. Change both values between replays.
	load := func(revision, next string) *macro.Lagged {
		t.Helper()
		data := "series_id,obs_date,known_at_utc,value\n" +
			"VIX,2025-01-03,2025-01-01T12:00:00Z," + next + "\n" +
			"VIX,2025-01-01,2025-01-02T12:00:00Z," + revision + "\n" +
			"VIX,2025-01-01,2025-01-01T09:00:00Z,19\n"
		l, err := macro.LoadLagged(strings.NewReader(data), "csv", "VIX", 72*time.Hour, 20)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	a, b := load("20", "15"), load("10", "25")
	release := time.Date(2025, 1, 2, 12, 0, 0, 0, time.UTC)
	nextDay := release.Add(12 * time.Hour)
	for _, at := range []time.Time{release.Add(-time.Hour), release.Add(-time.Nanosecond)} {
		x, xs := a.AsOf(at)
		y, ys := b.AsOf(at)
		if x != y || x.Value != 19 || xs != macro.MacroCalm || ys != xs {
			t.Fatalf("future row affected %v: %+v %+v", at, x, y)
		}
	}
	for _, at := range []time.Time{release, nextDay.Add(-time.Nanosecond)} {
		x, xs := a.AsOf(at)
		y, ys := b.AsOf(at)
		if x.Value != 20 || y.Value != 10 || xs != macro.MacroStress || ys != macro.MacroCalm {
			t.Fatalf("revision at %v: %+v %+v", at, x, y)
		}
	}
	x, xs := a.AsOf(nextDay)
	y, ys := b.AsOf(nextDay)
	if x.Value != 15 || y.Value != 25 || xs != macro.MacroCalm || ys != macro.MacroStress {
		t.Fatalf("next observation: %+v %+v", x, y)
	}
}

func TestEdgeStressAndExpiry(t *testing.T) {
	at := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		value float64
		want  macro.MacroState
	}{
		{math.Nextafter(20, 0), macro.MacroCalm},
		{20, macro.MacroStress},
		{math.Nextafter(20, 21), macro.MacroStress},
	} {
		input := "series_id,obs_date,known_at_utc,value\nVIX,2025-01-01,2025-01-01T23:00:00Z," + strconv.FormatFloat(tc.value, 'g', -1, 64)
		l, err := macro.LoadLagged(strings.NewReader(input), "csv", "VIX", 24*time.Hour, 20)
		if err != nil {
			t.Fatal(err)
		}
		if obs, state := l.AsOf(at); obs.Value != tc.value || state != tc.want {
			t.Fatalf("%v: %+v %s", tc.value, obs, state)
		}
		if obs, state := l.AsOf(at.Add(time.Nanosecond)); obs != (macro.Observation{}) || state != macro.UnknownMacro {
			t.Fatal("expired observation retained")
		}
	}
}

func TestEdgeMatrixContents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "matrix.json")
	for _, raw := range []string{"", "  \n", `{"Score":`, `{"Score":"bad"}`, `{"VolatilityFlags":{"VIX":1}}`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if m, err := macro.ReadRegimeMatrix(path); err == nil || m != nil {
			t.Fatalf("accepted invalid matrix %q: %+v", raw, m)
		}
	}
	// A valid empty object decodes to zero values. Only a missing file
	// selects the neutral fallback.
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := macro.ReadRegimeMatrix(path)
	if err != nil || m == nil || m.Score != 0 || m.MarketSentiment != 0 || m.VolatilityFlags != nil || m.AssetBiases != nil {
		t.Fatalf("empty object: %+v, %v", m, err)
	}
}
