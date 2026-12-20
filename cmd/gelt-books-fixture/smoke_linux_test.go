package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"gelt/internal/books"
	"gelt/internal/money"
	"gelt/pkg/backtest"
)

func TestSmoke(t *testing.T) {
	data := packet(t)
	var first, second, diagnostics bytes.Buffer
	check(t, smoke(data, &first, &diagnostics))
	extra := bytes.Replace(data, []byte(`"packet":`), []byte(`"telemetry":{"label":"optional"},"packet":`), 1)
	diagnostics.Reset()
	check(t, smoke(extra, &second, &diagnostics))
	if diagnostics.String() != "synthetic fixture: accepted plan metadata, tape comment and packet envelope annotations (count=1)\n" {
		t.Fatal("expected one sanitized metadata diagnostic")
	}
	var r smokeReceipt
	check(t, json.Unmarshal(first.Bytes(), &r))
	raw, err := json.Marshal(r.Qualification)
	check(t, err)
	if !r.SyntheticContractOnly || r.DynamicEvidence.ReceiptID != fmt.Sprintf("%x", sha256.Sum256(raw)) || r.Comparator.Strategy != books.Fixed || r.CommittedUSD != money.Int(20) || !r.StopWhileEligible.Stopped {
		t.Fatal("unbound smoke receipt")
	}
	// The durable journal includes the original packet bytes, including optional metadata.
	var other smokeReceipt
	check(t, json.Unmarshal(second.Bytes(), &other))
	if other.DynamicEvidence != r.DynamicEvidence {
		t.Fatal("metadata changed proof")
	}
	if _, err := units(money.MustParse("0.0000000001"), 1e9); err == nil {
		t.Fatal("rounded fractional unit")
	}
}

func TestSmokeRejectsUnqualifiedBooks(t *testing.T) {
	data := packet(t)
	pass, err := qualifySmoke(data)
	check(t, err)
	p, err := smokePlan(data, pass)
	check(t, err)
	tape, err := syntheticTape()
	check(t, err)
	failPlan := bytes.Replace([]byte(frozenPlan), []byte(`"MinNetReturnBps":50`), []byte(`"MinNetReturnBps":500`), 1)
	fail := backtest.Qualify(data, failPlan, fmt.Sprintf("%x", sha256.Sum256(failPlan)), tapePin, bytes.NewReader(tape))
	unknown := backtest.Qualify(data, []byte(frozenPlan), planPin, tapePin, bytes.NewReader(nil))
	if fail.Status != "FAIL" || unknown.Status != "NOT_PROVED" {
		t.Fatal(fail.Status, unknown.Status)
	}
	for _, bad := range []backtest.QualificationReceipt{fail, unknown} {
		_, err = smokePlan(data, bad)
		held(t, err)
	}
	for _, change := range []func(*backtest.QualificationReceipt){
		func(r *backtest.QualificationReceipt) { r.Status = unknown.Status },
		func(r *backtest.QualificationReceipt) { r.Status = fail.Status },
		func(r *backtest.QualificationReceipt) { r.ConfigSHA256 = books.FixedDigest },
		func(r *backtest.QualificationReceipt) { r.PlanSHA256 = tapePin },
		func(r *backtest.QualificationReceipt) { r.DatasetSHA256 = planPin },
	} {
		bad := pass
		change(&bad)
		rejected, err := smokePlan(data, bad)
		held(t, err)
		held(t, journal(t).Init(rejected))
		// Exercise the book's own admission check independently of the adapter.
		if bad.Status != "PASS" || bad.ConfigSHA256 != pin {
			p.Approvals[0].Proof.Status = bad.Status
			p.Approvals[0].Proof.ConfigSHA256 = bad.ConfigSHA256
			held(t, journal(t).Init(p))
		}
	}
}
