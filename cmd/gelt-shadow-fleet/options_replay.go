package main

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
)

const optionsReplayOp = "replay-options-snapshots"

const optionsPortfolioOp = "replay-options-portfolio"

// Reserve the options modes with dedicated parsers before the legacy
// operator can consume flags as values. Mixed invocations fail parsing.
func optionsReplayRequested(args []string) bool {
	return requestedOptionsOp(args, optionsReadinessOp) || requestedOptionsOp(args, optionsFrontierOp) || observedCollectionRequested(args) ||
		requestedOptionsOp(args, optionsReplayOp) || requestedOptionsOp(args, optionsWatchOp) ||
		requestedOptionsOp(args, optionsPortfolioOp) || requestedOptionsOp(args, optionsCompareOp) || requestedOptionsOp(args, optionsViabilityOp)
}

func requestedOptionsOp(args []string, op string) bool {
	for i, arg := range args {
		name, value, inline := strings.Cut(arg, "=")
		if name != "-op" && name != "--op" {
			continue
		}
		if !inline && i+1 < len(args) {
			value = args[i+1]
		}
		if value == op {
			return true
		}
	}
	return false
}

func replayOptionsSnapshots(args []string, out io.Writer) error {
	if requestedOptionsOp(args, optionsReadinessOp) {
		return auditOptionsReadiness(args, out)
	}
	if requestedOptionsOp(args, optionsFrontierOp) {
		return evaluateOptionsFrontier(args, out)
	}
	if requestedOptionsOp(args, optionsViabilityOp) {
		return evaluateOptionsViability(args, out)
	}
	if observedCollectionRequested(args) {
		return observedCollection(args, out, nil, time.Now)
	}
	if requestedOptionsOp(args, optionsCompareOp) {
		return compareOptionsStrategies(args, out)
	}
	op := optionsReplayOp
	if requestedOptionsOp(args, optionsPortfolioOp) {
		op = optionsPortfolioOp
	} else if requestedOptionsOp(args, optionsWatchOp) {
		return syncOptionsWatch(args, out)
	}
	req, err := parseOptionsRequest(args, op)
	if err != nil {
		return err
	}
	if req.kind == "credit" {
		// Synthetic credit tapes require every UTC date, including weekends.
		// Both credit engines check continuity after the common private read.
		records, err := readSortedOptionsSeries(req.dir, req.observed, 2)
		if err != nil {
			return err
		}
		terms, err := req.contractTerms()
		if err != nil {
			return errSnapshot
		}
		if req.rolling {
			replay, err := terms.ReplayRollingCreditPortfolio(records, req.spots, req.roots, req.cash, req.fee, req.closeDTE, req.cooldownSessions)
			if err != nil {
				return errSnapshot
			}
			return json.NewEncoder(out).Encode(struct {
				Feed string `json:"feed"`
				options.RollingCreditPortfolioReplay
			}{"indicative", replay})
		}
		replay, err := terms.ReplayCreditSnapshots(records, req.root, req.spot, req.cash, req.fee, req.closeDTE)
		if err != nil {
			return errSnapshot
		}
		return json.NewEncoder(out).Encode(struct {
			Feed string `json:"feed"`
			options.CreditReplay
		}{"indicative", replay})
	}
	records, err := loadOptionsSnapshots(req.dir, req.observed)
	if err != nil {
		return err
	}
	if req.rolling {
		replay, err := options.ReplayRollingPortfolio(records, req.spots, req.roots, req.cash, req.fee, req.closeDTE, req.cooldownSessions)
		if err != nil {
			return errSnapshot
		}
		return json.NewEncoder(out).Encode(struct {
			Feed string `json:"feed"`
			options.RollingPortfolioReplay
		}{"indicative", replay})
	}
	if op == optionsPortfolioOp {
		if req.termsFile != "" {
			return req.filteredPortfolio(records, out)
		}
		portfolio, err := options.ReplayPortfolio(records, req.spots, req.roots, req.cash, req.fee, req.closeDTE)
		if err != nil {
			return errSnapshot
		}
		return json.NewEncoder(out).Encode(struct {
			Feed string `json:"feed"`
			options.PortfolioReplay
		}{"indicative", portfolio})
	}
	replay, err := options.ReplaySnapshots(records, req.root, req.spot, req.cash, req.fee, req.closeDTE)
	if err != nil {
		return errSnapshot
	}
	return json.NewEncoder(out).Encode(struct {
		Feed string `json:"feed"`
		options.SnapshotReplay
	}{"indicative", replay})
}

