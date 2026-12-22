package server

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"os"
	"regexp"
	"unicode/utf8"
)

const replayLimit = 4 << 20

//go:embed replay.html
var replayHTML string

var replayPage = template.Must(template.New("replay").Parse(replayHTML))

// #332 emits unquoted fixed-unit integers. Preserve the token itself, also
// accepting exact quoted decimals and fractions without a float conversion.
type replayAmount string

// Rat.SetString treats a leading zero in a fraction numerator as octal.
// Keep legacy decimal inputs, but require canonical base-ten fractions.
var amountSyntax = regexp.MustCompile(`^-?([0-9]+(\.[0-9]+)?|(0|[1-9][0-9]*)/[1-9][0-9]*)$`)

func (a *replayAmount) UnmarshalJSON(raw []byte) error {
	var s string
	if raw[0] == '"' {
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
	} else {
		s = string(raw)
	}
	if !amountSyntax.MatchString(s) {
		return errors.New("invalid replay amount")
	}
	*a = replayAmount(s)
	return nil
}

// Templates use the original fixed-unit tokens. JSON uses a separate
// projection so a journal quotient cannot escape through an encoded book.
type replayBalance struct {
	Initial, Cash, Qty, Basis, Realized, Fees, BTCFees replayAmount `json:"-"`
}

func (b *replayBalance) UnmarshalJSON(raw []byte) error {
	*b = replayBalance{}
	if string(raw) == "null" {
		return nil
	}
	return readSourceFields(raw, sourceField{"Initial", &b.Initial}, sourceField{"Cash", &b.Cash},
		sourceField{"Qty", &b.Qty}, sourceField{"Basis", &b.Basis}, sourceField{"Realized", &b.Realized},
		sourceField{"Fees", &b.Fees}, sourceField{"BTCFees", &b.BTCFees})
}

func (b replayBalance) MarshalJSON() ([]byte, error) {
	// Keep every legacy key. An empty string denotes an unavailable
	// balance and must remain distinct from a checked zero.
	out := make(map[string]any, 7)
	for _, field := range []struct {
		key   string
		token replayAmount
		scale int
	}{
		{"Initial", b.Initial, 2}, {"Cash", b.Cash, 2}, {"Qty", b.Qty, 9},
		{"Basis", b.Basis, 2}, {"Realized", b.Realized, 2}, {"Fees", b.Fees, 2}, {"BTCFees", b.BTCFees, 9},
	} {
		if field.token == "" {
			out[field.key] = ""
			continue
		}
		wire, err := fleetNumber(string(field.token), field.scale)
		if err != nil {
			return nil, err
		}
		out[field.key] = wire
	}
	return json.Marshal(out)
}

type replayBook struct {
	Proof               struct{ Strategy, ConfigSHA256 string }
	Virtual, Paper      replayBalance
	Reserved, Committed replayAmount
	PauseCause          string
}
type replayRow struct {
	Strategy string `json:"strategy_id"`
	Stage    string
	Manual   bool `json:"manual_pause"`
	Reason   string
	Book     replayBook `json:"-"`
}

// The exporter writes null for an empty history. Reserve nil for an
// omitted field so a partial export cannot report a false zero.
type replayHistory[T any] []T

func (h *replayHistory[T]) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		*h = replayHistory[T]{}
		return nil
	}
	return json.Unmarshal(raw, (*[]T)(h))
}

type replayExport struct {
	Schema               string
	OwnerFloorBillionths replayAmount
	Gaps                 replayHistory[struct {
		Event string
		Count int
	}]
	Lifecycle struct {
		Schema     string
		Stop       *bool `json:"global_stop"`
		Strategies []replayRow
	}
	Books       []replayBook
	Transitions replayHistory[struct{ Strategy, ConfigSHA256, From, To, At, Source, Breach, Key, PolicySHA256, MetricsSHA256 string }]
}

// Lifecycle rows are sorted independently of manifest-order books.
func (x *replayExport) join() bool {
	rows := x.Lifecycle.Strategies
	if x.Schema != "gelt.synthetic.replay.v1" || x.Lifecycle.Schema != "gelt.synthetic.lifecycle.v1" ||
		x.Gaps == nil || x.Transitions == nil || x.Lifecycle.Stop == nil || len(rows) == 0 || len(rows) > 64 || len(rows) != len(x.Books) {
		return false
	}
	for _, gap := range x.Gaps {
		if gap.Event == "" || gap.Count <= 0 {
			return false
		}
	}
	books := make(map[string]replayBook, len(rows))
	for _, b := range x.Books {
		books[b.Proof.Strategy] = b
	}
	for _, transition := range x.Transitions {
		if _, ok := books[transition.Strategy]; !ok {
			return false
		}
	}
	for i, r := range rows {
		b, ok := books[r.Strategy]
		if !ok || r.Strategy == "" {
			return false
		}
		rows[i].Book = b
		delete(books, r.Strategy)
	}
	return true
}

func replayViewer(path, leaderboardPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; frame-ancestors 'none'")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "Only GET is supported.", http.StatusMethodNotAllowed)
			return
		}
		x, status := readReplay(path)
		switch status {
		case http.StatusRequestEntityTooLarge:
			http.Error(w, "Replay export exceeds 4 MiB.", status)
		case http.StatusUnprocessableEntity:
			http.Error(w, "Invalid replay export.", status)
		case http.StatusOK:
			board, code := readLeaderboard(leaderboardPath)
			if code != http.StatusOK {
				http.Error(w, "Cannot display benchmark leaderboard.", code)
				return
			}
			view := struct {
				Replay *replayExport
				Board  *leaderboard
			}{x, board}
			var page bytes.Buffer
			if err := replayPage.Execute(&page, view); err != nil {
				http.Error(w, "Cannot display replay.", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = page.WriteTo(w)
		default:
			http.Error(w, "Cannot read replay export.", status)
		}
	}
}

func readReport(path string, limit int) ([]byte, int) {
	if path == "" {
		return nil, http.StatusOK
	}
	info, err := os.Stat(path) // #nosec G703 -- startup configuration only. No path comes from HTTP.
	if os.IsNotExist(err) {
		return nil, http.StatusOK
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, http.StatusInternalServerError
	}
	f, err := os.Open(path) // #nosec G304 G703 -- same operator-configured regular file, bounded read below.
	if err != nil {
		return nil, http.StatusInternalServerError
	}
	raw, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return nil, http.StatusInternalServerError
	}
	if len(raw) > limit {
		return nil, http.StatusRequestEntityTooLarge
	}
	return raw, http.StatusOK
}

func readReplay(path string) (*replayExport, int) {
	raw, status := readReport(path, replayLimit)
	if raw == nil {
		return nil, status
	}
	var x replayExport
	if !utf8.Valid(raw) || json.Unmarshal(raw, &x) != nil || !x.join() {
		return nil, http.StatusUnprocessableEntity
	}
	return &x, http.StatusOK
}

func (x *replayExport) Stopped() bool { return *x.Lifecycle.Stop }
