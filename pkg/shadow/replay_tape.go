package shadow

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"time"

	"gelt/pkg/rules"
)

// ReplayClose retains the original decimal for sizing. Only the FLEET-498
// signal interface consumes the floating point projection.
type ReplayClose struct {
	rules.Bar
	Price *big.Rat
	Index int
}

type ReplayGap struct {
	Kind  string    `json:"event"`
	End   time.Time `json:"end"`
	Count int       `json:"count"`
}

type ReplayTape struct {
	Ends        []time.Time
	Count       int
	First, Last time.Time
	Closes      []ReplayClose
	Gaps        []ReplayGap
}

type tapeRow struct {
	End   time.Time   `json:"end"`
	Known time.Time   `json:"known_at"`
	O     json.Number `json:"o"`
	H     json.Number `json:"h"`
	L     json.Number `json:"l"`
	C     json.Number `json:"c"`
	V     json.Number `json:"v"`
}

// Bound the exponent before expanding a JSON number into a rational.
var replayDecimal = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]{1,3})?$`)

func (r tapeRow) price() (*big.Rat, float64, error) {
	var values [5]*big.Rat
	for i, n := range []json.Number{r.O, r.H, r.L, r.C, r.V} {
		if len(n) > 40 || !replayDecimal.MatchString(n.String()) {
			return nil, 0, fmt.Errorf("invalid OHLCV decimal")
		}
		value, ok := new(big.Rat).SetString(n.String())
		if !ok {
			return nil, 0, fmt.Errorf("invalid OHLCV decimal")
		}
		values[i] = value
	}
	o, h, l, c := values[0], values[1], values[2], values[3]
	if l.Sign() <= 0 || l.Cmp(o) > 0 || l.Cmp(c) > 0 || h.Cmp(o) < 0 || h.Cmp(c) < 0 {
		return nil, 0, fmt.Errorf("inconsistent OHLC")
	}
	f, _ := c.Float64()
	projected, ok := new(big.Rat).SetString(strconv.FormatFloat(f, 'g', -1, 64))
	if !ok || projected.Cmp(c) != 0 {
		return nil, 0, fmt.Errorf("lossy decision close")
	}
	return c, f, nil
}

// ParseReplayTape validates the entire input before provisioning. A missing
// five-minute component invalidates that hour. Never fill a hole with the
// previous close or make a late observation available retroactively.
func ParseReplayTape(raw []byte, step time.Duration) (ReplayTape, error) {
	var t ReplayTape
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || (step != 5*time.Minute && step != time.Hour && step != 24*time.Hour) {
		return t, fmt.Errorf("empty tape or unsupported cadence")
	}
	var rows []json.RawMessage
	if raw[0] == '[' {
		if json.Unmarshal(raw, &rows) != nil || len(rows) == 0 {
			return t, fmt.Errorf("invalid tape array")
		}
	} else {
		for line := range bytes.Lines(raw) {
			if len(bytes.TrimSpace(line)) > 0 {
				rows = append(rows, line)
			}
		}
	}
	t.Count = len(rows)
	var complete int
	var known time.Time
	for i, row := range rows {
		var r tapeRow
		d := json.NewDecoder(bytes.NewReader(row))
		d.DisallowUnknownFields()
		if !rules.UnambiguousJSON(row) || d.Decode(&r) != nil {
			return t, fmt.Errorf("bar %d: invalid JSON or schema", i)
		}
		end := r.End.UTC()
		if end.IsZero() || !end.Equal(end.Truncate(step)) || r.Known.IsZero() || r.Known.Before(end) || end.Year() < 1970 || end.Year() > 2200 {
			return t, fmt.Errorf("bar %d: invalid end or known_at", i)
		}
		price, f, err := r.price()
		if err != nil {
			return t, fmt.Errorf("bar %d: %w", i, err)
		}
		if i == 0 {
			t.First = end
		} else {
			if !end.After(t.Last) {
				return t, fmt.Errorf("bar %d: non-monotonic timestamp", i)
			}
			if delta := end.Sub(t.Last); delta > step {
				t.Gaps = append(t.Gaps, ReplayGap{"missing", t.Last.Add(step), int(delta/step) - 1})
				complete = 0
			}
		}
		t.Last = end
		t.Ends = append(t.Ends, end)
		if r.Known.After(end.Add(time.Minute)) {
			t.Gaps = append(t.Gaps, ReplayGap{"delayed", end, 1})
			complete = 0
			continue
		}
		if complete == 0 || r.Known.After(known) {
			known = r.Known.UTC()
		}
		complete++
		if end.Equal(end.Truncate(time.Hour)) {
			if complete >= max(1, int(time.Hour/step)) {
				t.Closes = append(t.Closes, ReplayClose{rules.Bar{End: end, KnownAt: known, Close: f}, price, i})
			}
			complete = 0
		}
	}
	return t, nil
}