type optionsRequest struct {
	dir, observed, root, watchOut string
	kind, termsFile, compareOut   string
	limits                        options.SpreadLimits
	roots                         []string
	spots                         map[string]money.Decimal
	spot, cash, fee               money.Decimal
	closeDTE                      int
	rolling                       bool
	cooldownSessions              int
}

func parseOptionsRequest(args []string, op string) (optionsRequest, error) {
	fs := flag.NewFlagSet(op, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	keys := []string{"op", "dir", "cash", "fee", "close-dte", "observed-at-file"}
	boolFlag := func(key string) {
		fs.BoolFunc(key, "", func(value string) error {
			if values[key] != "" || (value != "true" && value != "false") {
				return errOperator
			}
			values[key] = value
			return nil
		})
	}
	if op == optionsPortfolioOp {
		keys = append(keys, "roots", "spots", "contract-terms-file", "max-spread-pct", "max-spread-width")
		boolFlag("filter-spreads")
	} else {
		keys = append(keys, "root", "spot")
	}
	if op == optionsReplayOp || op == optionsCompareOp {
		keys = append(keys, "roots", "spots", "cooldown-sessions", "contract-terms-file")
	}
	if op == optionsCompareOp {
		keys = append(keys, "out")
	}
	if op == optionsReplayOp {
		keys = append(keys, "kind")
		boolFlag("rolling")
	}
	if op == optionsWatchOp {
		keys = append(keys, "watch-out")
	}
	for _, key := range keys {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != op || values["dir"] == "" {
		return optionsRequest{}, errOperator
	}
	cash, ce := money.Parse(values["cash"])
	fee, fe := money.Parse(values["fee"])
	closeDTE, err := strconv.Atoi(values["close-dte"])
	if ce != nil || fe != nil || err != nil || cash.Sign() <= 0 || fee.Sign() < 0 || closeDTE < 2 || closeDTE >= 45 {
		return optionsRequest{}, errOperator
	}
	if op == optionsWatchOp && (values["observed-at-file"] == "" || values["watch-out"] == "") {
		return optionsRequest{}, errOperator
	}
	req := optionsRequest{dir: values["dir"], observed: values["observed-at-file"],
		watchOut: values["watch-out"], cash: cash, fee: fee, closeDTE: closeDTE}
	if op == optionsCompareOp {
		if slices.Contains(args, "--") || !req.parseComparison(values) {
			return optionsRequest{}, errOperator
		}
		return req, nil
	}
	if op == optionsPortfolioOp {
		if slices.Contains(args, "--") || !optionPrice.MatchString(values["cash"]) || !optionPrice.MatchString(values["fee"]) ||
			strconv.Itoa(closeDTE) != values["close-dte"] || !req.parsePortfolio(values["roots"], values["spots"]) ||
			!req.parseSpreadFlags(values) {
			return optionsRequest{}, errOperator
		}
		return req, nil
	}
	req.kind = values["kind"]
	switch req.kind {
	case "", "debit":
		req.kind = "debit"
		if values["contract-terms-file"] != "" {
			return optionsRequest{}, errOperator
		}
	case "credit":
		req.termsFile = values["contract-terms-file"]
		if !filepath.IsAbs(req.termsFile) || filepath.Clean(req.termsFile) != req.termsFile {
			return optionsRequest{}, errOperator
		}
	default:
		return optionsRequest{}, errOperator
	}
	if values["rolling"] == "true" {
		if slices.Contains(args, "--") || !req.parseRolling(values) {
			return optionsRequest{}, errOperator
		}
		return req, nil
	}
	if values["cooldown-sessions"] != "" || values["roots"] != "" || values["spots"] != "" || !req.parseSingleRoot(values) {
		return optionsRequest{}, errOperator
	}
	return req, nil
}

func (req *optionsRequest) parseSingleRoot(values map[string]string) bool {
	spot, err := money.Parse(values["spot"])
	req.root, req.spot = values["root"], spot
	return err == nil && spot.Sign() > 0 && optionRoot(req.root)
}

func (req *optionsRequest) parseRolling(values map[string]string) bool {
	req.rolling = true
	req.cooldownSessions = 1
	if raw := values["cooldown-sessions"]; raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return false
		}
		req.cooldownSessions = n
	}
	// Accept exactly one root convention. Keyed spots stay paired with
	// their roots when the engine sorts the requested allocation order.
	if values["root"] != "" || values["spot"] != "" {
		if values["roots"] != "" || values["spots"] != "" || !req.parseSingleRoot(values) {
			return false
		}
		req.roots = []string{req.root}
		req.spots = map[string]money.Decimal{req.root: req.spot}
		return true
	}
	return req.parsePortfolio(values["roots"], values["spots"])
}

