package server

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"html/template"
	"math/big"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed cobalt.html
var cobaltHTML string

var cobaltPage = template.Must(template.New("terminal").Parse(cobaltHTML))

// Replay balances are in fixed units. Keep integers exact, including BTC
// quantities beyond JavaScript's safe range, and round ratios only for display.
func (a replayAmount) Display() string {
	if a == "" || len(a) > 512 {
		return "Unavailable"
	}
	if !strings.Contains(string(a), "/") {
		return string(a)
	}
	v, ok := new(big.Rat).SetString(string(a))
	if !ok {
		return "Unavailable"
	}
	return v.FloatString(2)
}

type verdictRow struct{ Symbol, Rule, Verdict string }

type robustness struct {
	SHA  string `json:"dataset_sha256"`
	Rows benchmarkList[verdictRow]
}

func (r *robustness) valid() bool {
	if !datasetDigest.MatchString(r.SHA) || len(r.Rows) == 0 {
		return false
	}
	for _, row := range r.Rows {
		if row.Symbol == "" || row.Rule == "" {
			return false
		}
		switch row.Verdict {
		case "ROBUST_PLATEAU", "MIXED", "FRAGILE_SPIKE":
		default:
			return false
		}
	}
	return true
}

type paper struct {
	ID      string `json:"source_id"`
	Title   string
	Excerpt string                  `json:"paper_excerpt"`
	Status  string                  `json:"final_status"`
	Claim   struct{ Result string } `json:"claim_check_result"`
	Missing []string                `json:"missing_primitives"`
}

type sweep struct {
	Papers []paper
	Counts map[string]int
}

func decodeSweep(raw []byte, s *sweep) bool {
	s.Counts = map[string]int{}
	for line := range bytes.Lines(raw) {
		var p paper
		if len(s.Papers) >= 1024 || json.Unmarshal(line, &p) != nil || p.ID == "" || p.Title == "" || p.Status == "" || p.Claim.Result == "" || p.Missing == nil {
			return false
		}
		seen := map[string]bool{}
		for _, gap := range p.Missing {
			if gap == "" || seen[gap] {
				return false
			}
			seen[gap] = true
			s.Counts[gap]++
		}
		s.Papers = append(s.Papers, p)
	}
	return len(s.Papers) > 0
}

// Only project non-account fields from a saved attended observer view.
type observerSnapshot struct {
	State         string
	Now           time.Time
	Samples, Gaps *int
}

func decodeObserver(raw []byte, o *observerSnapshot) bool {
	var envelope struct{ View *observerSnapshot }
	if json.Unmarshal(raw, &envelope) != nil {
		return false
	}
	if envelope.View != nil {
		*o = *envelope.View
	} else if json.Unmarshal(raw, o) != nil {
		return false
	}

	return !o.Now.IsZero() && o.Samples != nil && *o.Samples >= 0 && o.Gaps != nil && *o.Gaps >= 0 && o.State != "" && len(o.State) <= 64
}

type transfer struct {
	Costs  comparisons `json:"-"`
	Schema string
	SHA    string `json:"dataset_sha256"`
	Rows   benchmarkList[transferRow]
}

type transferRow struct {
	benchmarkRow
	Qualification string
	ExportRank    json.RawMessage `json:"rank"`
}

func (t *transfer) valid() bool {
	if t.Schema != "daily-transfer/v1" || !datasetDigest.MatchString(t.SHA) || len(t.Rows) == 0 {
		return false
	}
	t.Costs = make(comparisons)
	for i := range t.Rows {
		r := &t.Rows[i]
		// Transfer outcomes use the scored metric vocabulary but carry no rank.
		r.SHA = t.SHA
		r.Status = "SCORED"
		if (r.Tier != "taker25-slip5" && r.Tier != "taker25-slip10") || string(r.ExportRank) != "null" || r.Qualification != "NOT_PROVED" || len(r.Curve) != 0 || !r.valid() {
			return false
		}
		r.Status = r.Qualification
		t.Costs.add(r.benchmarkRow)
	}
	return true
}

