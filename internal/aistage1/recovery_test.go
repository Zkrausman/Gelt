//go:build legacy_parked

package aistage1

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Release competing children through one pipe. Children run the same test
// binary with an explicit environment containing no provider configuration.
func children(t *testing.T, a approval, actions ...string) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	type child struct {
		cmd    *exec.Cmd
		action string
		output bytes.Buffer
	}
	children := make([]child, len(actions))
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close(); _ = writer.Close() }()
	for i, action := range actions {
		c := &children[i]
		c.action = action
		cmd := exec.CommandContext(ctx, "/proc/self/exe", "-test.run=^TestStage1ProcessHelper$")
		cmd.Dir = a.parent.path
		cmd.Env = []string{"GELT_STAGE1_TEST_LEDGER_ID=" + hex.EncodeToString(a.ledgerID[:]), "GELT_STAGE1_TEST_CHILD=" + action, "GOMAXPROCS=1", "GORACE=atexit_sleep_ms=0", "TMPDIR=" + os.TempDir()}
		cmd.Stdin = reader
		cmd.Stdout = &c.output
		cmd.Stderr = &c.output
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		c.cmd = cmd
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	results := make([]string, len(actions))
	for i := range children {
		c := &children[i]
		if err := c.cmd.Wait(); err != nil {
			t.Errorf("%s failed: %v %s", c.action, err, c.output.String())
		}
		results[i] = strings.TrimSpace(c.output.String())
	}
	return results
}

