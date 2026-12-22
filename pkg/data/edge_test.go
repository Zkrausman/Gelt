package data

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestEdgeEmptyAndStaleCache(t *testing.T) {
	db := setupTestDB(t)
	db.SetMaxOpenConns(1)
	start := time.Unix(1700000000, 0)
	req := FeatureRequest{FeatureKey: "Fixture", Start: start, End: start.Add(time.Hour)}
	source := &mockProvider{}
	cache := NewCachingProvider(source, db, time.Hour)
	for _, phase := range []string{"cold", "fresh empty"} {
		if pts, err := cache.Fetch(t.Context(), req); err != nil || len(pts) != 0 {
			t.Fatalf("%s: points=%v err=%v", phase, pts, err)
		}
		source.points = []DataPoint{{Timestamp: start, Value: 7}}
	}
	expire := func() {
		t.Helper()
		if _, err := db.Exec("UPDATE feature_meta SET last_updated = ? WHERE feature_key = ?", start.UTC(), req.FeatureKey); err != nil {
			t.Fatal(err)
		}
	}
	expire()
	if pts, err := cache.Fetch(t.Context(), req); err != nil || !reflect.DeepEqual(pts, source.points) {
		t.Fatalf("refresh: points=%v err=%v", pts, err)
	}
	source.err = errors.New("fixture unavailable")
	if pts, err := cache.Fetch(t.Context(), req); err != nil || len(pts) != 1 || pts[0].Value != 7 {
		t.Fatalf("fresh: points=%v err=%v", pts, err)
	}
	expire()
	if pts, err := cache.Fetch(t.Context(), req); !errors.Is(err, source.err) || len(pts) != 0 {
		t.Fatalf("stale: points=%v err=%v", pts, err)
	}
}

func TestEdgeFeatureRange(t *testing.T) {
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	r := NewFeatureRegistry()
	req := FeatureRequest{FeatureKey: "Fixture", Start: start, End: start.Add(-time.Second)}
	if pts, err := r.Query(t.Context(), req); err == nil || len(pts) != 0 {
		t.Fatalf("reversed range: points=%v err=%v", pts, err)
	}
	req.End = start.Add(25 * time.Hour)
	req.Resolution = -time.Second
	pts, err := r.Query(t.Context(), req)
	if err != nil || len(pts) != 2 || !pts[0].Timestamp.Equal(start) || !pts[1].Timestamp.Equal(start.Add(24*time.Hour)) {
		t.Fatalf("daily fallback: points=%v err=%v", pts, err)
	}
}

func TestEdgeVolumeSweep(t *testing.T) {
	const key = "Crypto.Fixture.Volume"
	now := time.Unix(1700000000, 0)
	start := now.Add(-24 * time.Hour)
	for _, tc := range []struct {
		name                 string
		span                 time.Duration
		first, last, current float64
		emit                 bool
	}{
		{"short", 23*time.Hour - time.Second, 8, 12, 41, false},
		{"zero baseline", 23 * time.Hour, 0, 0, 41, false},
		{"exact threshold", 23 * time.Hour, 8, 12, 40, false},
		{"above threshold", 23 * time.Hour, 8, 12, 41, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			points := []DataPoint{{Timestamp: now, Value: tc.current}, {Timestamp: start, Value: tc.first}, {Timestamp: start.Add(tc.span), Value: tc.last}}
			source := &mockProvider{points: append([]DataPoint(nil), points...)}
			s := NewCryptoVolumeScreener(source)
			s.SetSymbols([]string{key})
			s.SetTimeFunc(func() time.Time { return now })
			s.CheckVolumes(t.Context())
			if !s.LastChecked(key).Equal(now) || !reflect.DeepEqual(source.points, points) {
				t.Fatal("sweep skipped or reordered provider data")
			}
			select {
			case got := <-s.Anomalies():
				want := VolumeAnomaly{FeatureKey: key, Timestamp: now, BaselineVolume: 10, CurrentVolume: 41, SpikeRatio: 3.1}
				if !tc.emit || got != want {
					t.Fatalf("unexpected anomaly %+v, emit=%v", got, tc.emit)
				}
			default:
				if tc.emit {
					t.Fatal("missing volume spike")
				}
			}
		})
	}
}
