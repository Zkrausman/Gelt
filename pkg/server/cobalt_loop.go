package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

// The replay snapshot owns stage counts. Only the factory owns screening counts.
type loopView struct {
	Factory                           *factoryView
	At                                time.Time
	Qualified, Shadow, Paper, Demoted int
	Rows                              []loopRow
}
type loopRow struct {
	ReceiptAt                      *time.Time
	ID, Stage, Trigger             string
	Days, Trades, PaperDays, Clean *int
	Drift, Slow, Up, Down          *money.WireDecimal
}

func loopCount(s string) *int {
	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil || n < 0 || strconv.FormatInt(n, 10) != s {
		return nil
	}
	v := int(n)
	return &v
}

func loopMetric(s string, signed bool) *money.WireDecimal {
	if !signed && strings.HasPrefix(s, "-") {
		return nil
	}
	w, err := fleetNumber(s, 4)
	if err != nil {
		return nil
	}
	return &w
}

func decodeLoop(raw []byte) *loopView {
	var snap lifecycle.Snapshot
	if lifecycle.DecodeSimulationInput(raw, &snap) != nil || !snap.Locked || snap.Schema != "gelt.lifecycle.snapshot.v1" || snap.Policy != "lifecycle.policy.v2" || snap.Mode != "replay" || snap.Generated.IsZero() || len(snap.Stages) == 0 || len(snap.Stages) > 4096 || len(snap.Recent) > 20 {
		return nil
	}
	v := loopView{At: snap.Generated}
	for id := range snap.Allocations {
		if snap.Stages[id] != "paper_allocated" {
			return nil
		}
	}
	latest := map[string]lifecycle.Receipt{}
	triggers := map[string]string{}
	for i, r := range snap.Recent {
		if r.ID == "" || snap.Stages[r.ID] == "" || r.Schema != "gelt.lifecycle.receipt.v1" || r.Mode != snap.Mode || r.Policy != snap.Policy || r.Seq <= 0 || r.At.IsZero() || r.At.After(snap.Generated) || !datasetDigest.MatchString(r.Digest) || !datasetDigest.MatchString(r.Key) || i > 0 && r.Seq != snap.Recent[i-1].Seq+1 {
			return nil
		}
		if prev, ok := latest[r.ID]; ok && (prev.Digest != r.Digest || prev.To != r.From || prev.At.After(r.At)) {
			return nil
		}
		latest[r.ID] = r
		if r.To != "demoted" || r.From != "demoted" {
			delete(triggers, r.ID)
		}
		if r.To == "demoted" && (r.From == "paper_allocated" || r.From == "live_allocated") {
			switch r.Reason {
			case "ALPHA_DECAY", "FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT":
				triggers[r.ID] = r.Reason
			}
		}
	}
	for id, stage := range snap.Stages {
		r, ok := latest[id]
		if id == "" || ok && r.To != stage {
			return nil
		}
		switch stage {
		case "qualified":
			v.Qualified++
			continue
		case "shadow_active":
			v.Shadow++
		case "paper_allocated":
			v.Paper++
		case "demoted":
			v.Demoted++
		case "paused", "retired", "compiled", "proposed":
			continue
		default:
			return nil
		}
		row := loopRow{ID: id, Stage: stage}
		// A same-bar retry can advance Generated without a new receipt.
		if ok {
			row.ReceiptAt = &r.At
			row.Trigger = triggers[id]
			m := r.Metrics
			row.Days, row.Trades = loopCount(m["shadow_forward_days"]), loopCount(m["shadow_trades"])
			row.Clean, row.PaperDays = loopCount(m["clean_bars"]), loopCount(m["paper_days"])
			row.Drift = loopMetric(m["slippage_drift_bps"], true)
			row.Slow, row.Up, row.Down = loopMetric(m["slow_loss"], false), loopMetric(m["fast_up"], false), loopMetric(m["fast_down"], false)
		}
		v.Rows = append(v.Rows, row)
	}
	sort.Slice(v.Rows, func(i, j int) bool { return v.Rows[i].ID < v.Rows[j].ID })
	return &v
}

// Only completed retrospective candidate scores count as tests. Neither
// unsupported proposals nor unscored candidates are lifecycle qualifications.
type factoryView struct {
	Screened, Refused, MissingPrimitiveIDs int
}

type factoryObject = map[string]any

