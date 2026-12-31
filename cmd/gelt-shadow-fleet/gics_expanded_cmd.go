package main

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"

	"gelt/internal/etfshadow"
)

const expandedOp = "simulate-gics-expanded"

func expandedRequested(args []string) bool {
	for _, arg := range args {
		if arg == expandedOp {
			return true
		}
	}
	return requestedOptionsOp(args, expandedOp)
}

// Accept just the subcommand (or the operator spelling) and one fixture.
// A misplaced opt-in must never fall through to the legacy fleet.
func simulateExpanded(args []string, out io.Writer) error {
	switch {
	case len(args) >= 1 && (args[0] == expandedOp || args[0] == "-op="+expandedOp || args[0] == "--op="+expandedOp):
		args = args[1:]
	case len(args) >= 2 && (args[0] == "-op" || args[0] == "--op") && args[1] == expandedOp:
		args = args[2:]
	default:
		return errOperator
	}
	if len(args) != 2 || (args[0] != "-fixture" && args[0] != "--fixture") {
		return errOperator
	}
	path := args[1]
	if strings.Contains(strings.ToUpper(path), "SEALED-HOLDOUT") {
		return errOperator
	}
	root, err := barbellRoot(path)
	if err != nil {
		return errOperator
	}
	defer func() { _ = root.Close() }()
	raw, err := readPrivate(root, filepath.Base(path), barbellLimit)
	if err != nil {
		return errOperator
	}
	f, err := decodeExpanded(raw)
	if err != nil {
		return err
	}
	b, err := etfshadow.SimulateExpandedLowVol(f)
	if err != nil {
		return errOperator
	}
	return json.NewEncoder(out).Encode(b)
}

func decodeExpanded(raw []byte) (etfshadow.ExpandedFixture, error) {
	// Reject duplicates, trailing values and case aliases before typed
	// decoding. The shared token walker validates but discards arrays.
	fields, err := decodeChainPage(raw)
	if err != nil || fields["source"] != "synthetic" || fields["tier3_locked"] != true ||
		fields["route"] != etfshadow.Route || fields["min_hold"] == nil || fields["bars"] == nil {
		return etfshadow.ExpandedFixture{}, errOperator
	}
	if park, present := fields["cash_park"]; present {
		if _, ok := park.(string); !ok {
			return etfshadow.ExpandedFixture{}, errOperator
		}
		delete(fields, "cash_park")
	}
	var wire struct {
		Bars map[string][]map[string]json.RawMessage `json:"bars"`
	}
	if len(fields) != 5 || json.Unmarshal(raw, &wire) != nil {
		return etfshadow.ExpandedFixture{}, errOperator
	}
	for _, rows := range wire.Bars {
		for _, row := range rows {
			if len(row) != 5 || row["t"] == nil || row["o"] == nil || row["h"] == nil || row["l"] == nil || row["c"] == nil {
				return etfshadow.ExpandedFixture{}, errOperator
			}
		}
	}
	var f etfshadow.ExpandedFixture
	if json.Unmarshal(raw, &f) != nil {
		return etfshadow.ExpandedFixture{}, errOperator
	}
	return f, nil
}
