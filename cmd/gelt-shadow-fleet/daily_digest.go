package main

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/internal/options"
)

//go:embed manifests/candidates/qualification/*.json
var digestManifests embed.FS

type digestPin struct {
	Candidate string `json:"candidate"`
	SHA       string `json:"sha256"`
	Status    string `json:"status"`
}

func digestPins(files embed.FS) ([]digestPin, error) {
	const dir = "manifests/candidates/qualification"
	pins := map[string]string{
		cappedCoreCandidate:                 cappedCorePin,
		conjunctionCandidate:                conjunctionPin,
		"barbell500-225-225":                qualificationPin,
		"barbell500-volcap-lowvol":          barbellBenchPin,
		"barbell500-volcap-lowvol-invvol":   invVolPin,
		"barbell500-volcap-lowvol-spyscale": spyScalePin,
	}
	entries, err := files.ReadDir(dir)
	if err != nil || len(entries) != len(pins) {
		return nil, errOperator
	}
	var out []digestPin
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), ".json")
		data, err := files.ReadFile(dir + "/" + e.Name())
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		if err != nil || sum != pins[id] {
			return nil, errOperator
		}
		out = append(out, digestPin{id, sum, "NOT_QUALIFIED"})
	}
	return out, nil
}

type digestClock struct {
	Status string `json:"status"`
	Date   string `json:"latest_utc_date,omitempty"`
}
type cryptoClock struct {
	digestClock
	Sleeves int `json:"sleeve_count,omitempty"`
	Fresh   int `json:"fresh_sleeves"`
}
type etfClock struct {
	digestClock
	Holding string `json:"holding,omitempty"`
	Target  string `json:"target,omitempty"`
	Equity  string `json:"equity_usd,omitempty"`
}
type companionClock struct {
	etfClock
	Strategy      string `json:"strategy,omitempty"`
	Qualification string `json:"qualification,omitempty"`
}
type optionsClock struct {
	digestClock
	Roots       []string `json:"roots,omitempty"`
	Quotes      int      `json:"quote_count,omitempty"`
	LatestQuote string   `json:"latest_quote_utc_date,omitempty"`
	Freshness   string   `json:"quote_freshness"`
}
type barbellClock struct {
	etfHeld, cryptoHeld           string
	receiptSHA, etfSHA, cryptoSHA string
	first                         time.Time
	Mode                          string            `json:"mode"`
	Status                        string            `json:"status"`
	AsOf                          time.Time         `json:"as_of,omitzero"`
	State                         string            `json:"state,omitempty"`
	Equity                        money.WireDecimal `json:"equity,omitzero"`
	NetUSD                        money.WireDecimal `json:"net_usd,omitzero"`
	NetReturnPct                  money.WireDecimal `json:"net_return_pct,omitzero"`
	MaxDDPct                      money.WireDecimal `json:"max_dd_pct,omitzero"`
	Breaker                       string            `json:"breaker_state,omitempty"`
}

type lifecycleSummary struct {
	Status string        `json:"status"`
	AsOf   time.Time     `json:"as_of,omitzero"`
	Books  []bookSummary `json:"books,omitempty"`
}
type bookSummary struct {
	Mode        string `json:"mode"`
	State       string `json:"state"`
	Action      string `json:"action"`
	Transitions int    `json:"transition_count"`
}
type auditSummary struct {
	Status    string       `json:"status"`
	Terms     string       `json:"contract_terms_status,omitempty"`
	Aggregate *auditTotals `json:"aggregate,omitempty"`
}
type auditTotals struct {
	Captures            int                `json:"captures"`
	Quotes              int                `json:"quotes"`
	RejectedStale       int                `json:"rejected_stale"`
	UnverifiedQuotes    int                `json:"unverified_contract_quotes"`
	EligibleDebitPairs  int                `json:"eligible_debit_pairs"`
	EligibleCreditPairs int                `json:"eligible_credit_pairs"`
	Median              *money.WireDecimal `json:"median_spread_drag_bps"`
	P90                 *money.WireDecimal `json:"p90_spread_drag_bps"`
}
type comparisonSummary struct {
	Status string                  `json:"status"`
	Terms  string                  `json:"contract_terms_status,omitempty"`
	Cash   money.Decimal           `json:"initial_cash_usd,omitzero"`
	Stress []options.FeeComparison `json:"fee_stress,omitempty"`
}
type morningDigest struct {
	Lifecycle     lifecycleSummary  `json:"barbell_lifecycle"`
	Audit         auditSummary      `json:"options_audit"`
	Comparison    comparisonSummary `json:"options_compare"`
	Tier3Locked   bool              `json:"tier3_locked"`
	Route         string            `json:"route"`
	Crypto        cryptoClock       `json:"crypto"`
	ETF           etfClock          `json:"etf"`
	LowVol        companionClock    `json:"etf_lowvol"`
	Options       optionsClock      `json:"options"`
	Watch         *int              `json:"active_watch_count,omitempty"`
	Disclaimer    string            `json:"disclaimer"`
	Unlock        string            `json:"options_live_unlock_usd"`
	Qualification []digestPin       `json:"qualification"`
	Barbell       [2]barbellClock   `json:"barbell_forward"`
	Companions    *digestCompanions `json:"companions,omitempty"`
	rootInfo      os.FileInfo
}