// Go escapes these separators even with HTML escaping disabled. Consume
// escaped backslashes in pairs first so literal escape text stays literal.
var factorySeparators = strings.NewReplacer(
	`\\`, `\\`,
	`\u2028`, "\u2028",
	`\u2029`, "\u2029",
)

// Match research.factory.ledger.encode, including LF. UseNumber keeps the
// producer's float spelling intact when checking RESULT hashes.
func factoryBytes(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return nil
	}
	if bytes.Contains(b.Bytes(), []byte(`\u202`)) {
		return []byte(factorySeparators.Replace(b.String()))
	}
	return b.Bytes()
}

func factoryID(v any) string {
	sum := sha256.Sum256(factoryBytes(v))
	return hex.EncodeToString(sum[:])
}

func factoryRow(line []byte, event, previous string) (factoryObject, string) {
	var row factoryObject
	d := json.NewDecoder(bytes.NewReader(line))
	d.UseNumber()
	if d.Decode(&row) != nil || !bytes.Equal(factoryBytes(row), line) ||
		row["event"] != event || row["previous"] != previous {
		return nil, ""
	}
	if event == "REGISTER" && len(row) != 4 || event == "RESULT" && (len(row) != 5 || row["registration"] != previous) {
		return nil, ""
	}
	pin, _ := row["sha256"].(string)
	delete(row, "sha256")
	if pin != factoryID(row) {
		return nil, ""
	}
	data, _ := row["data"].(factoryObject)
	return data, pin
}

func decodeFactory(ledger, receipts []byte) *factoryView {
	var view factoryView
	previous := strings.Repeat("0", 64)
	ids := map[string]bool{}
	holdouts := map[string]bool{}
	var expected bytes.Buffer
	var reg factoryObject
	for line := range bytes.Lines(ledger) {
		if reg == nil {
			if len(holdouts) >= 256 {
				return nil
			}
			reg, previous = factoryRow(line, "REGISTER", previous)
			if reg == nil {
				return nil
			}
			continue
		}
		result, pin := factoryRow(line, "RESULT", previous)
		holdout, _ := reg["holdout"].(string)
		if result == nil || holdouts[holdout] || !view.batch(reg, result, ids, &expected) {
			return nil
		}
		holdouts[holdout] = true
		previous = pin
		reg = nil
	}
	if reg != nil || len(holdouts) == 0 || !bytes.Equal(expected.Bytes(), receipts) {
		return nil
	}
	view.MissingPrimitiveIDs = len(ids)
	return &view
}

func factoryText(v any) bool {
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) != ""
}

func factoryList(v any) bool {
	items, _ := v.([]any)
	for _, item := range items {
		if !factoryText(item) {
			return false
		}
	}
	return len(items) > 0
}

func (v *factoryView) batch(reg, result factoryObject, ids map[string]bool, receipts *bytes.Buffer) bool {
	candidates, _ := reg["candidates"].([]any)
	missing, _ := reg["missing"].([]any)
	sealed, _ := reg["sealed"].(factoryObject)
	projection, _ := reg["projection"].(factoryObject)
	if reg["protocol"] != "factory.v1" || candidates == nil || missing == nil || len(candidates) > 8 || len(missing) > 16 ||
		len(reg) != 12 || len(sealed) != 4 || reg["holdout"] != factoryID(sealed) || projection["schema"] != "gelt.train-val.v1" || reg["projection_pin"] != factoryID(projection) {
		return false
	}
	for _, key := range []string{"source_sha256", "timeframe", "end", "holdout_end"} {
		if sealed[key] == nil || !bytes.Equal(factoryBytes(sealed[key]), factoryBytes(projection[key])) {
			return false
		}
	}
	declared, _ := reg["family"].(string)
	source, _ := sealed["source_sha256"].(string)
	if !datasetDigest.MatchString(declared) || !datasetDigest.MatchString(source) || (sealed["timeframe"] != "1d" && sealed["timeframe"] != "1h") ||
		projection["venue"] != "coinbase" || string(factoryBytes(reg["stress"])) != "[1,2,3]\n" {
		return false
	}
	compatible := true
	var pins, gaps []string
	seen := map[string]bool{}
	for _, item := range candidates {
		c, _ := item.(factoryObject)
		packet, _ := c["packet"].(factoryObject)
		proposal, _ := c["proposal_sha256"].(string)
		key := factoryID(packet)
		if len(c) != 5 || (packet["schema"] != "crypto-rules/v5" && packet["schema"] != "crypto-rules/v5.1") || seen[key] || c["sha256"] != key ||
			!datasetDigest.MatchString(proposal) || !factoryText(c["rationale"]) || !factoryList(c["citations"]) {
			return false
		}
		compatible = compatible && packet["timeframe"] == sealed["timeframe"]
		seen[key] = true
		pins = append(pins, key)
	}
	trials := len(pins)
	for _, item := range missing {
		m, _ := item.(factoryObject)
		proposal, proposed := m["proposal_sha256"]
		if len(m) != 3 || !factoryList(m["missing"]) || !factoryList(m["citations"]) {
			return false
		}
		if proposed {
			p, _ := proposal.(string)
			if !datasetDigest.MatchString(p) {
				return false
			}
			trials++
			v.Refused++
		} else if !factoryText(m["corpus_id"]) {
			return false
		}
		for _, id := range m["missing"].([]any) {
			ids[id.(string)] = true
		}
		gaps = append(gaps, factoryID(m))
		m["family"] = reg["family"]
		receipts.Write(factoryBytes(m))
	}
	sort.Strings(gaps)
	sorted := append([]string{}, pins...)
	sort.Strings(sorted)
	family := factoryID(append(sorted, gaps...))
	if trials < 3 || trials > 8 || reg["trials"] != json.Number(strconv.Itoa(trials)) || reg["family"] != family {
		return false
	}
	return v.result(result, family, pins, len(missing), compatible)
}

