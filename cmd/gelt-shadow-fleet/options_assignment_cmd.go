package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
	risk "gelt/pkg/options"
)

const optionsAssignmentOp = "audit-options-assignment"

var errAssignmentHold = errors.New("synthetic assignment audit HOLD")

func auditOptionsAssignment(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsAssignmentOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "fixture"} {
		fs.Func(key, "", func(v string) error {
			if v == "" || values[key] != "" {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != optionsAssignmentOp {
		return errOperator
	}
	path := values["fixture"]
	if !forwardLedgerPath(path) || strings.Contains(path, "/.") || strings.Contains(strings.ToLower(path), "gelt-datalake") ||
		!strings.HasSuffix(path, ".json") || snapshotName.MatchString(filepath.Base(path)) {
		return errOperator
	}
	root, err := etfPrivateRoot(filepath.Dir(path))
	if err != nil {
		return errSnapshot
	}
	defer func() { _ = root.Close() }()
	raw, err := readPrivate(root, filepath.Base(path), 32<<10)
	if err != nil {
		return errSnapshot
	}
	report := risk.AuditAssignment(assignmentFixture(raw))
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if report.Verdict == "HOLD" {
		return errAssignmentHold
	}
	return nil
}

// Read exact keys after the duplicate-aware token walk. Missing or mistyped
// identities, counts and instants become invalid zero values in the guard.
type assignmentFields map[string]any

func (m assignmentFields) str(key string) string {
	s, _ := m[key].(string)
	return s
}

func (m assignmentFields) contracts() int64 {
	n, _ := m["contracts"].(json.Number)
	v, err := n.Int64()
	if err != nil {
		return 0
	}
	return v
}

func (m assignmentFields) instant(key string) time.Time {
	s := m.str(key)
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Format(time.RFC3339Nano) != s || !strings.HasSuffix(s, "Z") {
		return time.Time{}
	}
	return t
}

func (m assignmentFields) leg(key string) risk.AssignmentContract {
	s := m.str(key)
	c, err := options.ParseOCC(s)
	if err != nil || strings.Contains(s, " ") {
		return risk.AssignmentContract{}
	}
	return risk.AssignmentContract(c)
}

func (m assignmentFields) decimal(key string) (money.Decimal, error) {
	v, err := money.ParseWireDecimal(m.str(key))
	if err != nil {
		return money.Decimal{}, err
	}
	return money.Parse(v.String())
}

func assignmentFixture(raw []byte) risk.AssignmentFixture {
	var invalid risk.AssignmentFixture
	obj, err := decodeChainPage(raw)
	if err != nil || len(obj) != 11 || obj["synthetic"] != true || obj["notices"] != json.Delim('[') {
		return invalid
	}
	m := assignmentFields(obj)
	// Zero is a meaningful observed delta, so never substitute it on error.
	debit, err := m.decimal("debit_per_share")
	if err != nil {
		return invalid
	}
	delta, err := m.decimal("delta_shares")
	if err != nil {
		return invalid
	}
	f := risk.AssignmentFixture{
		Synthetic: true, Long: m.leg("long"), Short: m.leg("short"), Contracts: m.contracts(),
		DebitPerShare: debit, DeltaShares: delta,
		ShareRoot: m.str("share_root"), OpenedAt: m.instant("opened_at"),
		NoticeDue: m.instant("notice_due"), AsOf: m.instant("as_of"),
	}
	// decodeChainPage validates arrays but projects only their delimiter.
	var envelope struct {
		Notices []json.RawMessage `json:"notices"`
	}
	if json.Unmarshal(raw, &envelope) != nil || len(envelope.Notices) != 1 {
		return f
	}
	fields, err := decodeChainPage(envelope.Notices[0])
	if err != nil || len(fields) != 6 {
		return invalid
	}
	n := assignmentFields(fields)
	f.Notices = []risk.AssignmentNotice{{
		ID: n.str("id"), Status: n.str("status"), Contract: n.leg("contract"), Contracts: n.contracts(),
		AssignedAt: n.instant("assigned_at"), ReceivedAt: n.instant("received_at"),
	}}
	return f
}