func (req *optionsRequest) parseSpreadFlags(values map[string]string) bool {
	path := values["contract-terms-file"]
	if values["filter-spreads"] != "true" {
		return path == "" && values["max-spread-pct"] == "" && values["max-spread-width"] == ""
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false
	}
	req.termsFile = path
	req.limits = options.DefaultSpreadLimits()
	for key, dst := range map[string]*money.Decimal{
		"max-spread-pct": &req.limits.Percent, "max-spread-width": &req.limits.Width,
	} {
		if raw := values[key]; raw != "" {
			value, err := money.Parse(raw)
			if err != nil || !optionPrice.MatchString(raw) {
				return false
			}
			*dst = value
		}
	}
	return req.limits.Valid()
}

func (req optionsRequest) contractTerms() (options.ContractTerms, error) {
	root, err := snapshotRoot(filepath.Dir(req.termsFile))
	if err != nil {
		return options.ContractTerms{}, errSnapshot
	}
	defer func() { _ = root.Close() }()
	raw, err := readPrivate(root, filepath.Base(req.termsFile), snapshotLimit)
	if err != nil {
		return options.ContractTerms{}, errSnapshot
	}
	return options.ParseContractTerms(raw)
}

func (req optionsRequest) filteredPortfolio(records []options.Snapshot, out io.Writer) error {
	terms, err := req.contractTerms()
	if err != nil {
		return errSnapshot
	}
	portfolio, err := terms.ReplayPortfolioFiltered(records, req.spots, req.roots, req.cash, req.fee, req.closeDTE, req.limits)
	if err != nil {
		return errSnapshot
	}
	return json.NewEncoder(out).Encode(struct {
		Feed string `json:"feed"`
		options.FilteredPortfolioReplay
	}{"indicative", portfolio})
}

func optionRoot(root string) bool {
	return root == "SPY" || root == "QQQ" || root == "IBIT"
}

// Explicit ROOT=price pairs keep spot identity independent of root order.
func (req *optionsRequest) parsePortfolio(roots, spots string) bool {
	req.roots = strings.SplitN(roots, ",", 4)
	if len(req.roots) > 3 {
		return false
	}
	req.spots = make(map[string]money.Decimal, len(req.roots))
	for _, root := range req.roots {
		if _, duplicate := req.spots[root]; duplicate || !optionRoot(root) {
			return false
		}
		req.spots[root] = money.Int(0)
	}
	for pair := range strings.SplitSeq(spots, ",") {
		root, value, ok := strings.Cut(pair, "=")
		current, requested := req.spots[root]
		if !ok || !requested || !current.IsZero() || !optionPrice.MatchString(value) {
			return false
		}
		price, err := money.Parse(value)
		if err != nil || price.Sign() <= 0 {
			return false
		}
		req.spots[root] = price
	}
	for _, spot := range req.spots {
		if spot.IsZero() {
			return false
		}
	}
	return true
}