func dailyDigest(args []string, out io.Writer, now time.Time) error {
	fs := flag.NewFlagSet("daily-digest", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, name := range []string{"op", "shadow-root", "format", "watch-file", "barbell-lifecycle-file", "options-audit-file", "options-compare-file"} {
		fs.Func(name, "", func(v string) error {
			if values[name] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[name] = v
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != "daily-digest" || !slices.Contains([]string{"", "json", "md"}, values["format"]) {
		return errOperator
	}
	report, err := readDigest(values["shadow-root"], values["watch-file"], now.UTC())
	if err != nil {
		return errOperator
	}
	report.loadReceipts(values, now.UTC())
	if err := report.loadCompanions(values["shadow-root"], now.UTC()); err != nil {
		return errOperator
	}
	if values["format"] == "md" {
		_, err = io.WriteString(out, report.markdown())
	} else {
		err = json.NewEncoder(out).Encode(report)
	}
	if err != nil {
		return errOperator
	}
	return nil
}

func (d morningDigest) markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Shadow clocks · UTC\n%s · tier3_locked: true\n\n", d.Route)
	c, e, o := d.Crypto, d.ETF, d.Options
	fmt.Fprintf(&b, "- Crypto — %s %s", c.Status, c.Date)
	if c.Sleeves > 0 {
		fmt.Fprintf(&b, " · %d of %d sleeves fresh", c.Fresh, c.Sleeves)
	}
	fmt.Fprintf(&b, "\n- ETF ($225, 5 bps) — %s %s", e.Status, e.Date)
	if e.Date != "" {
		fmt.Fprintf(&b, " · holding %s → target %s · equity $%s", e.Holding, e.Target, e.Equity)
	}
	fmt.Fprintf(&b, "\n- ETF low-vol ($225, 5 bps) — %s", d.LowVol.Status)
	if l := d.LowVol; l.Date != "" {
		fmt.Fprintf(&b, " %s · %s · holding %s → target %s · equity $%s · %s", l.Date, l.Strategy, l.Holding, l.Target, l.Equity, l.Qualification)
	}
	fmt.Fprintf(&b, "\n- Options — %s %s", o.Status, o.Date)
	if o.Date != "" {
		fmt.Fprintf(&b, " · %s · %d quotes · latest %s", strings.Join(o.Roots, ", "), o.Quotes, o.LatestQuote)
	}
	fmt.Fprintf(&b, " · quote freshness %s\n", o.Freshness)
	for i, book := range d.Barbell {
		fmt.Fprintf(&b, "- Barbell %s — %s", [2]string{"Fixed", "Bounded InvVol"}[i], book.Status)
		if !book.AsOf.IsZero() {
			fmt.Fprintf(&b, " · %s · %s · equity $%s · net $%s (%s%%) · maxDD %s%% · breaker %s",
				book.AsOf.Format(time.DateOnly), book.State, book.Equity, book.NetUSD, book.NetReturnPct, book.MaxDDPct, book.Breaker)
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "- Barbell lifecycle — %s", d.Lifecycle.Status)
	for _, book := range d.Lifecycle.Books {
		fmt.Fprintf(&b, " · %s %s (%d transitions)", book.Mode, book.State, book.Transitions)
	}
	fmt.Fprintf(&b, "\n- Options audit — %s", d.Audit.Status)
	if a := d.Audit.Aggregate; a != nil {
		fmt.Fprintf(&b, " · %s · %d captures · %d quotes · eligible debit %d / credit %d", d.Audit.Terms, a.Captures, a.Quotes, a.EligibleDebitPairs, a.EligibleCreditPairs)
	}
	fmt.Fprintf(&b, "\n- Options comparison — %s %s\n", d.Comparison.Status, d.Comparison.Terms)
	for _, row := range d.Comparison.Stress {
		credit := "UNAVAILABLE"
		if row.Credit != nil {
			credit = "$" + row.Credit.FinalEquity.String()
		}
		fmt.Fprintf(&b, "  - %d× fees · final equity debit $%s / credit %s\n", row.Multiplier, row.Debit.FinalEquity.String(), credit)
	}
	if d.Companions != nil {
		d.Companions.markdown(&b)
	}
	if d.Watch != nil {
		fmt.Fprintf(&b, "- Active watch — %d\n", *d.Watch)
	}
	fmt.Fprintf(&b, "\n%s · Live unlock threshold $%s\n\n## Qualification · SHA-256 verified\n", d.Disclaimer, d.Unlock)
	for _, p := range d.Qualification {
		fmt.Fprintf(&b, "- %s · %s · %s\n", p.Candidate, p.Status, p.SHA)
	}
	return b.String()
}

// Pin the directory before opening any children. Ancestors above the private
// boundary may be shared (e.g. /tmp), but never links or repositories.
func digestChild(parent *os.Root, name string, private bool) (*os.Root, error) {
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || private && (info.Mode() != os.ModeDir|0700 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid()) {
		return nil, errOperator
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, errOperator
	}
	opened, err := child.Stat(".")
	if err == nil && os.SameFile(info, opened) {
		marker, git := child.Lstat(".git")
		_, head := child.Lstat("HEAD")
		// Match the collector for inert markers above the private root.
		outside := errors.Is(git, os.ErrNotExist) || !private && git == nil && emptyGitMarker(child, marker)
		if outside && errors.Is(head, os.ErrNotExist) {
			return child, nil
		}
	}
	_ = child.Close()
	return nil, errOperator
}

func digestRoot(path, boundary string) (*os.Root, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, errOperator
	}
	root, err := os.OpenRoot("/")
	if err != nil {
		return nil, errOperator
	}
	var current string
	for _, part := range strings.Split(path[1:], "/") {
		current += "/" + part
		next, err := digestChild(root, part, current == path || current == boundary || strings.HasPrefix(current, boundary+"/"))
		_ = root.Close()
		if err != nil {
			return nil, errOperator
		}
		root = next
	}
	return root, nil
}

func readDigest(path, watch string, now time.Time) (morningDigest, error) {
	d := morningDigest{Tier3Locked: true, Route: etfshadow.Route, Disclaimer: "indicative ≠ OPRA · Inventory does not establish quote usability", Unlock: "2500.00"}
	d.Lifecycle.Status, d.Audit.Status, d.Comparison.Status = "UNAVAILABLE", "UNAVAILABLE", "UNAVAILABLE"
	d.Crypto.Status, d.ETF.Status, d.Options.Status, d.Options.Freshness = "unavailable", "unavailable", "unavailable", "unavailable"
	d.LowVol.Status = "unavailable"
	root, err := digestRoot(path, path)
	if err != nil {
		return d, err
	}
	defer func() { _ = root.Close() }()
	if d.rootInfo, err = root.Stat("."); err != nil {
		return d, err
	}
	if d.Qualification, err = digestPins(digestManifests); err != nil {
		return d, err
	}
	if watch != "" {
		count, err := digestWatch(path, watch, now.Truncate(24*time.Hour))
		if err != nil {
			return d, err
		}
		d.Watch = &count
	}
	d.Barbell = digestBarbells(root, now)
	var due string
	if sessions, err := etfshadow.Sessions(now); err == nil {
		due = sessions[len(sessions)-1].Format(time.DateOnly)
	}
	for _, name := range []string{"state", "etf-forward", "options-snapshots"} {
		dir, err := digestChild(root, name, true)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return d, err
		}
		switch name {
		case "state":
			err = d.Crypto.load(dir, now)
		case "etf-forward":
			err = d.loadETF(dir, now, due)
		case "options-snapshots":
			err = d.Options.load(dir, now, due)
		}
		_ = dir.Close()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return d, err
		}
	}
	return d, nil
}

func digestBarbells(root *os.Root, now time.Time) [2]barbellClock {
	books := [2]barbellClock{{Mode: "fixed", Status: "UNAVAILABLE"}, {Mode: "invvol", Status: "UNAVAILABLE"}}
	dir, err := digestChild(root, "barbell-forward", true)
	switch {
	case errors.Is(err, os.ErrNotExist):
		// Earlier manual exports used the shadow root itself. Never mix
		// locations or fall back when a scheduled directory is unsafe.
		dir = root
	case err != nil:
		return books
	default:
		defer func() { _ = dir.Close() }()
	}
	for i, name := range []string{fixedForwardName, inverseForwardName} {
		r, raw, err := readBarbellForward(dir, name)
		if err != nil || r.AsOf.After(now) {
			continue
		}
		equity, err := money.Parse(r.Equity.String())
		if err != nil {
			continue
		}
		change := equity.Sub(money.Int(500))
		net, err := money.NewWireDecimal(change, 2)
		if err != nil {
			continue
		}
		pct, err := money.NewWireDecimal(change.Quo(money.Int(5)), 3)
		if err != nil {
			continue
		}
		breaker := "ARMED"
		if r.BreakerTrips == 1 {
			breaker = "TRIPPED"
		}
		books[i] = barbellClock{receiptSHA: fmt.Sprintf("%x", sha256.Sum256(raw)), etfSHA: r.ETFSHA, cryptoSHA: r.CryptoSHA, first: r.CryptoFirstDate,
			etfHeld: r.ETFHeld, cryptoHeld: r.CryptoHeld,
			Mode: r.Mode, Status: r.Status, AsOf: r.AsOf, State: r.State,
			Equity: r.Equity, NetUSD: net, NetReturnPct: pct, MaxDDPct: r.MaxDDPct, Breaker: breaker}
	}
	return books
}

func digestWatch(boundary, path string, today time.Time) (int, error) {
	if filepath.Clean(path) != path || strings.HasPrefix(filepath.Base(path), ".") || strings.HasSuffix(path, ".env") {
		return 0, errOperator
	}
	dir, err := digestRoot(filepath.Dir(path), boundary)
	if err != nil {
		return 0, err
	}
	defer func() { _ = dir.Close() }()
	raw, err := readPrivate(dir, filepath.Base(path), watchLimit)
	if err != nil || !utf8.Valid(raw) {
		return 0, errOperator
	}
	seen := map[string]bool{}
	count := 0
	for line := range strings.Lines(string(raw)) {
		symbol := strings.TrimSpace(line)
		if symbol == "" || strings.HasPrefix(symbol, "#") || seen[symbol] {
			continue
		}
		contract, err := options.ParseOCC(symbol)
		if err != nil || !occSymbol.MatchString(symbol) || len(seen) >= options.MaxWatchSymbols {
			return 0, errOperator
		}
		seen[symbol] = true
		if contract.Expiry.After(today) && !contract.Expiry.After(today.AddDate(0, 0, 45)) {
			count++
		}
	}
	return count, nil
}

var digestSleeveID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// "current" is a publication marker. Never traverse it. Reconstruct a
// sibling name from a UTC close and recheck the marker after the read.
func (c *cryptoClock) load(state *os.Root, now time.Time) error {
	forward, err := digestChild(state, "forward", true)
	if err != nil {
		return err
	}
	defer func() { _ = forward.Close() }()
	marker, err := forward.Readlink("current")
	if err != nil {
		return err
	}
	ts, err := strconv.ParseInt(strings.TrimPrefix(marker, "close-"), 10, 64)
	if err != nil || ts <= 0 || ts%86400 != 0 || marker != fmt.Sprintf("close-%d", ts) {
		return errOperator
	}
	closeAt := time.Unix(ts, 0).UTC()
	if closeAt.After(now) {
		return nil
	}
	dir, err := digestChild(forward, fmt.Sprintf("close-%d", ts), true)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	if _, err := dir.Lstat("fleet.export.json"); err != nil {
		return err
	}
	raw, err := readPrivate(dir, "fleet.export.json", snapshotLimit)
	if err != nil {
		return err
	}
	again, err := forward.Readlink("current")
	if err != nil || again != marker {
		return errOperator
	}
	fields, err := decodeChainPage(raw)
	src, _ := fields["Source"].(map[string]any)
	var doc map[string]json.RawMessage
	var fleet []map[string]json.RawMessage
	if err != nil || fields["Schema"] != "gelt.synthetic.replay.v1" || src["Mode"] != "replay" || fields["Fleet"] != json.Delim('[') || json.Unmarshal(raw, &doc) != nil || json.Unmarshal(doc["Fleet"], &fleet) != nil || len(fleet) == 0 || len(fleet) > 16 {
		return nil
	}
	seen := map[string]bool{}
	fresh := 0
	bar := closeAt.Add(-24 * time.Hour)
	for _, row := range fleet {
		var id, mode, status, stamp string
		var bars int
		if json.Unmarshal(row["strategy_id"], &id) != nil || !digestSleeveID.MatchString(id) || seen[id] ||
			json.Unmarshal(row["mode"], &mode) != nil || mode != "replay" || json.Unmarshal(row["Bars"], &bars) != nil || bars <= 0 ||
			json.Unmarshal(row["bar_ts"], &stamp) != nil || stamp != bar.Format(time.RFC3339) ||
			json.Unmarshal(row["Freshness"], &status) != nil || !slices.Contains([]string{"current", "halted", "gap", "stale"}, status) {
			return nil
		}
		seen[id] = true
		if status == "current" && closeAt.Equal(now.Truncate(24*time.Hour)) {
			fresh++
		}
	}
	c.Date, c.Status, c.Sleeves, c.Fresh = bar.Format(time.DateOnly), "stale", len(seen), fresh
	if fresh == len(seen) {
		c.Status = "current"
	}
	return nil
}

// The ETF publisher emits six books. Require the whole canonical ledger
// before displaying the same $225, 5 bps book as Cobalt.
func (d *morningDigest) loadETF(dir *os.Root, now time.Time, due string) error {
	if _, err := dir.Lstat(forwardName); err != nil {
		return err
	}
	raw, err := readPrivate(dir, forwardName, forwardLimit)
	if err != nil {
		return err
	}
	d.projectETFs(dir, raw, now, due)
	return nil
}

// Once the private read succeeds, bad publication data leaves the clock
// unavailable. It must not suppress other independent summaries.
func (d *morningDigest) projectETFs(dir *os.Root, raw []byte, now time.Time, due string) {
	var primary etfForward
	if json.Unmarshal(raw, &primary) != nil || primary.Schema != forwardSchema {
		return
	}
	canonical, marshalErr := json.Marshal(primary)
	if marshalErr != nil || !bytes.Equal(raw, canonical) {
		return
	}
	d.ETF.project(primary, now, due)
	if d.ETF.Status != "unavailable" {
		d.LowVol = digestCompanion(dir, primary, now, due)
	}
}

// The optional projection cannot invalidate the primary or any other clock.
// readForward applies the publisher's private-file and canonical identity checks.
func digestCompanion(dir *os.Root, primary etfForward, now time.Time, due string) companionClock {
	missing := companionClock{etfClock: etfClock{digestClock: digestClock{Status: "unavailable"}}}
	raw, err := readForward(dir, lowVolName)
	var doc lowVolForward
	if err != nil || raw == nil || json.Unmarshal(raw, &doc) != nil ||
		doc.TapeSHA != primary.TapeSHA || doc.AsOf != primary.AsOf {
		return missing
	}
	var result companionClock
	result.project(doc.etfForward, now, due)
	if result.Date == "" || !balancedETFPair(primary.Books, doc.Books) {
		return missing
	}
	result.Strategy, result.Qualification = doc.Strategy, doc.Status
	return result
}

// A malformed or future ledger cannot supply a clock. Other independent
// publications remain visible.
func (e *etfClock) project(doc etfForward, now time.Time, due string) {
	if !doc.Tier3Locked || doc.Route != etfshadow.Route || doc.Calendar != etfshadow.Calendar ||
		doc.AsOf.After(now) || !snapshotName.MatchString(doc.TapeSHA+".json") || len(doc.Books) != 6 {
		return
	}
	sessions, err := etfshadow.Sessions(doc.AsOf)
	if err != nil {
		return
	}
	last := len(sessions) - 1
	allowed := []string{"", "GLD", "QQQ", "SMH", "TLT", "XLE"}
	seen := map[[2]int64]bool{}
	var selected etfSummary
	for _, b := range doc.Books {
		cap := int64(225)
		if b.Sleeve == money.Int(450) {
			cap = 450
		}
		key := [2]int64{cap, b.BPS}
		if b.Sleeve != money.Int(cap) || !slices.Contains([]int64{5, 10, 15}, b.BPS) || seen[key] ||
			b.Equity.Sign() <= 0 || b.SPYEquity.Sign() <= 0 || !slices.Contains(allowed, b.Held) || !slices.Contains(allowed, b.Target) || b.Target != doc.Books[0].Target {
			return
		}
		seen[key] = true
		if !validDigestDecision(b, sessions) {
			return
		}
		if cap == 225 && b.BPS == 5 {
			selected = b
		}
	}
	e.Date = sessions[last].Format(time.DateOnly)
	e.Holding, e.Target, e.Equity = selected.Held, selected.Target, selected.Equity.Fixed(2)
	if e.Holding == "" {
		e.Holding = "CASH"
	}
	if e.Target == "" {
		e.Target = "CASH"
	}
	if due != "" {
		e.Status = "stale"
		if e.Date == due {
			e.Status = "current"
		}
	}
}

func validDigestDecision(b etfSummary, sessions []time.Time) bool {
	d := b.Latest
	if len(sessions) == 120 {
		return d == nil && b.Held == "" && b.Target == "" && b.Equity == b.Sleeve && b.SPYEquity == b.Sleeve
	}
	i := (len(sessions) - 1) / 5 * 5
	if d == nil || !d.Signal.Equal(sessions[i]) || d.Held != b.Held || d.Target != b.Target || d.Cash.Sign() < 0 {
		return false
	}
	if i+1 == len(sessions) {
		if d.Execution != nil {
			return false
		}
	} else if d.Execution == nil || !d.Execution.Equal(sessions[i+1]) {
		return false
	}
	if d.Held == "" {
		return d.Shares.IsZero() && d.Cash == b.Equity
	}
	return d.Shares.Sign() > 0 && d.Cash.Cmp(b.Equity) < 0
}

// Both six-book grids have already passed the calendar, sleeve, position
// and decision checks. The tape omits closing prices from the publications.
// Reconcile implied marks and buy opens exactly across both strategies.
func balancedETFPair(primary, companion []etfSummary) bool {
	marks := make(map[string]money.Decimal)
	opens := make(map[string]money.Decimal)
	agree := func(prices map[string]money.Decimal, symbol string, value money.Decimal) bool {
		if old, ok := prices[symbol]; ok {
			return old == value
		}
		prices[symbol] = value
		return true
	}
	for _, books := range [][]etfSummary{primary, companion} {
		for _, b := range books {
			if !agree(marks, "SPY", b.SPYEquity.Quo(b.Sleeve)) {
				return false
			}
			d := b.Latest
			if d == nil {
				continue
			}
			if !balancedETFFill(b, d) {
				return false
			}
			if b.Held != "" && !agree(marks, b.Held, b.Equity.Sub(d.Cash).Quo(d.Shares)) {
				return false
			}
			if d.Bought.Sign() > 0 && !agree(opens, b.Held, d.Bought.Quo(d.Shares)) {
				return false
			}
		}
	}
	return true
}

func balancedETFFill(b etfSummary, d *etfshadow.Decision) bool {
	rate := money.Int(b.BPS).Quo(money.Int(10000))
	if d.Sold.Sign() < 0 || d.Bought.Sign() < 0 || d.Fees != d.Sold.Add(d.Bought).Mul(rate) ||
		d.Cash.Add(d.Bought).Add(d.Fees).Cmp(d.Sold) < 0 {
		return false
	}
	if d.Execution == nil {
		return d.Bought.IsZero() && d.Sold.IsZero()
	}
	factor := money.Int(1).Add(rate)
	if b.Held == "" {
		// A requested entry can stay in cash only below the entry floor.
		return d.Bought.IsZero() && (b.Target == "" || d.Cash.Cmp(money.Int(100).Mul(factor)) < 0)
	}
	if b.Held != b.Target {
		return false
	}
	if d.Bought.IsZero() {
		return d.Sold.IsZero()
	}
	debit := d.Bought.Mul(factor)
	return d.Bought.Cmp(money.Int(100)) >= 0 && debit.Cmp(b.Sleeve) <= 0 &&
		(d.Cash.IsZero() || debit == b.Sleeve)
}

// Multiple files can share a UTC date. Count every quoted row on the
// latest date without ordering captures by hash, mtime or provider stamp.
func (o *optionsClock) load(dir *os.Root, now time.Time, due string) error {
	scan, err := dir.Open(".")
	if err != nil {
		return errOperator
	}
	defer func() { _ = scan.Close() }()
	names, err := scan.Readdirnames(257)
	if err != nil && err != io.EOF || len(names) > 256 {
		return errOperator
	}
	remaining := int64(128 << 20)
	var inventory optionsClock
	for _, name := range names {
		if !snapshotName.MatchString(name) {
			return errOperator
		}
		raw, err := readPrivate(dir, name, min(snapshotLimit, remaining))
		if err != nil || fmt.Sprintf("%x.json", sha256.Sum256(raw)) != name {
			return errOperator
		}
		remaining -= int64(len(raw))
		var record chainRecord
		if json.Unmarshal(raw, &record) != nil || record.Feed != "indicative" || len(record.Quotes) == 0 || len(record.Quotes) > 15064 {
			return errOperator
		}
		canonical, err := json.Marshal(record)
		day, parseErr := time.Parse(time.DateOnly, record.Date)
		if err != nil || !bytes.Equal(canonical, raw) || parseErr != nil || day.After(now) {
			return errOperator
		}
		if record.Date > inventory.Date {
			inventory = optionsClock{digestClock: digestClock{"unavailable", record.Date}, Freshness: "unavailable"}
		}
		for i, q := range record.Quotes {
			contract, err := options.ParseOCC(q.Symbol)
			stamp, stampErr := time.Parse(time.RFC3339Nano, q.Timestamp)
			if err != nil || !occSymbol.MatchString(q.Symbol) || i > 0 && q.Symbol <= record.Quotes[i-1].Symbol ||
				!contract.Expiry.After(day) || contract.Expiry.After(day.AddDate(0, 0, 45)) ||
				stampErr != nil || stamp.IsZero() || stamp.UTC().Format(time.RFC3339Nano) != q.Timestamp || stamp.After(now) || stamp.Format(time.DateOnly) > record.Date ||
				!optionPrice.MatchString(q.Bid) || !optionPrice.MatchString(q.Ask) {
				return errOperator
			}
			if record.Date != inventory.Date {
				continue
			}
			if !slices.Contains(inventory.Roots, contract.Root) {
				inventory.Roots = append(inventory.Roots, contract.Root)
			}
			inventory.Quotes++
			date := stamp.Format(time.DateOnly)
			inventory.LatestQuote = max(inventory.LatestQuote, date)
			if date < due {
				inventory.Freshness = "stale"
			}
		}
	}
	if inventory.Date == "" {
		return nil
	}
	slices.Sort(inventory.Roots)
	if due != "" {
		inventory.Status = "stale"
		if inventory.Date >= due && inventory.Freshness != "stale" && len(inventory.Roots) == 3 {
			inventory.Status = "current"
		}
	}
	*o = inventory
	return nil
}

// The three producers publish exactly one json.Marshal value plus LF.
// A missing or invalid publication affects only its own summary.
func digestReceipt(path string, limit int64, dst any) bool {
	name := filepath.Base(path)
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.HasPrefix(name, ".") || name == "HEAD" ||
		strings.Contains(strings.ToUpper(path), "SEALED-HOLDOUT-") || strings.Contains(path, "/gelt-datalake/") {
		return false
	}
	root, err := etfPrivateRoot(filepath.Dir(path))
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	before, err := root.Lstat(name)
	if err != nil {
		return false
	}
	raw, err := readPrivate(root, name, limit)
	if err != nil || !auditUnchanged(root, name, before) || json.Unmarshal(raw, dst) != nil {
		return false
	}
	canonical, err := json.Marshal(dst)
	return err == nil && bytes.Equal(raw, append(canonical, '\n'))
}

func (d *morningDigest) loadReceipts(values map[string]string, now time.Time) {
	var l barbellAudit
	if digestReceipt(values["barbell-lifecycle-file"], benchMaxBytes, &l) && d.validLifecycle(l, now) {
		d.Lifecycle = lifecycleSummary{Status: l.Qualification, AsOf: l.AsOf}
		for _, b := range l.Books {
			d.Lifecycle.Books = append(d.Lifecycle.Books, bookSummary{b.Mode, b.State, b.Action, len(b.Transitions)})
		}
	}
	var a options.CorpusAudit
	if digestReceipt(values["options-audit-file"], forwardLimit, &a) &&
		validOptionHeader(a.Tier3Locked, a.Route, a.Qualification, a.OptionsLiveUnlockUSD, a.Feed, a.Disclaimer, a.ContractTermsStatus, a.CloseDTE) &&
		validCorpus(a) {
		s := a.Aggregate
		totals := auditTotals{Captures: s.Captures, Quotes: s.Quotes, RejectedStale: s.RejectedStale, UnverifiedQuotes: s.UnverifiedQuotes,
			EligibleDebitPairs: s.EligibleDebitPairs, EligibleCreditPairs: s.EligibleCreditPairs}
		// Only the display percentiles may recur. Match the Cobalt basis-point scale.
		if s.MedianSpreadBPS != nil {
			m, errM := money.NewWireDecimal(*s.MedianSpreadBPS, 2)
			p, errP := money.NewWireDecimal(*s.P90SpreadBPS, 2)
			if errM == nil && errP == nil {
				totals.Median, totals.P90 = &m, &p
			}
		}
		if s.MedianSpreadBPS == nil || totals.Median != nil {
			d.Audit = auditSummary{a.Qualification, a.ContractTermsStatus, &totals}
		}
	}
	var c options.StrategyComparison
	if digestReceipt(values["options-compare-file"], forwardLimit, &c) &&
		validOptionHeader(c.Tier3Locked, c.Route, c.Qualification, c.OptionsLiveUnlockUSD, c.Feed, c.Disclaimer, c.ContractTermsStatus, c.CloseDTE) &&
		validComparison(c, now) {
		d.Comparison = comparisonSummary{c.Qualification, c.ContractTermsStatus, c.InitialCash, c.FeeStress}
	}
}

func (d morningDigest) validLifecycle(l barbellAudit, now time.Time) bool {
	if l.Schema != "gelt.barbell.lifecycle.v1" || !l.Tier3Locked || l.Route != d.Route || l.Qualification != "NOT_QUALIFIED" ||
		!l.AsOf.Equal(now.Truncate(24*time.Hour)) || l.AsOf.Location() != time.UTC || len(l.Books) != 2 ||
		!snapshotName.MatchString(l.ETFSHA+".json") || !snapshotName.MatchString(l.CryptoSHA+".json") ||
		l.ETFSHA == l.CryptoSHA || l.Books[0].ReceiptSHA == l.Books[1].ReceiptSHA {
		return false
	}
	for i, b := range l.Books {
		f := d.Barbell[i]
		if b.Mode != f.Mode || !b.Verified || !b.Tier3Locked || b.Route != d.Route || b.Qualification != l.Qualification ||
			!snapshotName.MatchString(b.ReceiptSHA+".json") || b.Transitions == nil ||
			f.receiptSHA != "" && (f.receiptSHA != b.ReceiptSHA || f.etfSHA != l.ETFSHA || f.cryptoSHA != l.CryptoSHA || !f.AsOf.Equal(l.AsOf)) {
			return false
		}
		state, hard := "SHADOW", false
		var last time.Time
		for _, step := range b.Transitions {
			at, err := time.Parse(time.DateOnly, step.Date)
			if err != nil || !at.After(last) || !at.Before(l.AsOf) || !at.After(f.first) || step.From != state || hard {
				return false
			}
			switch {
			case step.Reason == "HARD_BREAKER" && step.To == "DEMOTED":
				hard = true
			case step.Reason == "DRAWDOWN_DECAY" && state == "SHADOW" && step.To == "DEMOTED" && (last.IsZero() || at.Sub(last) >= 5*24*time.Hour):
			case step.Reason == "PEAK_RECOVERED" && state == "DEMOTED" && step.To == "COOLDOWN":
			case step.Reason == "COOLDOWN_COMPLETE" && state == "COOLDOWN" && step.To == "SHADOW":
			case step.Reason == "COOLDOWN_RESET" && state == "COOLDOWN" && step.To == "DEMOTED":
			default:
				return false
			}
			if state == "COOLDOWN" && at.Sub(last) != 24*time.Hour {
				return false
			}
			state, last = step.To, at
		}
		action := map[string]string{"SHADOW": "OBSERVE", "DEMOTED": "DEMOTED_TO_SHADOW", "COOLDOWN": "COOLDOWN"}
		if state != b.State || b.Action != action[state] || state == "COOLDOWN" && !last.AddDate(0, 0, 1).Equal(l.AsOf) ||
			f.receiptSHA != "" && (hard != (f.Breaker == "TRIPPED") || f.State == "warmup" && len(b.Transitions) != 0) {
			return false
		}
	}
	return true
}

func validOptionHeader(locked bool, route, qualification, unlock, feed, disclaimer, terms string, dte int) bool {
	return locked && route == "ROUTE_SHADOW_ONLY" && qualification == "NOT_QUALIFIED" && unlock == "2500.00" &&
		feed == "indicative" && disclaimer == "Indicative != OPRA" && dte >= 2 && dte < 45 &&
		(terms == "VERIFIED_STANDARD_CONTRACTS" || terms == "UNVERIFIED_CONTRACT_TERMS")
}

func validCorpus(r options.CorpusAudit) bool {
	a := r.Aggregate
	if len(r.Roots) != 3 || a.Captures < 1 || a.Captures > 256 || a.Quotes < 2*a.Captures ||
		(a.UnverifiedQuotes == 0) != (r.ContractTermsStatus == "VERIFIED_STANDARD_CONTRACTS") || !validCorpusStats(a) {
		return false
	}
	var total options.CorpusStats
	var medians, p90s []money.Decimal
	for _, name := range []string{"SPY", "QQQ", "IBIT"} {
		s := r.Roots[name]
		if s == nil || s.Captures < 0 || s.Captures > a.Captures || !validCorpusStats(*s) {
			return false
		}
		if s.MedianSpreadBPS != nil {
			medians = append(medians, *s.MedianSpreadBPS)
			p90s = append(p90s, *s.P90SpreadBPS)
		}
		total.Captures += s.Captures
		total.Quotes += s.Quotes
		total.RejectedZero += s.RejectedZero
		total.RejectedCrossed += s.RejectedCrossed
		total.RejectedStale += s.RejectedStale
		total.UnverifiedQuotes += s.UnverifiedQuotes
		total.DebitCandidates += s.DebitCandidates
		total.CreditCandidates += s.CreditCandidates
		total.EligibleDebitPairs += s.EligibleDebitPairs
		total.EligibleCreditPairs += s.EligibleCreditPairs
	}
	// Both the pooled median and nearest-rank p90 must lie between
	// the corresponding extremes of roots with usable quotes.
	inRange := func(value *money.Decimal, roots []money.Decimal) bool {
		if len(roots) == 0 {
			return value == nil
		}
		slices.SortFunc(roots, money.Decimal.Cmp)
		return value != nil && value.Cmp(roots[0]) >= 0 && value.Cmp(roots[len(roots)-1]) <= 0
	}
	if total.Captures < a.Captures || !inRange(a.MedianSpreadBPS, medians) || !inRange(a.P90SpreadBPS, p90s) {
		return false
	}
	total.Captures = a.Captures
	a.MedianSpreadBPS, a.P90SpreadBPS = nil, nil
	return total == a
}

func validCorpusStats(s options.CorpusStats) bool {
	const maxQuotes = 15064
	if s.Quotes < s.Captures || s.Quotes > s.Captures*maxQuotes {
		return false
	}
	for _, n := range []int{s.UnverifiedQuotes, s.RejectedZero, s.RejectedCrossed, s.RejectedStale} {
		if n < 0 || n > s.Quotes {
			return false
		}
	}
	usable := s.Quotes - s.RejectedZero - s.RejectedCrossed - s.RejectedStale
	// Pairs must come from a single capture. Reserve at least one quote
	// per remaining capture before maximizing the current capture's pairs.
	maxPairs := func(count int) int64 {
		var pairs int64
		left := s.Quotes
		for k := s.Captures; k > 0 && count > 1; k-- {
			n := min(count, maxQuotes, left-k+1)
			pairs += int64(n) * int64(n-1) / 2
			left -= n
			count -= n
		}
		return pairs
	}
	for _, pair := range [][2]int{{s.DebitCandidates, s.EligibleDebitPairs}, {s.CreditCandidates, s.EligibleCreditPairs}} {
		n, eligible := pair[0], pair[1]
		if eligible < 0 || eligible > n || int64(n) > maxPairs(usable) || int64(eligible) > maxPairs(min(usable, s.Quotes-s.UnverifiedQuotes)) ||
			s.UnverifiedQuotes == 0 && n != eligible {
			return false
		}
	}
	m, p := s.MedianSpreadBPS, s.P90SpreadBPS
	if usable == 0 {
		return m == nil && p == nil
	}
	return usable > 0 && m != nil && p != nil && m.Sign() >= 0 && m.Cmp(*p) <= 0 && p.Cmp(money.Int(10000)) < 0 && (usable > 1 || *m == *p)
}

func validComparison(c options.StrategyComparison, now time.Time) bool {
	n := len(c.Observations)
	if n < 2 || n > 256 || len(c.Spots) < 1 || len(c.Spots) > 3 || len(c.FeeStress) != 3 || c.CooldownSessions < 1 ||
		c.InitialCash.Sign() <= 0 || c.InitialCash.Cmp(money.Int(250)) > 0 || !optionPrice.MatchString(c.InitialCash.String()) {
		return false
	}
	for root, spot := range c.Spots {
		if !optionRoot(root) || spot.Sign() <= 0 || !optionPrice.MatchString(spot.String()) {
			return false
		}
	}
	records := make([]options.Snapshot, n)
	seen := map[string]bool{}
	for i, o := range c.Observations {
		if !snapshotName.MatchString(o.Snapshot) || seen[o.Snapshot] || o.At.Location() != time.UTC || o.At.After(now) ||
			i > 0 && o.At.Truncate(24*time.Hour).Sub(records[i-1].At.Truncate(24*time.Hour)) != 24*time.Hour {
			return false
		}
		seen[o.Snapshot] = true
		records[i].At = o.At
	}
	if !options.ConsecutiveSnapshotSessions(records) {
		return false
	}
	for i, row := range c.FeeStress {
		if row.Multiplier != i+1 || !optionPrice.MatchString(row.Fee.String()) || row.Fee != c.FeeStress[0].Fee.Mul(money.Int(int64(i+1))) ||
			row.Fee.Mul(money.Int(4)).Cmp(c.InitialCash) >= 0 || (row.Credit != nil) != (c.ContractTermsStatus == "VERIFIED_STANDARD_CONTRACTS") ||
			!validStrategy(c, row.Fee, row.Debit) || row.Credit != nil && !validStrategy(c, row.Fee, *row.Credit) {
			return false
		}
	}
	return true
}

func validStrategy(c options.StrategyComparison, fee money.Decimal, r options.StrategyResult) bool {
	if len(r.Cycles) != len(c.Spots) {
		return false
	}
	cycles := 0
	for root, count := range r.Cycles {
		if _, ok := c.Spots[root]; !ok || count < 0 || count > len(c.Observations)/2 ||
			count > 1 && c.CooldownSessions > (len(c.Observations)-2*count)/(count-1) {
			return false
		}
		cycles += count
	}
	for _, v := range []money.Decimal{r.PeakCommitted, r.Fees, r.Realized, r.FinalEquity} {
		if !optionPrice.MatchString(v.Abs().String()) {
			return false
		}
	}
	return r.PeakCommitted.Sign() >= 0 && r.PeakCommitted.Cmp(c.InitialCash) <= 0 && r.FinalEquity.Sign() >= 0 &&
		r.Fees == fee.Mul(money.Int(int64(4*cycles))) && r.FinalEquity == c.InitialCash.Add(r.Realized) &&
		(cycles == 0 && r.PeakCommitted.IsZero() && r.Realized.IsZero() || cycles > 0 && r.PeakCommitted.Cmp(fee.Mul(money.Int(4))) > 0)
}
