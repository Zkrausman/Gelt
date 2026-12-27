package server

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"gelt/internal/money"
	"gelt/internal/router"
)

// Allow room for the full publication and long exact return ratios.
const manifestBoardLimit = 256 << 10

type manifestBoard struct {
	Status        string        `json:"status"`
	Tier3Locked   bool          `json:"tier3_locked"`
	Route         string        `json:"route"`
	Qualification string        `json:"qualification"`
	OwnerFloor    string        `json:"owner_btc_floor"`
	Rows          []manifestRow `json:"rows,omitempty"`
}

type manifestRow struct {
	tuple       manifestTuple
	Conjunction bool                     `json:"conjunction,omitempty"`
	Candidate   string                   `json:"candidate"`
	Allocator   string                   `json:"allocator"`
	Plateau     string                   `json:"plateau,omitempty"`
	Enforce     bool                     `json:"enforce_breaker"`
	Venues      map[string]manifestScore `json:"venues"`
}

type manifestScore struct {
	exact      manifestRank
	Rank       int                    `json:"rank"`
	Evaluation string                 `json:"evaluation"`
	Runs       map[string]manifestRun `json:"runs"`
}

type manifestRun struct {
	Net   money.WireDecimal `json:"net_return_pct"`
	DD    money.WireDecimal `json:"max_dd_pct"`
	Trips money.WireDecimal `json:"breaker_trips"`
}

// Mirror readBench's owner, single-link, mode and identity checks. Rewalk
// from / after reading to reject a replaced parent directory as well.
func readManifestBoard(path string) []byte {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path ||
		strings.Contains(strings.ToUpper(path), "SEALED-HOLDOUT-") || strings.Contains(path, "/gelt-datalake/") {
		return nil
	}
	dir, name := exportJournal(filepath.Dir(path)), filepath.Base(path)
	root := dir.open()
	if root == nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	before, err := root.Lstat(name)
	if err != nil || !clockPrivate(before, 0600) || before.Size() <= 0 || before.Size() > manifestBoardLimit {
		return nil
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !clockPrivate(opened, 0600) || !clockUnchanged(before, opened) {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, opened.Size()+1))
	if err != nil || int64(len(raw)) != opened.Size() || !utf8.Valid(raw) {
		return nil
	}
	current := dir.open()
	if current == nil {
		return nil
	}
	defer func() { _ = current.Close() }()
	after, err := current.Lstat(name)
	if err != nil || !clockPrivate(after, 0600) || !clockUnchanged(opened, after) {
		return nil
	}
	return raw
}

// Require the producer's exact keys. In particular, null must never turn
// into a zero count, a disabled breaker or a false holdout flag.
func manifestFields(raw []byte, fields map[string]any) bool {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || len(obj) != len(fields) {
		return false
	}
	for key, dst := range fields {
		value := obj[key]
		if len(value) == 0 || string(value) == "null" || json.Unmarshal(value, dst) != nil {
			return false
		}
	}
	return true
}

func manifestLeaderboard(path string) manifestBoard {
	view := manifestBoard{Status: "UNAVAILABLE", Tier3Locked: true, Route: router.ShadowOnly,
		Qualification: "NOT_QUALIFIED", OwnerFloor: router.OwnerBTCFloor}
	raw := readManifestBoard(path)
	var schema, split, status, route, digest string
	var locked, holdout bool
	var venues []string
	var rows []json.RawMessage
	var tapes map[string]json.RawMessage
	if len(raw) == 0 || !uniquePublication(raw) {
		return view
	}
	var plateau json.RawMessage
	fields := map[string]any{
		"schema": &schema, "split": &split, "status": &status, "route": &route,
		"tier3_locked": &locked, "holdout_materialized": &holdout, "evaluator_sha256": &digest,
		"venue_order": &venues, "rows": &rows, "tapes": &tapes,
	}
	if !manifestFields(raw, fields) {
		fields["plateau"] = &plateau
		if !manifestFields(raw, fields) {
			return view
		}
	}
	if schema != "gelt.barbell.comparison.v1" || split != "trainval" || status != view.Qualification ||
		route != view.Route || !locked || holdout || !tapeDigest.MatchString(digest) ||
		!slices.Equal(venues, []string{"coinbase", "alpaca"}) || !validManifestTapes(tapes) {
		return view
	}
	if results := manifestResults(rows, venues); results != nil {
		// Reproducible Batch 31/32 evaluator build pinned in FLEET-771.
		const plateauEvaluator = "3ee96f0e6651c893f9c8c1c553f45b6d678510c2138942804051e3ae12b8bf9b"
		if plateau != nil && (!slices.Contains([]int{19, 23}, len(results)) || digest != plateauEvaluator ||
			!verifyManifestPlateau(plateau, rows, tapes, results)) {
			return view
		}
		view.Status, view.Rows = "AVAILABLE", results
	}
	return view
}

