package data

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func setupTestDB(t *testing.T) *sql.DB {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("failed to close test db: %v", err)
		}
	})

	query := `
	CREATE TABLE IF NOT EXISTS feature_cache (
		feature_key TEXT NOT NULL,
		timestamp INTEGER NOT NULL,
		value REAL NOT NULL,
		meta TEXT,
		PRIMARY KEY(feature_key, timestamp)
	);

	CREATE INDEX IF NOT EXISTS idx_feature_cache_key_time
	ON feature_cache(feature_key, timestamp);

	CREATE TABLE IF NOT EXISTS feature_meta (
		feature_key TEXT PRIMARY KEY,
		last_updated DATETIME NOT NULL,
		cached_start INTEGER NOT NULL,
		cached_end INTEGER NOT NULL
	);
	`
	if _, err := db.Exec(query); err != nil {
		t.Fatalf("failed to create tables: %v", err)
	}

	return db
}

func TestCachingProvider(t *testing.T) {
	db := setupTestDB(t)

	now := time.Now().Truncate(time.Second) // truncate to avoid nanosecond precision issues with sqlite

	mock := &mockProvider{
		points: []DataPoint{
			{Timestamp: now, Value: 100.0, Meta: map[string]any{"source": "test"}},
		},
	}

	cacheProvider := NewCachingProvider(mock, db, 1*time.Minute)

	req := FeatureRequest{
		FeatureKey: "Test.Feature",
		Start:      now.Add(-1 * time.Hour),
		End:        now.Add(1 * time.Hour),
	}

	// 1. First fetch should hit the mock provider (cache miss)
	points, err := cacheProvider.Fetch(context.Background(), req)
	if err != nil {
		t.Fatalf("first fetch failed: %v", err)
	}
	if len(points) != 1 || points[0].Value != 100.0 {
		t.Fatalf("expected 1 point with value 100, got %v", points)
	}

	// Change mock data to verify cache hit
	mock.points = []DataPoint{
		{Timestamp: now, Value: 200.0, Meta: nil},
	}

	// 2. Second fetch should hit the cache (cache hit, value still 100)
	points2, err := cacheProvider.Fetch(context.Background(), req)
	if err != nil {
		t.Fatalf("second fetch failed: %v", err)
	}
	if len(points2) != 1 || points2[0].Value != 100.0 {
		t.Fatalf("expected cache hit with value 100, got %v", points2)
	}
	// Verify meta was parsed correctly
	if points2[0].Meta["source"] != "test" {
		t.Errorf("expected meta 'source' to be 'test', got %v", points2[0].Meta["source"])
	}

	// 3. Make cache stale
	_, err = db.Exec("UPDATE feature_meta SET last_updated = ? WHERE feature_key = ?", now.Add(-2*time.Minute), req.FeatureKey)
	if err != nil {
		t.Fatalf("failed to make cache stale: %v", err)
	}

	// 4. Third fetch should hit the mock provider again (cache stale)
	points3, err := cacheProvider.Fetch(context.Background(), req)
	if err != nil {
		t.Fatalf("third fetch failed: %v", err)
	}
	if len(points3) != 1 || points3[0].Value != 200.0 {
		t.Fatalf("expected 1 point with value 200, got %v", points3)
	}
}

func TestCachingProviderDifferentRange(t *testing.T) {
	db := setupTestDB(t)

	now := time.Now().Truncate(time.Second)

	mock := &mockProvider{
		points: []DataPoint{
			{Timestamp: now, Value: 100.0, Meta: nil},
		},
	}

	cacheProvider := NewCachingProvider(mock, db, 1*time.Minute)

	req1 := FeatureRequest{
		FeatureKey: "Test.Feature",
		Start:      now.Add(-1 * time.Hour),
		End:        now,
	}

	// 1. Fetch req1 (cache miss)
	points1, err := cacheProvider.Fetch(context.Background(), req1)
	if err != nil {
		t.Fatalf("first fetch failed: %v", err)
	}
	if len(points1) != 1 || points1[0].Value != 100.0 {
		t.Fatalf("expected 1 point with value 100, got %v", points1)
	}

	// Change mock data
	mock.points = []DataPoint{
		{Timestamp: now.Add(1 * time.Hour), Value: 200.0, Meta: nil},
	}

	req2 := FeatureRequest{
		FeatureKey: "Test.Feature",
		Start:      now.Add(-30 * time.Minute),
		End:        now.Add(-10 * time.Minute),
	}

	// 2. Fetch req2 (should be a cache HIT because the range is completely inside req1's range)
	points2, err := cacheProvider.Fetch(context.Background(), req2)
	if err != nil {
		t.Fatalf("second fetch failed: %v", err)
	}
	// The DB query won't return anything since our mock data was at `now`, which is outside req2.
	// But it should NOT hit the fallback provider (value should not be 200). It will just return empty.
	if len(points2) != 0 {
		t.Fatalf("expected cache hit but empty results, got %v", points2)
	}

	req3 := FeatureRequest{
		FeatureKey: "Test.Feature",
		Start:      now,
		End:        now.Add(1 * time.Hour),
	}

	// 3. Fetch req3 (should be a cache miss because it asks for data beyond req1's End)
	points3, err := cacheProvider.Fetch(context.Background(), req3)
	if err != nil {
		t.Fatalf("third fetch failed: %v", err)
	}
	if len(points3) != 1 || points3[0].Value != 200.0 {
		t.Fatalf("expected 1 point with value 200 (cache miss due to out-of-bounds range), got %v", points3)
	}
}