func TestStage1ProcessHelper(t *testing.T) {
	action := os.Getenv("GELT_STAGE1_TEST_CHILD")
	if action == "" {
		return
	}
	dir, err := os.Getwd()
	if err != nil || !strings.HasPrefix(dir, filepath.Clean(os.TempDir())+"/TestStage1") {
		t.Fatal("invalid child fixture")
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Fatal(err)
	}
	a := testApproval(t, dir)
	if n, err := hex.Decode(a.ledgerID[:], []byte(os.Getenv("GELT_STAGE1_TEST_LEDGER_ID"))); err != nil || n != len(a.ledgerID) {
		t.Fatal("invalid ledger pin")
	}
	a.reviewedScope = a.scope()
	ctx := t.Context()
	now := func() time.Time { return at }
	switch action {
	case "reserved", "consumed", "recorded":
		l, err := openLedger(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		grant, err := l.reserve(ctx, campaignID, campaignLimit, at)
		if err != nil {
			t.Fatal(err)
		}
		if action != "reserved" {
			if err := l.consume(ctx, grant, now); err != nil {
				t.Fatal(err)
			}
		}
		if action == "recorded" {
			r, ok := parseReceipt([]byte(validBody))
			if !ok {
				t.Fatal("bad fixture")
			}
			if err := l.record(ctx, grant, r); err != nil {
				t.Fatal(err)
			}
		}
		fmt.Print(action)
	case "run", "lose", "recover", "cancel-prewire", "cancel-after", "utc-before", "utc-after", "later-month":
		calls := 0
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		ticks := 0
		if action == "later-month" {
			a.validFrom = a.validFrom.AddDate(0, 1, 0)
			a.expires = a.expires.AddDate(0, 1, 0)
			a.reviewedScope = a.scope()
		}
		clock := func() time.Time {
			ticks++
			if action == "cancel-prewire" && ticks == 3 || action == "cancel-after" && ticks == 4 {
				cancel()
			}
			if (action == "utc-before" && ticks == 3) || (action == "utc-after" && ticks == 4) || action == "later-month" {
				return at.AddDate(0, 1, 0)
			}
			return at
		}
		rt := roundTrip(func(*http.Request) (*http.Response, error) {
			calls++
			if action == "lose" {
				return nil, io.ErrUnexpectedEOF
			}
			return okResponse(validBody), nil
		})
		result, err := run(ctx, a, clock, func() string { return sentinel }, func() http.RoundTripper { return rt })
		if result.Attempts != calls {
			t.Fatal("wrong transport count")
		}
		if err != nil && !errors.Is(err, errPending) && !errors.Is(err, errDenied) && !errors.Is(err, errUnquantified) && !errors.Is(err, errOverrun) {
			t.Fatal(err)
		}
		fmt.Printf("%s/%d", result.Status, calls)
	case "another", "competitor-a", "competitor-b":
		l := openTestLedger(t, a)
		// Only one micro-USD per claim. Sufficient headroom for both
		// requests rules out a coincidental campaign or monthly denial.
		grant, err := l.reserve(ctx, action, 1, at)
		if err != nil {
			fmt.Print("denied")
		} else {
			if err := l.consume(ctx, grant, now); err != nil {
				t.Fatal(err)
			}
			fmt.Print("consumed")
		}
	default:
		t.Fatal("unknown child mode")
	}
	// Simulate termination without deferred cleanup at this commit boundary.
	os.Exit(0)
}

func TestStage1CompetingProcesses(t *testing.T) {
	a := fixture(t)
	l := openTestLedger(t, a)
	got := children(t, a, "run", "run")
	if got[0] != "reconciled/1" {
		got[0], got[1] = got[1], got[0]
	}
	if got[0] != "reconciled/1" || (got[1] != "denied/0" && got[1] != "pending/0" && got[1] != "reconciled/0") {
		t.Fatalf("competing attempts %v", got)
	}
	checkState(t, l, "settled", 0, 21780, 1, 0, 0)
	b := fixture(t)
	openTestLedger(t, b)
	distinct := children(t, b, "competitor-a", "competitor-b")
	if distinct[0] != "consumed" {
		distinct[0], distinct[1] = distinct[1], distinct[0]
	}
	if distinct[0] != "consumed" || distinct[1] != "denied" {
		t.Fatalf("ample-budget claims %v", distinct)
	}
}

func TestStage1CrashAndColdStart(t *testing.T) {
	for _, phase := range []string{"reserved", "consumed", "recorded"} {
		t.Run(phase, func(t *testing.T) {
			a := fixture(t)
			if got := children(t, a, phase)[0]; got != phase {
				t.Fatalf("child state %q", got)
			}
			l := openTestLedger(t, a)
			if phase == "recorded" {
				checkState(t, l, phase, campaignLimit, 0, 1, 0, 0)
				execSQL(t, l, "UPDATE stage1_control SET operator_paused=1")
				if got := children(t, a, "recover", "recover"); got[0] != "reconciled/0" || got[1] != "reconciled/0" {
					t.Fatalf("recovery %v", got)
				}
				checkState(t, l, "settled", 0, 21780, 1, 1, 0)
			} else {
				if got := children(t, a, "run", "another"); got[0] != "pending/0" || got[1] != "denied" {
					t.Fatalf("reopened %v", got)
				}
				checkState(t, l, phase, campaignLimit, 0, 0, 0, 0)
			}
		})
	}
}

func TestStage1EntryShutdownAndRollover(t *testing.T) {
	for _, tc := range []struct{ action, phase string }{
		{"cancel-prewire", "reserved"}, {"cancel-after", "consumed"}, {"utc-before", "reserved"}, {"utc-after", "consumed"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			a := fixture(t)
			if got := children(t, a, tc.action)[0]; got != "pending/0" {
				t.Fatalf("interrupted %s", got)
			}
			l := openTestLedger(t, a)
			checkState(t, l, tc.phase, campaignLimit, 0, 0, 0, 0)
			got := children(t, a, "run", "later-month")
			if got[0] != "pending/0" || got[1] != "denied/0" {
				t.Fatalf("restart %v", got)
			}
			checkState(t, l, tc.phase, campaignLimit, 0, 0, 0, 0)
		})
	}
}

func TestStage1FailureDuringAccounting(t *testing.T) {
	for _, tc := range []struct{ action, fail, first, phase string }{
		{"lose", "", "pending/1", "unknown"},
		{"lose", "'unknown'", "hold_unconfirmed_outcome/1", "consumed"},
		{"run", "'recorded'", "pending/1", "unknown"},
		{"run", "'recorded','unknown'", "hold_unconfirmed_outcome/1", "consumed"},
		{"run", "'settled'", "pending/1", "recorded"},
	} {
		t.Run(tc.action+tc.fail, func(t *testing.T) {
			a := fixture(t)
			l := openTestLedger(t, a)
			if tc.fail != "" {
				execSQL(t, l, `CREATE TRIGGER fail_phase BEFORE UPDATE OF phase ON stage1_reservations
                WHEN NEW.phase IN (`+tc.fail+`) BEGIN SELECT RAISE(ABORT,'unavailable'); END`)
			}
			if got := children(t, a, tc.action)[0]; got != tc.first {
				t.Fatalf("failure %s", got)
			}
			receipts := 0
			if tc.phase == "recorded" {
				receipts = 1
			}
			execSQL(t, l, `UPDATE stage1_control SET operator_paused=1`)
			if got := children(t, a, "recover", "later-month"); got[0] != "pending/0" || got[1] != "denied/0" {
				t.Fatalf("still unavailable %v", got)
			}
			checkState(t, l, tc.phase, campaignLimit, 0, receipts, 1, 0)
			if tc.fail != "" {
				execSQL(t, l, "DROP TRIGGER fail_phase")
			}
			if receipts == 0 {
				execSQL(t, l, `UPDATE stage1_control SET operator_paused=0`)
				if got := children(t, a, "run")[0]; got != "pending/0" {
					t.Fatalf("missing evidence %s", got)
				}
				checkState(t, l, tc.phase, campaignLimit, 0, 0, 0, 0)
			} else {
				if got := children(t, a, "recover")[0]; got != "reconciled/0" {
					t.Fatalf("settlement %s", got)
				}
				checkState(t, l, "settled", 0, 21780, 1, 1, 0)
			}
		})
	}
}

