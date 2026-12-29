//go:build linux

package shadowfleet

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gelt/internal/money"
)

// JournalPaths returns a fresh, ordered allowlist. Never enumerate private
// state or follow a path supplied by a receipt.
func JournalPaths() [4]string {
	return [4]string{
		"barbell-forward/barbell.invvol.forward.json",
		"barbell-forward/barbell.cappedcore.invvol.forward.json",
		"barbell-lifecycle/barbell.cappedcore.lifecycle.json",
		"options-audit/options.ledger.json",
	}
}

const DefaultJournalMaxBytes int64 = 64 << 20

var errIntegrity = errors.New("journal integrity check failed")

// JournalPathAllowed is a lexical precondition. Callers must also pin every
// directory component and refuse links before opening any file.
func JournalPathAllowed(path string) bool {
	if !filepath.IsAbs(path) || path == "/" || filepath.Clean(path) != path {
		return false
	}
	lower := strings.ToLower(path)
	return !strings.Contains(lower, "sealed-holdout") && !strings.Contains(lower, "gelt-datalake") &&
		!strings.Contains(lower, ".env")
}

func PrivateJournal(info os.FileInfo) bool {
	if info == nil || info.Mode() != 0600 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1 && int(stat.Uid) == os.Geteuid()
}

type JournalReceipt struct {
	Path  string    `json:"path"`
	Bytes int64     `json:"bytes"`
	AsOf  time.Time `json:"as_of"`
}

type JournalSummary struct {
	Valid              bool              `json:"valid"`
	Tier3Locked        bool              `json:"tier3_locked"`
	OwnerBTCFloor      money.Decimal     `json:"owner_btc_floor"`
	PermissionsChecked int               `json:"permissions_checked"`
	TailsChecked       int               `json:"tails_checked"`
	BytesUsed          int64             `json:"bytes_used"`
	MaxBytes           int64             `json:"max_bytes"`
	Receipts           [4]JournalReceipt `json:"receipts"`
}

// JournalRead must return the exact, canonical producer bytes after checking
// the complete schema, including nested locks and financial identities.
// The CLI owns the producer types. This package owns the common checks.
type JournalRead func(path string, size int64) ([]byte, error)

// VerifyJournalSet preflights the entire quota before the first read.
// No partial success or private path escapes on failure.
func VerifyJournalSet(files [4]os.FileInfo, maxBytes int64, floor string, read JournalRead) (JournalSummary, error) {
	var empty JournalSummary
	reserved, err := money.Parse(floor)
	if err != nil || reserved != money.MustParse("0.000207247") || maxBytes <= 0 || read == nil {
		return empty, errIntegrity
	}
	s := JournalSummary{MaxBytes: maxBytes, OwnerBTCFloor: reserved}
	for i, path := range JournalPaths() {
		info := files[i]
		limit := int64(512 << 10)
		if i == 2 {
			limit = 64 << 10
		}
		if !PrivateJournal(info) || info.Name() != filepath.Base(path) || info.Size() <= 0 ||
			info.Size() > limit || info.Size() > maxBytes-s.BytesUsed {
			return empty, errIntegrity
		}
		s.Receipts[i] = JournalReceipt{Path: path, Bytes: info.Size()}
		s.BytesUsed += info.Size()
		s.PermissionsChecked++
	}
	var first journalClock
	for i, file := range s.Receipts {
		raw, err := read(file.Path, file.Bytes)
		if err != nil || int64(len(raw)) != file.Bytes {
			return empty, errIntegrity
		}
		clock, err := checkJournalClock(i, raw)
		if err != nil {
			return empty, errIntegrity
		}
		// These are parallel books on one publication, not consecutive
		// bars. The options cohort has its own independent session clock.
		switch i {
		case 0:
			first = clock
		case 1:
			if first.AsOf != clock.AsOf || first.Start != clock.Start || first.Bars != clock.Bars ||
				first.ETFStart != clock.ETFStart || first.ETFBars != clock.ETFBars ||
				first.CryptoSHA != clock.CryptoSHA || first.ETFSHA != clock.ETFSHA {
				return empty, errIntegrity
			}
		case 2:
			if first.AsOf != clock.AsOf || first.CryptoSHA != clock.CryptoSHA || first.ETFSHA != clock.ETFSHA {
				return empty, errIntegrity
			}
		}
		s.Receipts[i].AsOf = clock.AsOf
		s.TailsChecked++
	}
	s.Valid, s.Tier3Locked = true, true
	return s, nil
}

type journalClock struct {
	Locked    bool      `json:"tier3_locked"`
	Route     string    `json:"route"`
	AsOf      time.Time `json:"as_of"`
	Start     time.Time `json:"crypto_first_date"`
	Bars      int       `json:"bars_processed"`
	ETFStart  time.Time `json:"etf_first_date"`
	ETFBars   int       `json:"etf_bars_processed"`
	CryptoSHA string    `json:"crypto_tape_sha256"`
	ETFSHA    string    `json:"etf_tape_sha256"`
	Sessions  []struct {
		At time.Time `json:"at"`
	} `json:"sessions"`
}

func checkJournalClock(index int, raw []byte) (journalClock, error) {
	var c journalClock
	// Only lifecycle and ledger publications commit with LF. Forward
	// snapshots commit at the closing brace of one compact JSON object.
	if index >= 2 {
		if len(raw) == 0 || raw[len(raw)-1] != '\n' {
			return c, errIntegrity
		}
		raw = raw[:len(raw)-1]
	}
	if len(raw) == 0 || raw[0] != '{' || raw[len(raw)-1] != '}' ||
		json.Unmarshal(raw, &c) != nil || !c.Locked || c.Route != "ROUTE_SHADOW_ONLY" {
		return c, errIntegrity
	}
	if index == 3 {
		if len(c.Sessions) < 2 || !c.AsOf.IsZero() {
			return c, errIntegrity
		}
		for _, day := range c.Sessions {
			if day.At.Location() != time.UTC || !day.At.After(c.AsOf) {
				return c, errIntegrity
			}
			c.AsOf = day.At
		}
		return c, nil
	}
	if c.AsOf.Location() != time.UTC || c.AsOf.IsZero() || c.AsOf != c.AsOf.Truncate(24*time.Hour) ||
		c.CryptoSHA == "" || c.ETFSHA == "" || c.CryptoSHA == c.ETFSHA {
		return c, errIntegrity
	}
	if index < 2 && (c.Bars <= 0 || c.Bars > CoinbaseLimit || c.Start != c.AsOf.AddDate(0, 0, -c.Bars)) {
		return c, errIntegrity
	}
	return c, nil
}
