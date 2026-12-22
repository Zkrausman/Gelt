package server

import (
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

// Only the lifecycle snapshot owns these counts. Corpus papers and shadow
// fills are neither tested hypotheses nor matched Paper executions.
type loopView struct {
	At                                time.Time
	Qualified, Shadow, Paper, Demoted int
	Rows                              []loopRow
}
type loopRow struct {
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
	var d money.Decimal
	raw, err := json.Marshal(s)
	if err != nil || json.Unmarshal(raw, &d) != nil || !d.Valid() || (!signed && d.Sign() < 0) {
		return nil
	}
	w, err := money.NewWireDecimal(d, 4)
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
		if r.At.Equal(snap.Generated) {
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