func TestStage1RequiresExactReconciliationEvidence(t *testing.T) {
	for name, sql := range map[string]string{
		"missing":             `DELETE FROM stage1_receipts`,
		"different response":  `UPDATE stage1_receipts SET response_hash=zeroblob(32)`,
		"mismatched count":    `UPDATE stage1_receipts SET reasoning=reasoning+1`,
		"repriced":            `UPDATE stage1_receipts SET exposure=exposure+1`,
		"tampered commitment": `UPDATE stage1_receipts SET commitment=zeroblob(32)`,
		"wrong request":       `UPDATE stage1_reservations SET request_hash=zeroblob(32)`,
		"owner mismatch":      `UPDATE stage1_reservations SET owner='different'`,
		"changed price":       `UPDATE stage1_reservations SET price_version='new'`,
		"wrong month":         `UPDATE stage1_reservations SET month='2027-01'`,
		"exposure mismatch":   `UPDATE stage1_reservations SET observed_exposure=observed_exposure+1`,
	} {
		t.Run(name, func(t *testing.T) {
			a := fixture(t)
			if got := children(t, a, "recorded")[0]; got != "recorded" {
				t.Fatalf("recorded %s", got)
			}
			l := openTestLedger(t, a)
			execSQL(t, l, sql)
			execSQL(t, l, "UPDATE stage1_control SET operator_paused=1")
			if got := children(t, a, "recover")[0]; got != "pending/0" {
				t.Fatalf("recovery %s", got)
			}
			n := 1
			if name == "missing" {
				n = 0
			}
			checkState(t, l, "recorded", campaignLimit, 0, n, 1, 0)
		})
	}
}

func TestStage1LedgerCannotRearm(t *testing.T) {
	for _, scenario := range []string{"directory lost", "file lost", "empty file", "file copied", "restored in place", "stage symlink", "hard link", "parent permissions", "other ledger", "ledger nonce", "inconsistent history", "attempt marker lost", "approval changed"} {
		t.Run(scenario, func(t *testing.T) {
			a := fixture(t)
			dir := filepath.Join(a.parent.path, "stage1")
			file := filepath.Join(a.parent.path, ledgerFile)
			root, err := os.OpenRoot(a.parent.path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			original, err := root.ReadFile(ledgerFile)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := prepare(t.Context(), a.parent.path); err == nil {
				t.Fatal("reprovisioned existing state")
			}
			if got := children(t, a, "lose")[0]; got != "pending/1" {
				t.Fatalf("first attempt %s", got)
			}
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "directory lost":
				must(os.Rename(dir, dir+".lost"))
			case "file lost":
				must(os.Rename(file, file+".lost"))
			case "empty file":
				must(os.Truncate(file, 0))
			case "file copied":
				used, err := root.ReadFile(ledgerFile)
				must(err)
				must(os.Rename(file, file+".lost"))
				must(root.WriteFile(ledgerFile, used, 0600))
			case "restored in place":
				must(root.WriteFile(ledgerFile, original, 0600))
			case "stage symlink":
				must(os.Rename(dir, dir+".other"))
				must(os.Symlink(dir+".other", dir))
			case "hard link":
				must(os.Link(file, file+".link"))
			case "parent permissions":
				must(root.Chmod(".", 0755))
			case "other ledger":
				a.parent.path = fixture(t).parent.path
			case "ledger nonce":
				execSQL(t, openTestLedger(t, a), "UPDATE stage1_control SET ledger_nonce='unrelated'")
			case "inconsistent history":
				execSQL(t, openTestLedger(t, a), "DELETE FROM stage1_reservations")
			case "attempt marker lost":
				must(os.Rename(filepath.Join(a.parent.path, attemptFile), dir+".marker"))
			case "approval changed":
				a.otherGross++
			}
			a.reviewedScope = a.scope()
			res, err := run(t.Context(), a, nil, nil, nil)
			if err != errDenied || res.Attempts != 0 {
				t.Fatalf("rearm result=%+v err=%v", res, err)
			}
			if scenario == "directory lost" || scenario == "file lost" {
				if _, err := os.Lstat(file); !os.IsNotExist(err) {
					t.Fatalf("database reconstructed: %v", err)
				}
				if _, err := prepare(t.Context(), a.parent.path); err == nil {
					t.Fatal("rearmed attempted campaign")
				}
			}
		})
	}
}