type comparison struct {
	Base, Stress benchmarkMetric
}
type seriesKey struct{ strategy, symbol, sha, start, end string }

func key(r benchmarkRow) seriesKey { return seriesKey{r.Strategy, r.Symbol, r.SHA, r.Start, r.End} }

type comparisons map[seriesKey]comparison

func (c comparisons) add(r benchmarkRow) {
	k := key(r)
	pair := c[k]
	switch r.Tier {
	case "taker25-slip5":
		pair.Base = uniqueMetric(pair.Base, r.Net)
	case "taker25-slip10":
		pair.Stress = uniqueMetric(pair.Stress, r.Net)
	default:
		return
	}
	c[k] = pair
}

// Multiple observations for a single cost and window are ambiguous.
func uniqueMetric(previous, next benchmarkMetric) benchmarkMetric {
	if previous.present {
		return benchmarkMetric{present: true}
	}
	return next
}

func (c comparisons) For(r benchmarkRow) comparison { return c[key(r)] }
func (t *transfer) Comparison(i int) comparison     { return t.Costs.For(t.Rows[i].benchmarkRow) }

type terminal struct {
	Journal   paperJournal
	Board     *leaderboard
	Replay    *replayExport
	Transfers *transfer
	Robust    *robustness
	Papers    *sweep
	Observer  *observerSnapshot
	Costs     comparisons
	Sources   map[string]string
}

func sourceState(path string, loaded bool, status int) string {
	switch {
	case path == "":
		return "Unset"
	case status != http.StatusOK:
		return "Invalid or unreadable"
	case !loaded:
		return "Missing"
	default:
		return "Snapshot · freshness unverified"
	}
}

func optional[T any](sources map[string]string, name, path string, decode func([]byte, *T) bool) *T {
	raw, status := readReport(path, replayLimit)
	var data *T
	if raw != nil {
		var v T
		if utf8.Valid(raw) && decode(raw, &v) {
			data = &v
		} else {
			status = http.StatusUnprocessableEntity
		}
	}
	sources[name] = sourceState(path, data != nil, status)
	return data
}

func decodeReport[T any](valid func(*T) bool) func([]byte, *T) bool {
	return func(raw []byte, v *T) bool { return json.Unmarshal(raw, v) == nil && valid(v) }
}

func cobaltViewer() http.HandlerFunc {
	journal := configuredJournal()
	board, replay := os.Getenv("GELT_LEADERBOARD_FILE"), os.Getenv("GELT_REPLAY_FILE")
	daily, robust := os.Getenv("GELT_TRANSFER_FILE"), os.Getenv("GELT_ROBUSTNESS_FILE")
	ledger, observer := os.Getenv("GELT_SWEEP_FILE"), os.Getenv("GELT_OBSERVER_STATUS_FILE")
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; font-src 'self'; img-src data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")

		b, status := readLeaderboard(board)
		x, code := readReplay(replay)
		sources := map[string]string{"Benchmark": sourceState(board, b != nil, status), "Replay": sourceState(replay, x != nil, code)}
		v := terminal{Journal: journal.snapshot(), Board: b, Replay: x, Sources: sources, Costs: comparisons{}}
		v.Transfers = optional(sources, "Transfers", daily, decodeReport((*transfer).valid))
		v.Robust = optional(sources, "Robustness", robust, decodeReport((*robustness).valid))
		v.Papers = optional(sources, "Papers", ledger, decodeSweep)
		v.Observer = optional(sources, "Observer", observer, decodeObserver)
		if b != nil {
			for _, row := range b.Rows {
				v.Costs.add(row)
			}
		}
		var page bytes.Buffer
		if err := cobaltPage.Execute(&page, v); err != nil {
			http.Error(w, "Cannot display terminal.", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = page.WriteTo(w)
	}
}
