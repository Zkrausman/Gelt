package server

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

const (
	lowVolName  = "etf.lowvol.forward.json"
	lowVolLimit = 512 << 10 // Same upper bound as the paired forward publisher.
)

type lowVolView struct {
	Status      string            `json:"status"`
	Tier3Locked bool              `json:"tier3_locked"`
	Route       string            `json:"route"`
	Held        string            `json:"held,omitempty"`
	Target      string            `json:"target,omitempty"`
	Equity      money.WireDecimal `json:"equity,omitzero"`
}

func unavailableLowVol() lowVolView {
	return lowVolView{Status: "UNAVAILABLE", Tier3Locked: true, Route: etfshadow.Route}
}

// Never derive either path from the other. Walk from the filesystem root
// without following directory symlinks, including for identity checks.
func forwardRoot(path, name string) *os.Root {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Base(path) != name {
		return nil
	}
	root := exportJournal(filepath.Dir(path)).open()
	if root == nil {
		return nil
	}
	info, err := root.Stat(".")
	if err != nil || !clockPrivate(info, os.ModeDir|0700) {
		_ = root.Close()
		return nil
	}
	return root
}

func readLowVol(path string) []byte {
	root := forwardRoot(path, lowVolName)
	if root == nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	before, err := root.Lstat(lowVolName)
	if err != nil || !clockPrivate(before, 0600) || before.Size() <= 0 || before.Size() > lowVolLimit {
		return nil
	}
	f, err := root.OpenFile(lowVolName, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !clockPrivate(opened, 0600) || !clockUnchanged(before, opened) {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, lowVolLimit+1))
	if err != nil || int64(len(raw)) != opened.Size() || !utf8.Valid(raw) {
		return nil
	}
	after, err := root.Lstat(lowVolName)
	if err != nil || !clockPrivate(after, 0600) || !clockUnchanged(opened, after) {
		return nil
	}
	return raw
}

// The barbell owns its primary read and all breaker state. Bracket that
// read and the digest lookup with the full chain of directory identities
// followed by the private primary publication.
func (c *console) primaryIdentity() []os.FileInfo {
	const name = "etf.forward.json"
	dir := filepath.Dir(c.etfPath)
	if c.lowVolPath == "" || filepath.Clean(c.etfPath) != c.etfPath ||
		filepath.Base(c.etfPath) != name || exportJournal(dir) == "" {
		return nil
	}
	root, err := os.OpenRoot("/")
	if err != nil {
		return nil
	}
	var chain []os.FileInfo
	for _, part := range strings.Split(strings.TrimPrefix(dir, "/"), "/") {
		info, err := root.Lstat(part)
		if err != nil || !info.IsDir() {
			_ = root.Close()
			return nil
		}
		child := openJournalChild(root, part, info)
		_ = root.Close()
		if child == nil {
			return nil
		}
		root = child
		chain = append(chain, info)
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(name)
	if err != nil || !clockPrivate(info, 0600) || !clockPrivate(chain[len(chain)-1], os.ModeDir|0700) {
		return nil
	}
	return append(chain, info)
}

func primaryUnchanged(before, after []os.FileInfo) bool {
	// Creating a sibling can change the size and ctime of a shared
	// ancestor such as /tmp. Still reject any replaced path component.
	// Keep strict ctime checks for the private directory (including a
	// move out and back) and for edits to the primary file itself.
	leaf := len(before) - 2
	return leaf >= 0 && len(before) == len(after) &&
		slices.EqualFunc(before[:leaf], after[:leaf], os.SameFile) &&
		slices.EqualFunc(before[leaf:], after[leaf:], clockUnchanged)
}

func (c *console) lowVolSummary(before []os.FileInfo, primary barbellView, now time.Time) lowVolView {
	if before == nil || (primary.ETFStatus != "current" && primary.ETFStatus != "stale") {
		return unavailableLowVol()
	}
	raw := readLowVol(c.lowVolPath)
	if raw == nil {
		return unavailableLowVol()
	}
	main, _ := etfPublication(c.etfPath)
	after := c.primaryIdentity()
	if !primaryUnchanged(before, after) {
		return unavailableLowVol()
	}
	return decodeLowVol(raw, main, now)
}

func decodeLowVol(raw, primary []byte, now time.Time) lowVolView {
	missing := unavailableLowVol()
	var fields, other map[string]json.RawMessage
	if !uniquePublication(raw) || json.Unmarshal(raw, &fields) != nil || len(fields) != 9 ||
		json.Unmarshal(primary, &other) != nil || string(fields["tier3_locked"]) != "true" {
		return missing
	}
	fixed := map[string]string{
		"schema": "gelt.etf.lowvol.forward.v1", "strategy": "macro6_lowvol_60",
		"status": "NOT_QUALIFIED", "route": etfshadow.Route, "calendar": etfshadow.Calendar,
	}
	for key, expected := range fixed {
		var value string
		if json.Unmarshal(fields[key], &value) != nil || value != expected {
			return missing
		}
	}
	var digest, companionDigest string
	var asOf, companionAsOf time.Time
	if json.Unmarshal(other["tape_sha256"], &digest) != nil || !tapeDigest.MatchString(digest) ||
		json.Unmarshal(fields["tape_sha256"], &companionDigest) != nil || companionDigest != digest ||
		json.Unmarshal(other["as_of"], &asOf) != nil || json.Unmarshal(fields["as_of"], &companionAsOf) != nil ||
		!companionAsOf.Equal(asOf) || fields["books"] == nil {
		return missing
	}

	// Both v1 publishers encode the same six-book ledger. Project the
	// verified envelope onto that shared format for the existing exact
	// book/decision checks and $225, 5 bp selection. Use a detached view
	// so no companion value can enter the primary NAV or observed peak.
	delete(fields, "strategy")
	delete(fields, "status")
	fields["schema"] = json.RawMessage(`"gelt.etf.forward.v1"`)
	ledger, err := json.Marshal(fields)
	if err != nil {
		return missing
	}
	var mark barbellView
	if value, _ := mark.etfMark(ledger, now); value == nil {
		return missing
	}
	equity, err := money.ParseWireDecimal(mark.ETF)
	if err != nil {
		return missing
	}
	return lowVolView{
		Status: fixed["status"], Tier3Locked: true, Route: etfshadow.Route,
		Held: mark.Held, Target: mark.Target, Equity: equity,
	}
}