const observationLimit = 32 << 10

// The sidecar is explicit capture evidence. Never substitute a quote
// timestamp, scheduled time, file metadata or the current clock.
func readObservationTimes(path string) (map[string]time.Time, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errSnapshot
	}
	root, err := etfPrivateRoot(filepath.Dir(path))
	if err != nil {
		return nil, errSnapshot
	}
	defer func() { _ = root.Close() }()
	return observationTimes(root, filepath.Base(path))
}

func observationTimes(root *os.Root, file string) (map[string]time.Time, error) {
	raw, err := readPrivate(root, file, observationLimit)
	if err != nil {
		return nil, errSnapshot
	}
	times := make(map[string]time.Time)
	seen := make(map[time.Time]bool)
	for line := range strings.Lines(string(raw)) {
		name, stamp, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		if !ok || !snapshotName.MatchString(name) {
			return nil, errSnapshot
		}
		if _, exists := times[name]; exists || len(times) == 256 {
			return nil, errSnapshot
		}
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil || at.IsZero() || seen[at] || at.UTC().Format(time.RFC3339Nano) != stamp {
			return nil, errSnapshot
		}
		seen[at] = true
		times[name] = at.UTC()
	}
	return times, nil
}

func loadOptionsSnapshots(path, observedFile string) ([]options.Snapshot, error) {
	return loadOptionsSeries(path, observedFile, 2)
}

func loadOptionsSeries(path, observedFile string, minimum int) ([]options.Snapshot, error) {
	records, err := readSortedOptionsSeries(path, observedFile, minimum)
	if err != nil || !consecutiveSnapshots(records) {
		return nil, errSnapshot
	}
	return records, nil
}

func readSortedOptionsSeries(path, observedFile string, minimum int) ([]options.Snapshot, error) {
	root, err := snapshotRoot(path)
	if err != nil {
		return nil, errSnapshot
	}
	defer func() { _ = root.Close() }()
	dir, err := root.Open(".")
	if err != nil {
		return nil, errSnapshot
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(257)
	if err != nil || len(names) < minimum || len(names) > 256 {
		return nil, errSnapshot
	}
	var observed map[string]time.Time
	if observedFile != "" {
		observed, err = readObservationTimes(observedFile)
		if err != nil || len(observed) != len(names) {
			return nil, errSnapshot
		}
	}
	records := make([]options.Snapshot, len(names))
	remaining := int64(128 << 20)
	for i, name := range names {
		if !snapshotName.MatchString(name) {
			return nil, errSnapshot
		}
		raw, err := readPrivate(root, name, min(snapshotLimit, remaining))
		if err != nil {
			return nil, errSnapshot
		}
		remaining -= int64(len(raw))
		var header struct {
			Date string `json:"utc_date"`
		}
		if json.Unmarshal(raw, &header) != nil {
			return nil, errSnapshot
		}
		// Without a sidecar retain the original midnight-only clock.
		at, err := time.Parse(time.DateOnly, header.Date)
		if err != nil {
			return nil, errSnapshot
		}
		if observed != nil {
			instant, ok := observed[name]
			if !ok || !instant.Truncate(24*time.Hour).Equal(at) {
				return nil, errSnapshot
			}
			at = instant
		}
		records[i] = options.Snapshot{Name: name, Data: raw, At: at}
	}
	// A directory is an unordered set. Neither enumeration order nor the
	// content digest supplies a sequence. Order by trusted observation, or UTC date without a sidecar.
	slices.SortFunc(records, func(a, b options.Snapshot) int { return a.At.Compare(b.At) })
	return records, nil
}

func consecutiveSnapshots(records []options.Snapshot) bool {
	return options.ConsecutiveSnapshotSessions(records)
}
