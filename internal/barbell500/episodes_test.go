package barbell500

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"gelt/internal/money"
)

func episodeDates(n int) []int64 {
	startDate := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	dates := make([]int64, n)
	for i := range dates {
		dates[i] = startDate.AddDate(0, 0, i).Unix()
	}
	return dates
}

func TestDrawdownEpisodes(t *testing.T) {
	t.Parallel()
	d := money.MustParse
	nav := []money.Decimal{d("500"), d("450"), d("475"), d("500"), d("490"), d("460")}
	dates := episodeDates(len(nav))
	want := []DrawdownEpisode{
		{PeakDate: "2025-01-02", TroughDate: "2025-01-03", RecoveryDate: "2025-01-05", Recovered: true,
			PeakEquity: d("500"), TroughEquity: d("450"), DrawdownPct: d("0.1"), PeakToTroughSessions: 1, DurationSessions: 3},
		{PeakDate: "2025-01-05", TroughDate: "2025-01-07", RecoveryDate: "", Recovered: false,
			PeakEquity: d("500"), TroughEquity: d("460"), DrawdownPct: d("0.08"), PeakToTroughSessions: 2, DurationSessions: 2},
	}
	got, err := ComputeDrawdownEpisodes(dates, nav)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("episodes %+v, error %v", got, err)
	}
	for n := 4; n <= len(nav); n++ {
		prefix, err := ComputeDrawdownEpisodes(dates[:n], nav[:n])
		if err != nil || len(prefix) == 0 || prefix[0] != want[0] {
			t.Fatalf("changed recovered episode at %d: %+v, %v", n, prefix, err)
		}
	}
	nav = append(nav, d("320"), d("575"), d("100"))
	extended, err := ComputeDrawdownEpisodes(episodeDates(len(nav)), nav)
	if err != nil || len(extended) != 3 || extended[0] != want[0] || extended[1].TroughEquity != d("320") ||
		extended[1].RecoveryDate != "2025-01-09" || extended[2].PeakEquity != d("575") || !slices.Equal(got, want) {
		t.Fatal(extended, got, err)
	}
}

func TestDrawdownEpisodeTiesAndExactFractions(t *testing.T) {
	t.Parallel()
	d := money.MustParse
	dates := episodeDates(9)
	// Skip two dates to distinguish elapsed sessions from calendar days.
	nav := []money.Decimal{d("3"), d("3"), d("2"), d("2"), d("2.99999999999999999999")}
	got, err := ComputeDrawdownEpisodes(append(dates[:2:2], dates[4:7]...), nav)
	if err != nil || len(got) != 1 || got[0].PeakDate != "2025-01-03" || got[0].TroughDate != "2025-01-06" ||
		got[0].DrawdownPct != money.Int(1).Quo(money.Int(3)) || got[0].DurationSessions != 3 ||
		got[0].PeakToTroughSessions != 1 || got[0].Recovered || got[0].RecoveryDate != "" {
		t.Fatal(got, err)
	}
	for _, marks := range [][]money.Decimal{{d("1")}, {d("1"), d("1"), d("2")}} {
		if flat, err := ComputeDrawdownEpisodes(dates[:len(marks)], marks); err != nil || flat == nil || len(flat) != 0 {
			t.Fatal(flat, err)
		}
	}
}

func TestDrawdownEpisodeRefusals(t *testing.T) {
	t.Parallel()
	dates := episodeDates(4)
	nav := []money.Decimal{money.Int(5), money.Int(4), money.Int(5), money.Int(6)}
	reject := func(ts []int64, values []money.Decimal) {
		t.Helper()
		if got, err := ComputeDrawdownEpisodes(ts, values); err == nil || got != nil {
			t.Fatalf("returned a partial receipt for %v: %+v", ts, got)
		}
	}
	reject(nil, nil)
	reject(dates, nav[:3])
	reject(dates[:3], nav)
	for _, bad := range []int64{-day, 0, dates[1], dates[2], dates[3] + 1, 253402300800} {
		ts := slices.Clone(dates)
		ts[3] = bad
		reject(ts, nav)
	}
	for _, bad := range []money.Decimal{{}, money.Int(-1), money.MustParse("1e308").Mul(money.Int(2))} {
		values := slices.Clone(nav)
		values[3] = bad
		reject(dates, values)
	}
}

func TestEpisodeValueExactWire(t *testing.T) {
	t.Parallel()
	for text, exact := range map[string]money.Decimal{
		`"499.999999999"`:                     money.MustParse("499.999999999"),
		`"0.000000000002"`:                    money.MustParse("0.000000000002"),
		`{"numerator":"1","denominator":"3"}`: money.Int(1).Quo(money.Int(3)),
	} {
		raw, err := json.Marshal(NewEpisodeValue(exact))
		var got EpisodeValue
		if err != nil || string(raw) != text || json.Unmarshal(raw, &got) != nil || got.Decimal() != exact {
			t.Fatal(text, string(raw), got, err)
		}
	}
	for _, bad := range []string{
		`"0"`, `"1/3"`, `"1e-3"`, `0.1`, `null`, `"-1"`, `"1.00"`,
		`{"numerator":"2","denominator":"6"}`,
		`{"numerator":"1","denominator":"0"}`,
		`{"numerator":"1","denominator":"2"}`,
		`{"numerator":"1","denominator":"3","denominator":"3"}`,
	} {
		value := NewEpisodeValue(money.Int(5))
		if json.Unmarshal([]byte(bad), &value) == nil || value.Decimal() != money.Int(5) {
			t.Fatal("accepted or mutated", bad, value)
		}
	}
}