// cacheRangeFixture serves only fictional exhibit-panel counts inside the
// requested inclusive time interval. It never contacts an external source.
type cacheRangeFixture struct {
	points []DataPoint
	calls  int
}

func (f *cacheRangeFixture) Fetch(_ context.Context, req FeatureRequest) ([]DataPoint, error) {
	f.calls++
	var points []DataPoint
	for _, point := range f.points {
		if !point.Timestamp.Before(req.Start) && !point.Timestamp.After(req.End) {
			points = append(points, point)
		}
	}
	return points, nil
}

func TestCachingProviderDisjointRanges(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		name := "earlier_then_later"
		if reverse {
			name = "later_then_earlier"
		}
		t.Run(name, func(t *testing.T) {
			db := setupTestDB(t)

			base := time.Date(2025, time.February, 1, 9, 0, 0, 0, time.UTC)
			at := func(minute int) time.Time { return base.Add(time.Duration(minute) * time.Minute) }
			fixture := &cacheRangeFixture{points: []DataPoint{
				{Timestamp: at(5), Value: 8},
				{Timestamp: at(22), Value: 9},
				{Timestamp: at(35), Value: 10},
			}}
			cache := NewCachingProvider(fixture, db, time.Minute)
			request := func(start, end int) FeatureRequest {
				return FeatureRequest{FeatureKey: "FictionalMuseum.PanelCount", Start: at(start), End: at(end)}
			}
			ctx := context.Background()
			first, second := request(0, 10), request(30, 40)
			if reverse {
				first, second = second, first
			}
			for _, req := range []FeatureRequest{first, second} {
				points, err := cache.Fetch(ctx, req)
				if err != nil || len(points) != 1 {
					t.Fatalf("initial range %v: points=%v err=%v", req, points, err)
				}
			}
			if fixture.calls != 2 {
				t.Fatalf("expected two initial fallback calls, got %d", fixture.calls)
			}

			// Neither initial request covered this interval. It must be fetched,
			// even though it lies between the two previously requested ranges.
			middle := request(20, 25)
			points, err := cache.Fetch(ctx, middle)
			if err != nil || len(points) != 1 || points[0].Value != 9 || !points[0].Timestamp.Equal(at(22)) {
				t.Fatalf("middle range must fetch the fictional observation: points=%v err=%v", points, err)
			}
			if fixture.calls != 3 {
				t.Fatalf("expected fallback for uncovered middle, got %d calls", fixture.calls)
			}

			// The successfully fetched middle interval is now covered.
			points, err = cache.Fetch(ctx, middle)
			if err != nil || len(points) != 1 || points[0].Value != 9 || fixture.calls != 3 {
				t.Fatalf("repeated middle range should hit cache: points=%v calls=%d err=%v", points, fixture.calls, err)
			}

			// A covered sub-range with no observations is a legitimate empty hit.
			points, err = cache.Fetch(ctx, request(23, 24))
			if err != nil || len(points) != 0 || fixture.calls != 3 {
				t.Fatalf("covered empty sub-range should hit cache: points=%v calls=%d err=%v", points, fixture.calls, err)
			}
		})
	}
}

func TestCachingProviderOverlappingRanges(t *testing.T) {
	for _, start := range []int{10, 20} {
		name := "overlap"
		if start == 20 {
			name = "shared_endpoint"
		}
		t.Run(name, func(t *testing.T) {
			db := setupTestDB(t)

			base := time.Date(2025, time.February, 1, 9, 0, 0, 0, time.UTC)
			at := func(minute int) time.Time { return base.Add(time.Duration(minute) * time.Minute) }
			fixture := &cacheRangeFixture{points: []DataPoint{
				{Timestamp: at(5), Value: 8},
				{Timestamp: at(15), Value: 9},
				{Timestamp: at(25), Value: 10},
			}}
			cache := NewCachingProvider(fixture, db, time.Minute)
			request := func(start, end int) FeatureRequest {
				return FeatureRequest{FeatureKey: "FictionalMuseum.PanelCount", Start: at(start), End: at(end)}
			}
			ctx := context.Background()
			for _, req := range []FeatureRequest{request(0, 20), request(start, 30)} {
				if _, err := cache.Fetch(ctx, req); err != nil {
					t.Fatalf("initial range failed: %v", err)
				}
			}
			if fixture.calls != 2 {
				t.Fatalf("expected two initial fallback calls, got %d", fixture.calls)
			}

			points, err := cache.Fetch(ctx, request(0, 30))
			if err != nil || len(points) != 3 || fixture.calls != 2 {
				t.Fatalf("continuous union should be covered: points=%v calls=%d err=%v", points, fixture.calls, err)
			}
			for i, want := range []float64{8, 9, 10} {
				if points[i].Value != want {
					t.Fatalf("point %d: got %v, want %v", i, points[i].Value, want)
				}
			}
		})
	}
}
