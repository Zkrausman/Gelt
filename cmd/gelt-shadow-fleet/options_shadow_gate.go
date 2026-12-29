package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"gelt/internal/options"
)

const optionsShadowGateOp = "options-shadow-gate"

func gateRead(path string) ([]byte, error) {
	root, err := etfPrivateRoot(filepath.Dir(path))
	if err != nil {
		return nil, errSnapshot
	}
	defer func() { _ = root.Close() }()
	return readPrivate(root, filepath.Base(path), 8<<20)
}

func optionsShadowGate(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsShadowGateOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	paths := map[string]bool{}
	for _, key := range []string{"op", "ledger", "stress", "calibration", "out", "markdown"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" {
				return errOperator
			}
			if key != "op" {
				suffix := ".json"
				if key == "markdown" {
					suffix = ".md"
				}
				if !forwardLedgerPath(v) || paths[v] || !strings.HasSuffix(v, suffix) ||
					strings.Contains(strings.ToLower(v), "gelt-datalake") || snapshotName.MatchString(filepath.Base(v)) {
					return errOperator
				}
				paths[v] = true
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsShadowGateOp {
		return errOperator
	}
	var raw [3][]byte
	for i, key := range []string{"ledger", "stress", "calibration"} {
		if values[key] == "" {
			return errOperator
		}
		data, err := gateRead(values[key])
		if err != nil {
			return errSnapshot
		}
		raw[i] = data
	}
	report, err := options.EvaluateShadowGate(raw[0], raw[1], raw[2])
	if err != nil {
		return errSnapshot
	}
	data, err := json.Marshal(report)
	if err != nil {
		return errSnapshot
	}
	data = append(data, '\n')
	if path := values["out"]; path != "" && publishViability(path, data) != nil {
		return errSnapshot
	}
	if path := values["markdown"]; path != "" {
		summary := "# Options shadow gate — " + report.Verdict + "\n\nIndicative only. No executable fill evidence or activation.\n\n"
		for _, row := range report.Roots {
			summary += fmt.Sprintf("- %s — %s", row.Root, row.Verdict)
			if row.Natural != nil {
				summary += fmt.Sprintf(" (%d closed, %d due)", row.Natural.Closed, row.Natural.Due)
			}
			summary += "\n"
		}
		summary += "\n" + strings.Join(report.Reasons, ", ") + "\n"
		if publishViability(path, []byte(summary)) != nil {
			return errSnapshot
		}
	}
	if _, err := out.Write(data); err != nil {
		return err
	}
	return errors.New("options shadow gate: " + report.Verdict)
}