func (v *factoryView) result(result factoryObject, family string, pins []string, missing int, compatible bool) bool {
	if result["family_sha256"] != family ||
		result["missing_count"] != json.Number(strconv.Itoa(missing)) || result["status"] != "NOT_QUALIFIED" || result["emitted"] != json.Number("0") ||
		result["holdout"] != "SEALED" || result["qualification"] != "NO_COMPATIBLE_SINGLE_SHOT_QUALIFIER" ||
		result["cost_evidence"] != "TIER_FLOORS_ONLY" || (result["source"] != "SYNTHETIC" && result["source"] != "COINBASE_EXCHANGE") {
		return false
	}
	rows, scored := result["candidates"]
	if result["screening"] == "NOT_SCORED" {
		v.Refused += len(pins)
		_, hasMetrics := result["family"]
		return !scored && !hasMetrics && factoryText(result["reason"])
	}
	scores, _ := rows.([]any)
	metrics, _ := result["family"].(factoryObject)
	if _, hasReason := result["reason"]; hasReason || !compatible || result["screening"] != "RETROSPECTIVE_TRAIN_VAL_ONLY" || !validFactoryMetrics(metrics) || len(pins) == 0 || len(scores) != len(pins) {
		return false
	}
	for i, score := range scores {
		r, _ := score.(factoryObject)
		days, _ := r["days"].(json.Number)
		sides, _ := r["sides"].(json.Number)
		overlap, _ := r["overlap"].(factoryObject)
		stress, _ := r["expectancies"].([]any)
		failed, _ := r["failed_or_unproved"].([]any)
		if len(r) != 9 || len(overlap) == 0 || loopCount(string(sides)) == nil ||
			r["sha256"] != pins[i] || loopCount(string(days)) == nil || days == "0" || len(stress) != 3 || failed == nil {
			return false
		}
		if len(failed) > 0 && !factoryList(failed) {
			return false
		}
		for _, x := range stress {
			if _, ok := x.(json.Number); !ok {
				return false
			}
		}
	}
	v.Screened += len(scores)
	return true
}

// research/factory/screener.py metrics returns either an early limitation
// or PBO together with both family tests (or their shared limitation).
func validFactoryMetrics(m factoryObject) bool {
	if len(m) == 1 {
		return m["limitation"] == "INCOMPLETE_FAMILY_OR_SAMPLE" || m["limitation"] == "ZERO_VARIANCE"
	}
	probability := func(value any) bool {
		n, ok := value.(json.Number)
		x, err := n.Float64()
		return ok && err == nil && x >= 0 && x <= 1
	}
	limited := func(value any) bool {
		return value == "INSUFFICIENT_SAMPLES" || value == "ZERO_VARIANCE"
	}
	if !probability(m["pbo"]) && !limited(m["pbo"]) {
		return false
	}
	return len(m) == 2 && limited(m["limitation"]) ||
		len(m) == 3 && probability(m["spa"]) && probability(m["reality_check"])
}
