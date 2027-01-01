package main

import (
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"gelt/internal/alerts"
)

const alertAuditOp = "audit-alerts"

func auditAlerts(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(alertAuditOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var path string
	fs.Func("fixture", "", func(v string) error {
		if path != "" || !forwardLedgerPath(v) || !strings.HasSuffix(v, ".json") {
			return errOperator
		}
		path = v
		return nil
	})
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || path == "" {
		return errOperator
	}
	root, err := etfPrivateRoot(filepath.Dir(path))
	if err != nil {
		return errSnapshot
	}
	defer func() { _ = root.Close() }()
	raw, err := readPrivate(root, filepath.Base(path), 1<<20)
	if err != nil {
		return errSnapshot
	}
	f, err := decodeAlertFixture(raw)
	if err != nil {
		return err
	}
	report, err := alerts.AuditAlerts(f)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}

func decodeAlertFixture(raw []byte) (alerts.AuditFixture, error) {
	// The token walk rejects duplicate keys, trailing data and invalid UTF-8.
	// Require exact key spelling before extracting the array it skips.
	obj, err := decodeChainPage(raw)
	if err != nil || len(obj) != 4 || obj["synthetic"] != true || obj["tier3_locked"] != true ||
		obj["alerts"] != json.Delim('[') {
		return alerts.AuditFixture{}, errSnapshot
	}
	n, ok := obj["cooldown_seconds"].(json.Number)
	if !ok {
		return alerts.AuditFixture{}, errSnapshot
	}
	seconds, err := n.Int64()
	var envelope struct {
		Alerts []json.RawMessage `json:"alerts"`
	}
	if err != nil || json.Unmarshal(raw, &envelope) != nil {
		return alerts.AuditFixture{}, errSnapshot
	}
	f := alerts.AuditFixture{Synthetic: true, Tier3Locked: true, CooldownSeconds: seconds}
	for _, row := range envelope.Alerts {
		fields, err := decodeChainPage(row)
		if err != nil || len(fields) != 3 {
			return alerts.AuditFixture{}, errSnapshot
		}
		code, _ := fields["code"].(string)
		message, _ := fields["message"].(string)
		f.Alerts = append(f.Alerts, alerts.Observation{
			Timestamp: quoteInstant(fields["timestamp"]), Code: code, Message: message,
		})
	}
	return f, nil
}
