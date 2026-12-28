package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"gelt/internal/money"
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
		if name == "-journal" || name == "--journal" {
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

func verifyJournal(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(verifyJournalOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, name := range []string{"op", "journal", "out"} {
		fs.Func(name, "", func(v string) error {
			if values[name] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[name] = v
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != verifyJournalOp || values["journal"] == "" || args[len(args)-1] == "--" {
		return errOperator
	}
	result, err := auditJournalFile(values["journal"], out)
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

func privateJournal(info os.FileInfo) bool {
	return info.Mode() == 0600 && info.Sys().(*syscall.Stat_t).Nlink == 1 && int(info.Sys().(*syscall.Stat_t).Uid) == os.Geteuid()
}

func auditJournalFile(path string, out io.Writer) (shadowfleet.VerifyReport, error) {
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
	// Shell append redirection can otherwise write the report or error
	// back into the same file despite our read-only input descriptor.
	stdout, _ := out.(*os.File)
	for _, fd := range []*os.File{stdout, os.Stderr} {
		if fd != nil {
			if info, e := fd.Stat(); e == nil && os.SameFile(before, info) {
				return empty, errJournalRedirect
			}
		}
	}
	if !privateJournal(before) {
		return empty, errOperator
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return empty, errOperator
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(before, opened) || !privateJournal(opened) {
		return empty, errOperator
	}
	input := &io.LimitedReader{R: f, N: opened.Size()}
	report, verifyErr := shadowfleet.VerifyJournal(input, shadowfleet.VerifyConfig{Manifest: manifest})
	if verifyErr == nil && input.N != 0 {
		return empty, errOperator
	}
	after, err := root.Lstat(name)
	if err != nil || !os.SameFile(opened, after) || !privateJournal(after) || opened.Size() != after.Size() ||
		opened.Sys().(*syscall.Stat_t).Ctim != after.Sys().(*syscall.Stat_t).Ctim {
		return empty, errOperator
	}
	return report, verifyErr
}
