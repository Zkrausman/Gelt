package server

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/csv"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gelt/internal/money"
)

const diagnosticLimit = 2 << 20

type diagnosticSource struct {
	Schema, Mode string
	Strategies   opsRows[struct {
		ID        string    `json:"strategy_id"`
		At        time.Time `json:"bar_ts"`
		Fills     opsRows[json.RawMessage]
		Neighbors opsRows[struct {
			X, Y   *int
			Return string
		}]
	}]
}

type blotterEntry struct {
	At              time.Time
	Symbol, Side    string
	Qty, Price, Fee money.WireDecimal
	PnL             *money.WireDecimal
}

// Select the histogram bin before rounding the source P&L for display.
type diagnosticFill struct {
	blotterEntry
	bin int
}

func (f *diagnosticFill) UnmarshalJSON(raw []byte) error {
	*f = diagnosticFill{}
	var quantityText, priceText, feeText string
	var pnlText *string
	if err := readSourceFields(raw, sourceField{"At", &f.At}, sourceField{"Symbol", &f.Symbol}, sourceField{"Side", &f.Side},
		sourceField{"Qty", &quantityText}, sourceField{"Price", &priceText}, sourceField{"Fee", &feeText}, sourceField{"PnL", &pnlText}); err != nil {
		return err
	}
	var err error
	if f.Qty, err = diagnosticNumber(quantityText); err != nil {
		return err
	}
	if f.Price, err = diagnosticNumber(priceText); err != nil {
		return err
	}
	if f.Fee, err = diagnosticNumber(feeText); err != nil {
		return err
	}
	if pnlText != nil {
		v, err := diagnosticNumber(*pnlText)
		if err != nil {
			return err
		}
		f.PnL = &v
		n, _ := new(big.Rat).SetString(*pnlText)
		for _, cut := range []int64{-100, -50, -10, 0, 10, 50, 100} {
			if n.Cmp(big.NewRat(cut, 1)) < 0 {
				break
			}
			f.bin++
		}
	}
	return nil
}

type plateauCell struct {
	X, Y   int
	Return *money.WireDecimal
	Tone   string
}
type histogramBin struct {
	Label               string
	Count, X, Y, Height int
	Gain                bool
}
type drill struct {
	Nonce, Path string
	Card        fleetCard
	Fills       []blotterEntry
	Grid        [9]plateauCell
	Bins        []histogramBin
	Trades      int
}

// diagnosticNumber preserves terminating journal values beyond the fixed
// display scale. Reject values that cannot round-trip through WireDecimal.
func diagnosticNumber(s string) (money.WireDecimal, error) {
	v, err := fleetNumber(s, 18)
	if err != nil {
		return v, err
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return money.WireDecimal{}, errors.New("invalid diagnostic number")
	}
	if places, finite := r.FloatPrec(); finite && places > 18 {
		return money.ParseWireDecimal(r.FloatString(places))
	}
	return money.ParseWireDecimal(v.String())
}

func (d *drill) load(path string) bool {
	raw, _ := readReport(path, diagnosticLimit)
	var src diagnosticSource
	if len(raw) == 0 || !utf8.Valid(raw) || json.Unmarshal(raw, &src) != nil || src.Schema != "gelt.cobalt.diagnostics.v1" || src.Mode != strings.ToLower(d.Card.Mode) || d.Card.At.IsZero() {
		return false
	}
	found := false
	for _, r := range src.Strategies {
		if r.ID != d.Card.ID {
			continue
		}
		if found || !r.At.Equal(d.Card.At) || len(r.Fills) > 1000 || len(r.Neighbors) > 9 {
			return false
		}
		found = true
		if r.Fills != nil {
			d.Fills = []blotterEntry{}
		}
		for i, label := range []string{"<−100", "−100", "−50", "−10", "0", "10", "50", "100+"} {
			d.Bins = append(d.Bins, histogramBin{Label: label, X: 12 + 60*i, Gain: i >= 4})
		}
		// Only decode amounts after selecting this strategy and enforcing
		// its fill bound. An unrelated strategy cannot poison this view.
		for _, rawFill := range r.Fills {
			var f diagnosticFill
			if err := json.Unmarshal(rawFill, &f); err != nil {
				return false
			}
			if f.At.IsZero() || f.At.After(r.At) || len(f.Symbol) > 32 || !slices.ContainsFunc(d.Card.Legs, func(l legView) bool { return l.Symbol == f.Symbol }) || (f.Side != "buy" && f.Side != "sell") {
				return false
			}
			if f.PnL != nil {
				d.Bins[f.bin].Count++
				d.Trades++
			}
			f.At = f.At.UTC()
			d.Fills = append(d.Fills, f.blotterEntry)
		}
		slices.SortStableFunc(d.Fills, func(a, b blotterEntry) int { return b.At.Compare(a.At) })
		high := 1
		for _, b := range d.Bins {
			high = max(high, b.Count)
		}
		for i, b := range d.Bins {
			d.Bins[i].Height = (b.Count*98 + high - 1) / high
			d.Bins[i].Y = 124 - d.Bins[i].Height
		}
		for _, n := range r.Neighbors {
			if n.X == nil || n.Y == nil || *n.X < -1 || *n.X > 1 || *n.Y < -1 || *n.Y > 1 {
				return false
			}
			idx := (*n.Y+1)*3 + *n.X + 1
			val, err := diagnosticNumber(n.Return)
			if err != nil || d.Grid[idx].Return != nil {
				return false
			}
			num, _ := new(big.Rat).SetString(n.Return)
			tone := map[int]string{-1: "loss", 0: "flat", 1: "win"}[num.Sign()]
			d.Grid[idx] = plateauCell{*n.X, *n.Y, &val, tone}
		}
	}
	return found
}