// The Batch 31 grid covers only the original VolCap center. Bind the
// publication to that evidence and the exact reference inputs and scores.
// Ranks may change when the comparison adds unrelated manifests.
func verifyManifestPlateau(meta json.RawMessage, rows []json.RawMessage, tapes map[string]json.RawMessage, results []manifestRow) bool {
	const source = "0d1922bc0fec06e99dd1820c3b85e5fc107ba30d6962f3c2ebaac3e57bca81c0"
	const binding = "5cf77f6e9d4acf1c2c44a61e83212858704e80750d826cb2c9875ca9bf7b08a7"
	var candidate, digest string
	var passed, neighbors int
	var verified bool
	if !manifestFields(meta, map[string]any{
		"candidate": &candidate, "source_sha256": &digest, "verified": &verified,
		"passed_neighbors": &passed, "neighbors": &neighbors,
	}) || !verified || digest != source || candidate != "barbell500-120d-volcap-invvol" || passed != 26 || neighbors != 26 {
		return false
	}
	for i, row := range results {
		if row.Candidate != candidate {
			continue
		}
		// Canonicalize the already validated objects without rounding ratios
		// or depending on whitespace and JSON key order.
		raw, err := json.Marshal([]any{tapes, rows[i]})
		if err != nil {
			return false
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var pair [2]map[string]any
		if decoder.Decode(&pair) != nil {
			return false
		}
		venues, _ := pair[1]["venues"].(map[string]any)
		for _, value := range venues {
			score, _ := value.(map[string]any)
			delete(score, "rank")
		}
		canonical, err := json.Marshal(pair)
		sum := sha256.Sum256(canonical)
		if err != nil || hex.EncodeToString(sum[:]) != binding {
			return false
		}
		results[i].Plateau = "26/26"
		return true
	}
	return false
}

func validManifestTapes(tapes map[string]json.RawMessage) bool {
	const utc = "2006-01-02T15:04:05Z"
	if len(tapes) != 3 {
		return false
	}
	for _, key := range []string{"etf", "coinbase", "alpaca"} {
		var first, last, digest string
		var sessions int
		if !manifestFields(tapes[key], map[string]any{
			"first_utc": &first, "last_utc": &last, "sha256": &digest, "sessions": &sessions,
		}) || !tapeDigest.MatchString(digest) || sessions < 1 || first > last || last >= "2025-09-11T00:00:00Z" {
			return false
		}
		for _, stamp := range []string{first, last} {
			if _, err := time.Parse(utc, stamp); err != nil || len(stamp) != len(utc) {
				return false
			}
		}
	}
	return true
}

type manifestTuple struct{ etf, crypto, allocator string }

// Append in publication order so each supported prefix is a complete registry.
var manifestTuples = []manifestTuple{
	{"macro6_120d", "donchian_55_20", "fixed"},
	{"macro6_120d", "volcap_55_20", "fixed"},
	{"macro6_lowvol_60", "volcap_55_20", "fixed"},
	{"macro6_lowvol_60", "volcap_55_20", "invvol"},
	{"macro6_lowvol_60", "volcap_55_20", "spyscale"},
	{"macro6_trend200", "volcap_55_20", "fixed"},
	{"macro6_trend200", "volcap_55_20", "invvol"},
	{"macro6_skew252_monthly", "volcap_55_20", "fixed"},
	{"macro6_skew252_monthly", "volcap_55_20", "invvol"},
	{"macro6_120d", "volcap_55_20", "invvol"},
	{"macro6_120d", "donchian_55_20", "invvol"},
	{"macro6_120d", "volcap_55_20", "fixed_25bp"},
	{"macro6_lowvol_60", "volcap_55_20", "fixed_25bp"},
	{"macro6_monthmin_veto", "volcap_55_20", "fixed"},
	{"macro6_monthmin_veto", "volcap_55_20", "invvol"},
	{"macro6_120d", "signedvar_55_20", "invvol"},
	{"macro6_120d", "signedvar_55_20", "fixed_25bp"},
	{"macro6_lowvol_60", "signedvar_55_20", "invvol"},
	{"macro6_lowvol_60", "signedvar_55_20", "fixed_25bp"},
	{"macro6_120d", "signedvar_volcap_55_20", "invvol"},
	{"macro6_120d", "signedvar_volcap_55_20", "fixed_25bp"},
	{"macro6_lowvol_60", "signedvar_volcap_55_20", "invvol"},
	{"macro6_lowvol_60", "signedvar_volcap_55_20", "fixed_25bp"},
}

var manifestNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+|/[1-9][0-9]*)?$`)

// Accept printable candidate labels. Keep path components
// out of the projection and allow dots in the producer's JSON basenames.
func manifestLabel(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsAny(s, `/\`) &&
		strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func manifestResults(rows []json.RawMessage, venues []string) []manifestRow {
	if !slices.Contains([]int{7, 9, 11, 15, 19, 23}, len(rows)) {
		return nil
	}
	results := make([]manifestRow, len(rows))
	seen := map[manifestTuple]bool{}
	names, candidates := map[string]bool{}, map[string]bool{}
	ranks := map[string][]manifestRank{}
	for i, raw := range rows {
		row := &results[i]
		var tuple manifestTuple
		var name, digest string
		var scores map[string]json.RawMessage
		if !manifestFields(raw, map[string]any{
			"candidate": &row.Candidate, "manifest": &name, "manifest_sha256": &digest,
			"etf_variant": &tuple.etf, "crypto_variant": &tuple.crypto, "allocator": &tuple.allocator,
			"enforce_breaker": &row.Enforce, "venues": &scores,
		}) || !slices.Contains(manifestTuples[:len(rows)], tuple) || seen[tuple] ||
			!manifestLabel(row.Candidate) || !manifestLabel(strings.TrimSuffix(name, ".json")) ||
			!strings.HasSuffix(name, ".json") || names[name] || candidates[row.Candidate] ||
			!tapeDigest.MatchString(digest) || len(scores) != len(venues) {
			return nil
		}
		seen[tuple], names[name], candidates[row.Candidate] = true, true, true
		row.tuple = tuple
		row.Conjunction = tuple.crypto == "signedvar_volcap_55_20"
		row.Allocator = tuple.allocator
		row.Venues = make(map[string]manifestScore)
		for _, venue := range venues {
			score, rank, ok := decodeManifestScore(scores[venue], tuple.allocator)
			if !ok || (venue == "coinbase" && score.Rank != i+1) {
				return nil
			}
			score.exact = rank
			row.Venues[venue] = score
			rank.name = name
			ranks[venue] = append(ranks[venue], rank)
		}
	}
	for _, list := range ranks {
		slices.SortFunc(list, compareManifestRank)
		for i, key := range list {
			if key.rank != i+1 {
				return nil
			}
		}
	}
	return results
}

// Verify manifest_runner.rank_key with unrounded 2x percentage points.
type manifestRank struct {
	name        string
	rank, trips int
	failed      bool
	net, dd     *big.Rat
}

func compareManifestRank(a, b manifestRank) int {
	if a.failed != b.failed {
		if a.failed {
			return 1
		}
		return -1
	}
	return cmp.Or(b.net.Cmp(a.net), a.dd.Cmp(b.dd), cmp.Compare(a.trips, b.trips), cmp.Compare(a.name, b.name))
}

func decodeManifestScore(raw []byte, allocator string) (manifestScore, manifestRank, bool) {
	var score manifestScore
	var key manifestRank
	var profile, digest string
	var runs map[string]json.RawMessage
	want := "legacy_etf_5_5_crypto_15_25_bp"
	if allocator == "invvol" || allocator == "fixed_25bp" {
		want = "batch23_etf_5_5_crypto_25_25_bp"
	}
	if !manifestFields(raw, map[string]any{
		"cost_profile": &profile, "report_sha256": &digest, "evaluation": &score.Evaluation,
		"rank": &score.Rank, "runs": &runs,
	}) || profile != want || !tapeDigest.MatchString(digest) || len(runs) != 3 ||
		(score.Evaluation != "EVALUATED" && score.Evaluation != "FAIL") {
		return score, key, false
	}
	score.Runs = make(map[string]manifestRun)
	for _, tier := range []string{"1x", "2x", "3x"} {
		run, rank, ok := decodeManifestRun(runs[tier])
		if !ok {
			return score, key, false
		}
		score.Runs[tier] = run
		if tier == "2x" {
			key = rank
		}
	}
	key.rank, key.failed = score.Rank, score.Evaluation == "FAIL"
	return score, key, true
}

func manifestPercent(s string) (*big.Rat, money.WireDecimal, bool) {
	if len(s) > 4096 || !manifestNumber.MatchString(s) {
		return nil, money.WireDecimal{}, false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, money.WireDecimal{}, false
	}
	wire, err := money.ParseWireDecimal(r.FloatString(2))
	return r, wire, err == nil
}

func decodeManifestRun(raw []byte) (manifestRun, manifestRank, bool) {
	var run manifestRun
	var key manifestRank
	var net, dd string
	var hard, peak int
	if !manifestFields(raw, map[string]any{
		"net_return_pct": &net, "max_dd_pct": &dd, "breaker_trips": &key.trips, "hard": &hard, "peak": &peak,
	}) || hard < 0 || peak < 0 || key.trips < max(hard, peak) || key.trips > 100000 || key.trips > hard+peak {
		return run, key, false
	}
	var ok bool
	// The runner requires at least $50 of the $500 starting equity.
	key.net, run.Net, ok = manifestPercent(net)
	if !ok || key.net.Cmp(big.NewRat(-90, 1)) < 0 {
		return run, key, false
	}
	key.dd, run.DD, ok = manifestPercent(dd)
	if !ok || key.dd.Sign() < 0 || key.dd.Cmp(big.NewRat(100, 1)) > 0 {
		return run, key, false
	}
	run.Trips, ok = manifestCount(key.trips, 0)
	return run, key, ok
}

func manifestCount(count, scale int) (money.WireDecimal, bool) {
	trips, err := money.NewWireDecimal(money.Int(int64(count)), scale)
	if err != nil {
		return money.WireDecimal{}, false
	}
	return trips, true
}

// ConjunctionBench compares the Coinbase 2× leader to matched controls.
// The same tuple can have a different rank on Alpaca.
type ConjunctionBench struct {
	ETF       string                                 `json:"etf_variant"`
	Allocator string                                 `json:"allocator"`
	Leader    string                                 `json:"leader_venue"`
	Tier      string                                 `json:"fee_tier"`
	Venues    map[string]map[string]ConjunctionScore `json:"venues"`
}

// ConjunctionScore differences are conjunction minus this row, in percentage points.
type ConjunctionScore struct {
	Rank       int               `json:"rank"`
	Evaluation string            `json:"evaluation"`
	Net        money.WireDecimal `json:"net_pct"`
	DD         money.WireDecimal `json:"max_dd_pct"`
	NetDelta   money.WireDecimal `json:"conjunction_minus_net_pp"`
	DDDelta    money.WireDecimal `json:"conjunction_minus_dd_pp"`
}

// ReadConjunctionBench shares the console's private read, tuple and exact
// rank checks. Never match a control by a user-defined candidate label.
func ReadConjunctionBench(path string) *ConjunctionBench {
	board := manifestLeaderboard(path)
	if len(board.Rows) != 23 || !board.Rows[0].Conjunction || board.Rows[0].Venues["coinbase"].Evaluation != "EVALUATED" {
		return nil
	}
	lead := board.Rows[0]
	result := &ConjunctionBench{ETF: lead.tuple.etf, Allocator: lead.Allocator, Leader: "coinbase", Tier: "2x",
		Venues: map[string]map[string]ConjunctionScore{"coinbase": {}, "alpaca": {}}}
	keys := map[string]string{"volcap_55_20": "volcap", "signedvar_55_20": "signedvar", "signedvar_volcap_55_20": "conjunction"}
	for _, row := range board.Rows {
		key := keys[row.tuple.crypto]
		if key == "" || row.tuple.etf != result.ETF || row.Allocator != result.Allocator {
			continue
		}
		if !row.Enforce {
			return nil
		}
		for venue, score := range row.Venues {
			top, current := lead.Venues[venue].exact, score.exact
			comparison := ConjunctionScore{Rank: score.Rank, Evaluation: score.Evaluation}
			// Subtract before formatting, including for recurring fractions.
			for _, pair := range []struct {
				value *big.Rat
				wire  *money.WireDecimal
			}{
				{current.net, &comparison.Net}, {current.dd, &comparison.DD},
				{new(big.Rat).Sub(top.net, current.net), &comparison.NetDelta},
				{new(big.Rat).Sub(top.dd, current.dd), &comparison.DDDelta},
			} {
				text := pair.value.FloatString(18)
				if text == "-0.000000000000000000" {
					text = text[1:]
				}
				wire, err := money.ParseWireDecimal(text)
				if err != nil {
					return nil
				}
				*pair.wire = wire
			}
			result.Venues[venue][key] = comparison
		}
	}
	if len(result.Venues["coinbase"]) != 3 || len(result.Venues["alpaca"]) != 3 {
		return nil
	}
	return result
}
