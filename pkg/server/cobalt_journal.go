package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"gelt/internal/money"
)

const journalLimit = 64 << 10

// A 24-hour run can sample both partial five-minute slots at its edges.
const maxJournalSlots = 24*60/5 + 1

// The configured directory is an offline export of a single BRK150 window.
// No receipt paths, identifiers or free-form producer text cross this boundary.
type paperJournal struct {
	Status   string           `json:"status"`
	Evidence *journalEvidence `json:"evidence,omitempty"`
}

type journalEvidence struct {
	Slot       string             `json:"slot"`
	State      string             `json:"state"`
	Decision   string             `json:"decision"`
	Pairs      int                `json:"pairs"`
	Gaps       int                `json:"gaps"`
	LastSample *time.Time         `json:"last_sample_utc,omitempty"`
	Coverage   *money.WireDecimal `json:"pair_coverage_pct,omitempty"`
	GapRate    *money.WireDecimal `json:"gap_pct,omitempty"`
}

type journalDir string

func configuredJournal() journalDir {
	return exportJournal(os.Getenv("GELT_PAPER_JOURNAL_DIR"))
}

// NewPaperJournalHandler projects one explicit offline export using the same
// path and receipt checks as the terminal. An empty path is unavailable.
func NewPaperJournalHandler(path string) http.Handler {
	return exportJournal(path)
}

func exportJournal(path string) journalDir {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || path == filepath.Dir(path) {
		return ""
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if strings.EqualFold(part, ".gelt-brk150-paper") {
			return ""
		}
	}
	return journalDir(path)
}

func (dir journalDir) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Only GET and HEAD are supported.", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(dir.snapshot())
	}
}

// Verify each opened directory before reading anything below it.
func openJournalChild(parent *os.Root, name string, expected os.FileInfo) *os.Root {
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil
	}
	opened, err := child.Stat(".")
	if err != nil || !os.SameFile(expected, opened) {
		_ = child.Close()
		return nil
	}
	return child
}

// Walk one directory at a time, rejecting links and changed identities.
func (dir journalDir) open() *os.Root {
	if dir == "" {
		return nil
	}
	path := string(dir)
	base := filepath.VolumeName(path) + string(filepath.Separator)
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, base), string(filepath.Separator)) {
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
	}
	return root
}

func (dir journalDir) snapshot() paperJournal {
	unavailable := paperJournal{Status: "UNAVAILABLE"}
	root := dir.open()
	if root == nil {
		return unavailable
	}
	defer func() { _ = root.Close() }()
	name := "terminal"
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		name = "progress"
		info, err = root.Lstat(name)
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > journalLimit {
		return unavailable
	}
	// A concurrent replacement with a pipe must not stall the viewer.
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return unavailable
	}
	defer func() { _ = file.Close() }()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return unavailable
	}
	raw, err := io.ReadAll(io.LimitReader(file, journalLimit+1))
	if err != nil || int64(len(raw)) != info.Size() {
		return unavailable
	}
	if name == "progress" {
		// The producer prefixes the exact checkpoint bytes with a hex SHA-256.
		const prefix = 2 * sha256.Size
		if len(raw) <= prefix {
			return unavailable
		}
		sum := sha256.Sum256(raw[prefix:])
		if hex.EncodeToString(sum[:]) != string(raw[:prefix]) {
			return unavailable
		}
		raw = raw[prefix:]
	}
	evidence := decodeJournal(raw, name == "progress")
	if evidence == nil {
		return unavailable
	}
	return paperJournal{Status: "SNAPSHOT", Evidence: evidence}
}

func decodeJournal(raw []byte, checkpoint bool) *journalEvidence {
	var started, expires, last, ended *time.Time
	var state, decision *string
	var pairs, gaps *int
	if !utf8.Valid(raw) || !json.Valid(raw) || readSourceFields(raw,
		sourceField{"Started", &started}, sourceField{"Expires", &expires}, sourceField{"LastSample", &last}, sourceField{"Ended", &ended},
		sourceField{"State", &state}, sourceField{"Decision", &decision}, sourceField{"Pairs", &pairs}, sourceField{"Gaps", &gaps},
	) != nil || started == nil || expires == nil || last == nil || ended == nil || state == nil || decision == nil || pairs == nil || gaps == nil {
		return nil
	}
	// The supervisor records its first start before checking the prepared
	// expiry. In that case only an empty expired terminal is consistent.
	if !expires.After(*started) && (checkpoint || *state != "expired" || *decision != "NO_DECISION" || *pairs != 0 || *gaps != 0) {
		return nil
	}
	if started.IsZero() || expires.IsZero() || expires.Sub(*started) > 24*time.Hour ||
		*pairs < 0 || *pairs > maxJournalSlots || *gaps < 0 || *gaps > maxJournalSlots-*pairs || (*pairs == 0) != last.IsZero() ||
		(!last.IsZero() && (last.Before(*started) || last.After(*expires))) {
		return nil
	}
	switch *decision {
	case "NO_DECISION", "LONG", "CASH", "unknown":
	default:
		return nil
	}
	e := &journalEvidence{Slot: expires.UTC().Format(time.DateOnly), Decision: *decision, Pairs: *pairs, Gaps: *gaps}
	if checkpoint {
		if *state != "" || !ended.IsZero() {
			return nil
		}
		e.State = "checkpoint"
	} else {
		switch *state {
		case "expired", "stopped", "clock fault", "worker timeout", "supervision lost", "worker stopped", "persistence failure":
		default:
			return nil
		}
		if ended.Before(*started) || ended.Before(*last) || (*state == "expired" && ended.Before(*expires)) {
			return nil
		}
		e.State = *state
	}
	if !last.IsZero() {
		utc := last.UTC()
		e.LastSample = &utc
	}
	if total := *pairs + *gaps; total > 0 {
		// Only observed slots enter these ratios. Never infer a rate for 0/0.
		denom := money.Int(int64(total))
		coverage, err := money.NewWireDecimal(money.Int(int64(*pairs)*100).Quo(denom), 2)
		if err != nil {
			return nil
		}
		gapRate, err := money.NewWireDecimal(money.Int(int64(*gaps)*100).Quo(denom), 2)
		if err != nil {
			return nil
		}
		e.Coverage, e.GapRate = &coverage, &gapRate
	}
	return e
}
