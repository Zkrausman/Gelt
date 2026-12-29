package main

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"gelt/internal/money"
	"gelt/internal/options"
	"gelt/internal/router"
	"gelt/internal/shadowfleet"
)

const verifyJournalOp = "verify-journal"

var errJournalRedirect = errors.New("refusing journal redirection")

//go:embed manifests/*.json manifests/daily/*.json manifests/candidates/*.json
var journalManifests embed.FS

// Reserve even a misplaced -journal before legacy parsing can start a feed.
func journalRequested(args []string) bool {
	for _, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		if name == "-journal" || name == "--journal" || name == "-max-bytes" || name == "--max-bytes" {
			return true
		}
	}
	return requestedOptionsOp(args, verifyJournalOp)
}

type journalReport struct {
	Valid      bool               `json:"valid"`
	LineNumber int                `json:"line_number,omitempty"`
	Code       string             `json:"code,omitempty"`
	Events     int                `json:"events,omitempty"`
	StateHash  string             `json:"state_hash,omitempty"`
	Drift      *money.WireDecimal `json:"drift_usd,omitempty"`
}

func verifyJournal(args []string, out io.Writer) (resultErr error) {
	// A missing earlier receipt or invalid flag can stop us before every
	// alias is known. Never let main append diagnostics to a redirected
	// regular file in that case.
	defer func() {
		if resultErr != nil && out == os.Stdout {
			if dest, err := os.Stderr.Stat(); err == nil && dest.Mode().IsRegular() {
				resultErr = errJournalRedirect
			}
		}
	}()
	fs := flag.NewFlagSet(verifyJournalOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, name := range []string{"op", "journal", "out", "shadow-root", "max-bytes"} {
		fs.Func(name, "", func(v string) error {
			if values[name] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[name] = v
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != verifyJournalOp || (values["journal"] == "") == (values["shadow-root"] == "") || args[len(args)-1] == "--" {
		return errOperator
	}
	maxBytes := shadowfleet.DefaultJournalMaxBytes
	if raw := values["max-bytes"]; raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 || strconv.FormatInt(n, 10) != raw {
			return errOperator
		}
		maxBytes = n
	}
	if root := values["shadow-root"]; root != "" {
		if values["out"] != "" {
			return errOperator
		}
		return auditJournalSet(root, maxBytes, out)
	}
	if !shadowfleet.JournalPathAllowed(values["journal"]) || values["out"] != "" && !shadowfleet.JournalPathAllowed(values["out"]) {
		return errOperator
	}
	result, err := auditJournalFile(values["journal"], out, maxBytes)
	if err != nil && result.Code == "" {
		return err
	}
	report := journalReport{Valid: result.Valid, LineNumber: result.LineNumber, Code: result.Code, Events: result.Events, StateHash: result.StateHash}
	if result.Valid {
		drift, e := money.NewWireDecimal(result.Drift, 2)
		if e != nil {
			return errOperator
		}
		report.Drift = &drift
	}
	data, e := json.Marshal(report)
	if e != nil {
		return errOperator
	}
	data = append(data, '\n')
	if path := values["out"]; path != "" {
		root, e := barbellRoot(path)
		if e != nil {
			return errOperator
		}
		defer func() { _ = root.Close() }()
		// Same-directory fsync + RENAME_NOREPLACE. Never replace an
		// existing journal, alias, snapshot, or previous report.
		if publishBarbell(root, path, data) != nil {
			return errOperator
		}
	}
	if _, e = out.Write(data); e != nil {
		return errOperator
	}
	return err
}

func auditJournalFile(path string, out io.Writer, maxBytes int64) (shadowfleet.VerifyReport, error) {
	var empty shadowfleet.VerifyReport
	// The writer names the ledger <strategy_id>.jsonl. Reuse the existing
	// private JSON root checks without opening any neighboring state files.
	base, ok := strings.CutSuffix(path, ".jsonl")
	if !ok {
		return empty, errOperator
	}
	root, err := barbellRoot(base + ".json")
	if err != nil {
		return empty, errOperator
	}
	defer func() { _ = root.Close() }()
	var manifest []byte
	for _, dir := range []string{"manifests/", "manifests/daily/", "manifests/candidates/"} {
		manifest, err = journalManifests.ReadFile(dir + filepath.Base(base) + ".json")
		if err == nil {
			break
		}
	}
	if err != nil {
		return empty, errOperator
	}
	name := filepath.Base(path)
	before, err := root.Lstat(name)
	if err != nil {
		return empty, errOperator
	}
	if journalRedirect(before, out) {
		return empty, errJournalRedirect
	}
	if !shadowfleet.PrivateJournal(before) || before.Size() > maxBytes {
		return empty, errOperator
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return empty, errOperator
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(before, opened) || !shadowfleet.PrivateJournal(opened) || opened.Size() > maxBytes {
		return empty, errOperator
	}
	input := &io.LimitedReader{R: f, N: opened.Size()}
	report, verifyErr := shadowfleet.VerifyJournal(input, shadowfleet.VerifyConfig{Manifest: manifest})
	if verifyErr == nil && input.N != 0 {
		return empty, errOperator
	}
	after, err := root.Lstat(name)
	if err != nil || !os.SameFile(opened, after) || !shadowfleet.PrivateJournal(after) || opened.Size() != after.Size() ||
		opened.Sys().(*syscall.Stat_t).Ctim != after.Sys().(*syscall.Stat_t).Ctim {
		return empty, errOperator
	}
	return report, verifyErr
}

// Shell append redirection could otherwise write a report or error into
// the journal despite our read-only input descriptor.
func journalRedirect(info os.FileInfo, out io.Writer) bool {
	stdout, _ := out.(*os.File)
	for _, fd := range []*os.File{stdout, os.Stderr} {
		if fd != nil {
			if dest, err := fd.Stat(); err == nil && os.SameFile(info, dest) {
				return true
			}
		}
	}
	return false
}

type journalSource struct {
	dir  *os.Root
	info os.FileInfo
}

func auditJournalSet(path string, maxBytes int64, out io.Writer) error {
	if !shadowfleet.JournalPathAllowed(path) {
		return errOperator
	}
	root, err := digestRoot(path, path)
	if err != nil {
		return errOperator
	}
	defer func() { _ = root.Close() }()
	var files [4]os.FileInfo
	sources := make(map[string]journalSource)
	for i, rel := range shadowfleet.JournalPaths() {
		dir, err := digestChild(root, filepath.Dir(rel), true)
		if err != nil {
			return errOperator
		}
		defer func() { _ = dir.Close() }()
		info, err := dir.Lstat(filepath.Base(rel))
		if err != nil {
			return errOperator
		}
		if journalRedirect(info, out) {
			return errJournalRedirect
		}
		files[i] = info
		sources[rel] = journalSource{dir, info}
	}
	reader := journalReader{sources: sources}
	summary, err := shadowfleet.VerifyJournalSet(files, maxBytes, router.OwnerBTCFloor, reader.read)
	if err != nil || !reader.unchanged(path, root) {
		return errOperator
	}
	return json.NewEncoder(out).Encode(summary)
}

type journalReader struct {
	sources map[string]journalSource
	capped  barbellClock
}

// Rewalk from / so an exchanged parent cannot leave us reporting a valid
// but detached set. Recheck earlier files after reading the last one.
func (r *journalReader) unchanged(path string, root *os.Root) bool {
	again, err := digestRoot(path, path)
	if err != nil {
		return false
	}
	defer func() { _ = again.Close() }()
	if !sameJournalDir(root, again) {
		return false
	}
	for rel, source := range r.sources {
		dir, err := digestChild(again, filepath.Dir(rel), true)
		if err != nil {
			return false
		}
		defer func() { _ = dir.Close() }()
		if !sameJournalDir(source.dir, dir) || !auditUnchanged(dir, filepath.Base(rel), source.info) {
			return false
		}
	}
	return true
}

func sameJournalDir(a, b *os.Root) bool {
	first, err := a.Stat(".")
	second, other := b.Stat(".")
	return err == nil && other == nil && os.SameFile(first, second)
}

func (r *journalReader) read(rel string, size int64) ([]byte, error) {
	source := r.sources[rel]
	name := filepath.Base(rel)
	if !auditUnchanged(source.dir, name, source.info) {
		return nil, errOperator
	}
	switch name {
	case inverseForwardName, selectForwardBook(cappedCoreSelector, true).name:
		f, raw, err := readBarbellForward(source.dir, name)
		if err != nil {
			return nil, errOperator
		}
		if name != inverseForwardName {
			r.capped = barbellClock{Mode: f.Mode, AsOf: f.AsOf, State: f.State, first: f.CryptoFirstDate,
				receiptSHA: fmt.Sprintf("%x", sha256.Sum256(raw)), etfSHA: f.ETFSHA, cryptoSHA: f.CryptoSHA}
			if f.BreakerTrips == 1 {
				r.capped.Breaker = "TRIPPED"
			}
		}
		return raw, nil
	case cappedLifecycleName:
		var audit barbellAudit
		raw, err := journalPublication(source, size, &audit)
		check := morningDigest{Route: router.ShadowOnly}
		check.Barbell[0].Mode = "fixed"
		check.Barbell[0].first = r.capped.first
		check.Barbell[1] = r.capped
		if err != nil || r.capped.receiptSHA == "" || !check.validLifecycle(audit, r.capped.AsOf) {
			return nil, errOperator
		}
		return raw, nil
	case forwardLedgerName:
		var ledger options.ForwardLedger
		raw, err := journalPublication(source, size, &ledger)
		if err != nil || len(ledger.Sessions) < 2 || !validDigestLedger(ledger, ledger.Sessions[len(ledger.Sessions)-1].At) {
			return nil, errOperator
		}
		return raw, nil
	default:
		return nil, errOperator
	}
}

func journalPublication(source journalSource, size int64, dst any) ([]byte, error) {
	raw, err := readPrivate(source.dir, source.info.Name(), size)
	if err != nil || json.Unmarshal(raw, dst) != nil {
		return nil, errOperator
	}
	wire, err := json.Marshal(dst)
	if err != nil || !bytes.Equal(raw, append(wire, '\n')) {
		return nil, errOperator
	}
	return raw, nil
}
