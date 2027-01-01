package main

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"syscall"

	"gelt/internal/observer"
)

const carryUsage = "carry-drift FIXTURE.json"

var errCarryFixture = errors.New("expected one local synthetic carry fixture")

func readCarryFixture(path string) (observer.CarryFixture, error) {
	var f observer.CarryFixture
	// Check inherited working-directory components as well as the literal
	// path. makerFixture rejects traversal, links and non-regular files.
	absolute, err := filepath.Abs(path)
	if err != nil || strings.Contains(strings.ToLower(absolute), "sealed-holdout-") {
		return f, errCarryFixture
	}
	// filepath.Abs may honor a logical PWD alias. A relative open starts
	// at the physical working directory, before the reader checks links.
	if !filepath.IsAbs(path) {
		cwd, err := syscall.Getwd()
		if err != nil || strings.Contains(strings.ToLower(cwd), "sealed-holdout-") {
			return f, errCarryFixture
		}
	}
	raw, err := makerFixture(path)
	var schema string
	var claims, spends []json.RawMessage
	if err != nil || !driftObject(raw, map[string]any{
		"schema": &schema, "synthetic": &f.Synthetic, "tier3_locked": &f.Locked,
		"as_of": &f.AsOf, "opening_settled_usd": &f.Opening, "spendable_usd": &f.Spendable,
		"claims": &claims, "spends": &spends,
	}, nil) || schema != "gelt.synthetic.carry_drift.v1" {
		return observer.CarryFixture{}, errCarryFixture
	}
	f.Claims = make([]observer.CarryClaim, len(claims))
	for i, raw := range claims {
		c := &f.Claims[i]
		if !driftObject(raw, map[string]any{
			"claim_id": &c.ID, "kind": &c.Kind, "status": &c.Status,
			"earned_at": &c.EarnedAt, "expected_usd": &c.Expected,
		}, map[string]any{"posted_at": &c.PostedAt, "realized_usd": &c.Realized}) {
			return observer.CarryFixture{}, errCarryFixture
		}
	}
	f.Spends = make([]observer.CarrySpend, len(spends))
	for i, raw := range spends {
		s := &f.Spends[i]
		if !driftObject(raw, map[string]any{"at": &s.At, "usd": &s.USD}, map[string]any{"claim_id": &s.ClaimID}) {
			return observer.CarryFixture{}, errCarryFixture
		}
	}
	return f, nil
}

func runCarryDrift(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: gelt-execsim " + carryUsage)
	}
	f, err := readCarryFixture(args[0])
	if err != nil {
		return err
	}
	report, err := observer.AuditCarryDrift(f)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