func TestStage1BootstrapChecksBeforeWriting(t *testing.T) {
	for _, change := range []string{"new inode", "foreign database", "hard link", "setgid child", "public file"} {
		t.Run(change, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			dir, err := os.MkdirTemp(t.TempDir(), "private-")
			must(err)
			root, err := os.OpenRoot(dir)
			must(err)
			defer func() { _ = root.Close() }()
			must(root.Mkdir("stage1", 0700))
			must(root.WriteFile(ledgerFile, nil, 0600))
			child, err := root.Lstat("stage1")
			must(err)
			created, err := root.Lstat(ledgerFile)
			must(err)

			// Intervene after O_EXCL and before SQLite reopens the pathname.
			switch change {
			case "new inode":
				must(root.Rename(ledgerFile, "original"))
				must(root.WriteFile(ledgerFile, nil, 0600))
			case "foreign database":
				db, err := connect(dir)
				must(err)
				_, err = db.Exec("CREATE TABLE unrelated(marker INTEGER)")
				must(err)
				must(db.Close())
			case "hard link":
				must(root.Link(ledgerFile, "alias"))
			case "setgid child":
				must(root.Chmod("stage1", os.ModeSetgid|0700))
			case "public file":
				must(root.Chmod(ledgerFile, 0640))
			}
			before, err := root.ReadFile(ledgerFile)
			must(err)
			id, err := initializeBootstrap(t.Context(), dir, child, created, func() bool {
				t.Fatal("unexpected sync of refused bootstrap")
				return false
			})
			after, readErr := root.ReadFile(ledgerFile)
			must(readErr)
			if err != errDenied || id != [32]byte{} || !bytes.Equal(before, after) {
				t.Fatal("bootstrap changed or certified an unexpected file")
			}
		})
	}
}