func (c *console) strategy(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, "/strategies/")
	id, sub, slash := strings.Cut(rest, "/")
	if !ok || id == "" || id == "." || id == ".." || len(id) > 128 || (slash && sub != "diagnostics.zip") {
		http.NotFound(w, r)
		return
	}
	rows := snapshot(c.files.Fleet, decodeFleet)
	if rows == nil {
		http.NotFound(w, r)
		return
	}
	for _, card := range *rows {
		if card.ID != id {
			continue
		}
		d := drill{Card: card, Path: "/strategies/" + url.PathEscape(id), Nonce: rand.Text()}
		for i := range d.Grid {
			d.Grid[i].X, d.Grid[i].Y = i%3-1, i/3-1
		}
		data := d
		if data.load(c.files.Diagnostics) {
			d = data
		}
		if slash {
			d.download(w)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+d.Nonce+"'; script-src 'nonce-"+d.Nonce+"'; img-src data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		_ = cobaltPage.ExecuteTemplate(w, "strategy", d)
		return
	}
	http.NotFound(w, r)
}

// Only text fields need protection. WireDecimal values are already restricted
// to canonical signed decimal strings, never formulas.
func diagnosticText(s string) string {
	t := strings.TrimLeftFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
	if strings.ContainsAny(s[:len(s)-len(t)], "\t\r\n") || (len(t) > 0 && strings.ContainsAny(t[:1], "=+-@")) {
		return "'" + s
	}
	return s
}

func (d drill) bundle() ([]byte, error) {
	id := diagnosticText(d.Card.ID)
	d.Fills = slices.Clone(d.Fills)
	for i := range d.Fills {
		d.Fills[i].Symbol = diagnosticText(d.Fills[i].Symbol)
	}
	raw, err := json.Marshal(struct {
		Strategy, Mode   string
		At               time.Time
		Equity, Drawdown money.WireDecimal
		Fills            []blotterEntry
		Neighbors        [9]plateauCell
	}{id, d.Card.Mode, d.Card.At, d.Card.Equity, d.Card.Drawdown, d.Fills, d.Grid})
	if err != nil || len(raw) > diagnosticLimit {
		return nil, errors.New("invalid diagnostics")
	}
	var rows bytes.Buffer
	csvOut := csv.NewWriter(&rows)
	if err := csvOut.Write([]string{"strategy", "mode", "time_utc", "symbol", "side", "quantity", "price_usd", "fee_usd", "pnl_usd"}); err != nil {
		return nil, err
	}
	for _, f := range d.Fills {
		pnl := ""
		if f.PnL != nil {
			pnl = f.PnL.String()
		}
		if err := csvOut.Write([]string{id, d.Card.Mode, f.At.Format(time.RFC3339Nano), f.Symbol, f.Side, f.Qty.String(), f.Price.String(), f.Fee.String(), pnl}); err != nil {
			return nil, err
		}
	}
	csvOut.Flush()
	if csvOut.Error() != nil || len(raw)+rows.Len() > diagnosticLimit {
		return nil, errors.New("diagnostics too large")
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, file := range []struct {
		name string
		data []byte
	}{{"strategy.json", raw}, {"fills.csv", rows.Bytes()}} {
		w, err := z.Create(file.name)
		if err != nil {
			return nil, err
		}
		if _, err = w.Write(file.data); err != nil {
			return nil, err
		}
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > diagnosticLimit {
		return nil, errors.New("bundle too large")
	}
	return buf.Bytes(), nil
}

func (d drill) download(w http.ResponseWriter) {
	raw, err := d.bundle()
	if err != nil {
		http.Error(w, "Diagnostics unavailable.", http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="cobalt-diagnostics.zip"`)
	_, _ = w.Write(raw)
}

// Compact removes only insignificant display zeros without converting to float.
func (f blotterEntry) Compact(v money.WireDecimal) string {
	return compactDiagnostic(v.String())
}

func compactDiagnostic(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
func (p plateauCell) Label() string {
	if p.Return == nil {
		return "—"
	}
	return compactDiagnostic(p.Return.String()) + "%"
}
func (d drill) HasFills() bool { return d.Fills != nil }
