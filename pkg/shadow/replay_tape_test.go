package shadow

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestReplayTapeCompleteness(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var rows strings.Builder
	for i := 1; i <= 36; i++ {
		if i == 3 {
			continue
		}
		end := start.Add(time.Duration(i) * 5 * time.Minute)
		known := end
		if i == 24 {
			known = end.Add(time.Minute + time.Nanosecond)
		}
		fmt.Fprintf(&rows, `{"end":%q,"known_at":%q,"o":50000,"h":50001,"l":49998,"c":"49999.99","v":0}`+"\n", end.Format(time.RFC3339), known.Format(time.RFC3339Nano))
	}
	tape, err := ParseReplayTape([]byte(rows.String()), 5*time.Minute)
	if err != nil || len(tape.Gaps) != 2 || tape.Gaps[0].Kind != "missing" || tape.Gaps[1].Kind != "delayed" || len(tape.Closes) != 1 || tape.Closes[0].Index != 34 || tape.Closes[0].Price.RatString() != "4999999/100" {
		t.Fatal(tape, err)
	}
}
func TestReplayTapeRejectsMalformed(t *testing.T) {
	const row = `{"end":"2026-01-01T00:00:00Z","known_at":"2026-01-01T00:00:00Z","o":50000,"h":50001,"l":49998,"c":"49999.99","v":0}`
	for _, bad := range []string{"[]", row + row, row + "\n" + strings.ReplaceAll(row, "2026", "2025"), strings.Replace(row, "50001", "49999", 1), strings.Replace(row, "49999.99", "49999.99000000000001", 1), strings.Replace(row, `"v":0`, `"v":0,"V":1`, 1), strings.Replace(row, `"known_at":"2026`, `"known_at":"2025`, 1)} {
		if _, err := ParseReplayTape([]byte(bad), time.Hour); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestReplayExponentPrecision(t *testing.T) {
	const row = `{"end":"2026-01-01T00:00:00Z","known_at":"2026-01-01T00:00:00Z","o":5e4,"h":5.0001E+4,"l":49998,"c":4999999e-2,"v":1e-7}`
	tape, err := ParseReplayTape([]byte(row), time.Hour)
	if err != nil || len(tape.Closes) != 1 || tape.Closes[0].Price.RatString() != "4999999/100" {
		t.Fatal(tape, err)
	}
	for _, bad := range []string{"1e9999999", "-1e-7", "1e-"} {
		if _, err := ParseReplayTape([]byte(strings.Replace(row, "1e-7", bad, 1)), time.Hour); err == nil {
			t.Fatal(bad)
		}
	}
}
