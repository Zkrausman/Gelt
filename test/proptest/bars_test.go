package proptest

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"gelt/pkg/strategies/offlinefixture"
)

// Decode only the six fields supplied by an offline line. The interval,
// availability and synthetic source are fixed by this test adapter.
type barLine struct {
	Timestamp                      time.Time
	Open, High, Low, Close, Volume float64
}

func decodeLine(line string, asJSON bool) (barLine, bool) {
	var b barLine
	if asJSON {
		err := json.Unmarshal([]byte(line), &b)
		return b, err == nil
	}
	r := csv.NewReader(strings.NewReader(line))
	r.FieldsPerRecord = 6
	row, err := r.Read()
	if err != nil {
		return b, false
	}
	if _, err := r.Read(); err != io.EOF {
		return b, false
	}
	b.Timestamp, err = time.Parse(time.RFC3339Nano, row[0])
	if err != nil {
		return b, false
	}
	for i, value := range []*float64{&b.Open, &b.High, &b.Low, &b.Close, &b.Volume} {
		*value, err = strconv.ParseFloat(row[i+1], 64)
		if err != nil {
			return b, false
		}
	}
	return b, true
}

func FuzzOHLCV(f *testing.F) {
	leap := time.Date(2024, 2, 29, 12, 0, 0, 0, time.UTC)
	dst := time.Date(2024, 3, 10, 1, 55, 0, 0, time.FixedZone("EST", -5*3600))
	seeds := []struct {
		bar    barLine
		reason string
	}{
		{barLine{leap, 10, 12, 9, 11, 5}, "usable"},
		{barLine{leap, 10, 8, 9, 11, 5}, "invalid_bounds"},
		{barLine{leap, -1, 12, 9, 11, 5}, "invalid_bounds"},
		{barLine{leap, 10, 12, 9, 11, -1}, "invalid_bounds"},
		{barLine{leap.Add(time.Hour), 10, 12, 9, 11, 5}, "future_bar"},
		{barLine{dst, 10, 12, 9, 11, 5}, "usable"},
	}
	expected := make(map[string]string)
	for _, seed := range seeds {
		b := seed.bar
		raw, err := json.Marshal(b)
		if err != nil {
			f.Fatal(err)
		}
		fields := []string{b.Timestamp.Format(time.RFC3339Nano)}
		for _, v := range []float64{b.Open, b.High, b.Low, b.Close, b.Volume} {
			fields = append(fields, strconv.FormatFloat(v, 'g', -1, 64))
		}
		for _, line := range []string{string(raw), strings.Join(fields, ",")} {
			expected[line] = seed.reason
			f.Add(line)
		}
	}
	f.Add("2023-02-29T12:00:00Z,10,12,9,11,5")
	f.Add(`{"Timestamp":"bad"}`)
	f.Fuzz(func(t *testing.T, line string) {
		if len(line) > 1024 {
			return
		}
		b, ok := decodeLine(line, strings.HasPrefix(strings.TrimSpace(line), "{"))
		want := expected[line]
		if !ok {
			if want != "" {
				t.Fatal("well-formed seed failed decoding")
			}
			return
		}
		start := b.Timestamp.UTC()
		end := start.Add(5 * time.Minute)
		asOf := leap.Add(5 * time.Minute)
		if start.Equal(dst) {
			asOf = dst.UTC().Add(5 * time.Minute)
		}
		bar := offlinefixture.SpotBar{
			Asset: "BTC", Source: offlinefixture.SyntheticSpotSource,
			Timestamp: start, End: end, AvailableAt: end,
			Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume,
		}
		got := offlinefixture.CheckSpotBars("BTC", asOf, time.Hour, []offlinefixture.SpotBar{bar})
		if want != "" && got.Reason != want {
			t.Fatalf("expected %s, got %s", want, got.Reason)
		}
		if got.Reason == "usable" {
			if !end.Equal(asOf) || b.Low <= 0 || b.Volume < 0 ||
				b.Low > min(b.Open, b.Close) || b.High < max(b.Open, b.Close) {
				t.Fatal("invalid interval or bounds admitted")
			}
			for _, v := range []float64{b.Open, b.High, b.Low, b.Close, b.Volume} {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					t.Fatal("nonfinite bar admitted")
				}
			}
		}
	})
}