func TestStage1BootstrapReadsCommittedFile(t *testing.T) {
	a := fixture(t)
	l := openTestLedger(t, a)
	var nonce string
	if err := l.db.QueryRow("SELECT ledger_nonce FROM stage1_control").Scan(&nonce); err != nil {
		t.Fatal(err)
	}
	// Keep the same device, inode, file length and SQLite change counter.
	// A check against the writer's cached page can miss this substitution.
	root, err := os.OpenRoot(a.parent.path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile(ledgerFile)
	if err != nil || nonce == "" || bytes.Count(data, []byte(nonce)) != 1 {
		t.Fatal("missing unique bootstrap nonce")
	}
	changed := bytes.Replace(data, []byte(nonce), bytes.Repeat([]byte{'!'}, len(nonce)), 1)
	if err := root.WriteFile(ledgerFile, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if bootstrapMatches(t.Context(), l.db, nonce) {
		t.Fatal("replaced nonce certified")
	}
}

func TestStage1InterruptedBootstrap(t *testing.T) {
	for _, tc := range []struct{ name, entry, contents string }{
		{"cancelled", ".", ""},
		{"child", "stage1", ""},
		{"empty database", ledgerFile, ""},
		{"partial database", ledgerFile, "incomplete"},
		{"attempt marker", attemptFile, "sealed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.MkdirTemp(t.TempDir(), "private-")
			if err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.entry == "." {
				cancel()
			}
			if tc.entry == "stage1" || tc.entry == ledgerFile {
				if err := root.Mkdir("stage1", 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tc.entry == ledgerFile || tc.entry == attemptFile {
				if err := root.WriteFile(tc.entry, []byte(tc.contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, statErr := root.Lstat(tc.entry)
			if id, err := prepare(ctx, dir); err != errDenied || id != [32]byte{} {
				t.Fatal("unexpected bootstrap identity")
			}
			after, err := root.Lstat(tc.entry)
			if statErr != nil || err != nil || !os.SameFile(before, after) {
				t.Fatal("bootstrap replaced an existing entry")
			}
			if tc.entry == "." || tc.entry == attemptFile {
				if _, err := root.Lstat("stage1"); !os.IsNotExist(err) {
					t.Fatal("bootstrap created state after cancellation or an attempt")
				}
			}
			if tc.entry == "stage1" {
				if _, err := root.Lstat(ledgerFile); !os.IsNotExist(err) {
					t.Fatal("bootstrap populated an existing child")
				}
			}
			if after.Mode().IsRegular() {
				if data, err := root.ReadFile(tc.entry); err != nil || string(data) != tc.contents {
					t.Fatal("bootstrap modified an existing file")
				}
			}
		})
	}
}

func TestStage1BootstrapAndReservationFailure(t *testing.T) {
	a := fixture(t)
	l := openTestLedger(t, a)
	execSQL(t, l, `CREATE TRIGGER fail_reserve BEFORE INSERT ON stage1_reservations BEGIN SELECT RAISE(ABORT,'unavailable'); END`)
	if got := children(t, a, "run")[0]; got != "denied/0" {
		t.Fatalf("reservation %s", got)
	}
	var pristine bool
	if err := l.db.QueryRow(`SELECT generation=0 AND scope IS NULL AND NOT EXISTS(SELECT 1 FROM stage1_reservations) FROM stage1_control`).Scan(&pristine); err != nil || !pristine {
		t.Fatalf("incomplete rollback %v", err)
	}
	execSQL(t, l, "DROP TRIGGER fail_reserve")
	if err := os.Rename(filepath.Join(a.parent.path, "stage1"), filepath.Join(a.parent.path, "old")); err != nil {
		t.Fatal(err)
	}
	fresh, err := prepare(t.Context(), a.parent.path)
	if err != nil || fresh == a.ledgerID {
		t.Fatalf("new bootstrap %v", err)
	}
	if got := children(t, a, "run")[0]; got != "denied/0" {
		t.Fatalf("old pin accepted new ledger %s", got)
	}
	if _, err := l.reserve(t.Context(), campaignID, campaignLimit, at); err == nil {
		t.Fatal("stale handle reserved after replacement")
	}
}

func TestStage1ReceiptIsBoundToLedger(t *testing.T) {
	source, target := fixture(t), fixture(t)
	for _, a := range []approval{source, target} {
		if got := children(t, a, "recorded")[0]; got != "recorded" {
			t.Fatalf("record %s", got)
		}
	}
	var owner string
	var digest []byte
	// The two fixtures have identical responses, prices, counts and generation.
	// Copy the remaining transaction evidence to reproduce a mismatched import.
	if err := openTestLedger(t, source).db.QueryRow(`SELECT owner,commitment FROM stage1_reservations JOIN stage1_receipts USING(id)`).Scan(&owner, &digest); err != nil {
		t.Fatal(err)
	}
	other := openTestLedger(t, target)
	if _, err := other.db.Exec(`UPDATE stage1_reservations SET owner=?`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := other.db.Exec(`UPDATE stage1_receipts SET commitment=?`, digest); err != nil {
		t.Fatal(err)
	}
	if got := children(t, target, "recover")[0]; got != "pending/0" {
		t.Fatalf("accepted transplanted evidence: %s", got)
	}
	checkState(t, other, "recorded", campaignLimit, 0, 1, 0, 0)
}

func TestStage1InFlightCompetitor(t *testing.T) {
	a := fixture(t)
	result, err := simulate(t.Context(), a, func(*http.Request) (*http.Response, error) {
		if got := children(t, a, "run", "another"); got[0] != "pending/0" || got[1] != "denied" {
			t.Fatalf("competing dispatch %v", got)
		}
		return okResponse(validBody), nil
	})
	if err != nil || result.Status != "reconciled" || result.Attempts != 1 {
		t.Fatalf("first owner=%+v err=%v", result, err)
	}
	checkState(t, openTestLedger(t, a), "settled", 0, 21780, 1, 0, 0)
}
