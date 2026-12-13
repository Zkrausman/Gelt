package ai

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A recoverable known-overrun marker must block new admissions after reopening
// the same SQLite file, even when the original reservation belongs to December.
func TestUnsettledKnownOverrunBlocksAdmissionAcrossUTCMonthReopen(t *testing.T) {
	ctx := context.Background()
	dec := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	jan := dec.Add(2 * time.Second)
	path := filepath.Join(t.TempDir(), "double-failure.db")
	original, closeOriginal := openKnownOverrunStore(t, path)
	for _, q := range []string{
		"CREATE TRIGGER fail_receipt BEFORE INSERT ON main.ai_usage_receipts BEGIN SELECT RAISE(ABORT,'mock receipt failed'); END",
		"CREATE TRIGGER fail_pause BEFORE UPDATE ON main.ai_budget_admission_state BEGIN SELECT RAISE(ABORT,'mock settlement failed'); END",
	} {
		if _, err := original.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	snap := graderSnapshot(dec)
	session, err := NewSession(snap.PinnedModel, snap.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rate := budgetTestRateCard()
	rate.MaxInputTokens, rate.MaxOutputTokens = 100, 20
	if bound, err := EstimateMaxCost(rate); err != nil || bound != 120 {
		t.Fatalf("hold=%d err=%v", bound, err)
	}
	first := budgetTestTransport(t, snap, dec)
	first.actual = 121
	a := newMockAdapter(first, original, rate)
	a.now = func() time.Time { return dec }
	result, err := a.Evaluate(ctx, session, snap, "first")
	if err == nil || !strings.Contains(err.Error(), "mock receipt failed") || !strings.Contains(err.Error(), "mock settlement failed") || errors.Is(err, errAIUsageOverrun) || first.calls.Load() != 1 || result.Proposal.Action != "" {
		t.Fatalf("expected failed receipt and rolled-back settlement, got %v", err)
	}
	if err := original.reserveAIUsage(ctx, "december-check", 1, dec); !errors.Is(err, errAIBudgetPaused) {
		t.Error("new December reservation admitted during unresolved known overrun")
	}
	assertKnownOverrunLiability(t, original, "unknown", 121, 120, 0, 0)
	// Remove the persisted fault fixtures before reopening. Do not supply the lost amount.
	for _, name := range []string{"fail_receipt", "fail_pause"} {
		if _, err := original.db.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatal(err)
		}
	}
	if err := closeOriginal(); err != nil {
		t.Fatal(err)
	}
	db, _ := openKnownOverrunStore(t, path)
	fresh := graderSnapshot(jan)
	next := budgetTestTransport(t, fresh, jan)
	b := newMockAdapter(next, db, rate)
	b.now = func() time.Time { return jan }
	if _, err := b.Evaluate(ctx, session, fresh, "january-check"); !errors.Is(err, errAIBudgetPaused) || next.calls.Load() != 0 {
		t.Errorf("expected January admission to stop before mock transport, calls=%d err=%v", next.calls.Load(), err)
	}
	assertKnownOverrunLiability(t, db, "unknown", 121, 120, 0, 0)
	if err := db.reconcileAIUsage(ctx, "first", 121, jan); !errors.Is(err, errAIUsageOverrun) {
		t.Fatalf("explicit settlement did not record the known overrun: %v", err)
	}
	assertKnownOverrunLiability(t, db, "reconciled", 121, 0, 121, 1)
}

// If the liability marker also cannot be written, a cold process must still
// deny new admission without receiving any in-memory pause or actual-usage value.
func TestUnpersistedKnownOverrunBlocksColdProcess(t *testing.T) {
	ctx := context.Background()
	dec := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	fixtureDir := newKnownOverrunFixtureDir(t)
	path := filepath.Join(fixtureDir, knownOverrunChildDatabase)
	original, closeOriginal := openKnownOverrunStore(t, path)
	for _, q := range []string{
		"CREATE TRIGGER fail_receipt BEFORE INSERT ON main.ai_usage_receipts BEGIN SELECT RAISE(ABORT,'mock receipt failed'); END",
		"CREATE TRIGGER fail_pause BEFORE UPDATE ON main.ai_budget_admission_state BEGIN SELECT RAISE(ABORT,'mock settlement failed'); END",
		"CREATE TRIGGER fail_liability BEFORE UPDATE ON main.ai_budget_reservations WHEN NEW.status = 'unknown' BEGIN SELECT RAISE(ABORT,'mock liability write failed'); END",
	} {
		if _, err := original.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	snap := graderSnapshot(dec)
	session, err := NewSession(snap.PinnedModel, snap.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rate := budgetTestRateCard()
	rate.MaxInputTokens, rate.MaxOutputTokens = 100, 20
	first := budgetTestTransport(t, snap, dec)
	first.actual = 121
	a := newMockAdapter(first, original, rate)
	a.now = func() time.Time { return dec }
	result, err := a.Evaluate(ctx, session, snap, "first")
	if err == nil || !strings.Contains(err.Error(), "mock liability write failed") || !strings.Contains(err.Error(), "durable global overrun latch persisted") || !errors.Is(err, errAIUsageEvidenceUnavailable) || strings.Contains(err.Error(), "mock settlement failed") || first.calls.Load() != 1 || result.Proposal.Action != "" {
		t.Fatalf("expected durable global overrun fallback with no proposal, got %v", err)
	}
	assertKnownOverrunLiability(t, original, "reserved", -1, 120, 0, 0)
	for _, name := range []string{"fail_receipt", "fail_pause", "fail_liability"} {
		if _, err := original.db.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatal(err)
		}
	}
	if err := closeOriginal(); err != nil {
		t.Fatal(err)
	}
	fixtureIdentity := writeKnownOverrunFixtureIdentity(t, fixtureDir)
	runKnownOverrunColdStartChild(t, fixtureDir, fixtureIdentity)
	db, _ := openKnownOverrunStore(t, path)
	var januaryRows int
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil || januaryRows != 0 {
		t.Fatalf("cold-start rejection left a January budget row: rows=%d err=%v", januaryRows, err)
	}
}

func TestKnownOverrunLatchRequiresMatchingReservation(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	db, _ := openKnownOverrunStore(t, filepath.Join(t.TempDir(), knownOverrunChildDatabase))
	if err := db.reserveAIUsage(ctx, "first", 120, at); err != nil {
		t.Fatal(err)
	}
	if err := db.persistKnownAIUsageOverrunLatch(ctx, "first", 121, 122); !errors.Is(err, errAIReservation) {
		t.Fatalf("mismatched reservation produced latch error=%v, want errAIReservation", err)
	}
	var latches int
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM ai_budget_overrun_latches`).Scan(&latches); err != nil {
		t.Fatal(err)
	}
	if latches != 0 {
		t.Fatalf("mismatched reservation persisted %d overrun latches, want 0", latches)
	}
}

const (
	knownOverrunChildMode     = "GELT_TEST_KNOWN_OVERRUN_CHILD"
	knownOverrunChildDir      = "GELT_TEST_KNOWN_OVERRUN_FIXTURE_DIR"
	knownOverrunChildIdentity = "GELT_TEST_KNOWN_OVERRUN_FIXTURE_ID"
	knownOverrunChildDatabase = "known-overrun-fixture.sqlite"
	knownOverrunFixtureMarker = ".gelt-known-overrun-fixture"
	knownOverrunURIDecoyName  = "known-overrun-"
)

func TestUnpersistedKnownOverrunColdStartChild(t *testing.T) {
	if os.Getenv(knownOverrunChildMode) != "run-fixed-b02-check" {
		return
	}
	directory := os.Getenv(knownOverrunChildDir)
	identity := os.Getenv(knownOverrunChildIdentity)
	path, err := validateKnownOverrunChildFixture(directory, identity)
	if err != nil {
		t.Fatalf("cold child rejected unsafe synthetic fixture: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := verifyKnownOverrunChildFixtureReadOnly(ctx, path); err != nil {
		t.Fatalf("cold child rejected synthetic fixture identity before mutation: %v", err)
	}
	dsn, err := knownOverrunSQLiteDSN(path, "rw")
	if err != nil {
		t.Fatalf("cold child could not build the fixed writable fixture URI: %v", err)
	}
	db, err := NewBudgetStore(dsn)
	if err != nil {
		t.Fatalf("cold child could not open synthetic budget store: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("cold child could not close synthetic budget store: %v", err)
		}
	}()
	if err := verifyKnownOverrunChildFixture(ctx, db.db); err != nil {
		t.Fatalf("cold child opened a different or invalid migrated fixture: %v", err)
	}
	jan := time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	if err := db.reserveAIUsage(ctx, "january-check", 1, jan); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("cold January admission error=%v, want durable unresolved-overrun denial", err)
	}
	var reservationID string
	var reserved, actual int64
	if err := db.db.QueryRow(`SELECT reservation_id, reserved_microusd, actual_microusd FROM ai_budget_overrun_latches`).Scan(&reservationID, &reserved, &actual); err != nil {
		t.Fatalf("cold child could not recover durable overrun latch: %v", err)
	}
	if reservationID != "first" || reserved != 120 || actual != 121 {
		t.Fatalf("cold child found overrun latch=%s/%d/%d, want first/120/121", reservationID, reserved, actual)
	}
	var januaryRows int
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil || januaryRows != 0 {
		t.Fatalf("cold-start rejection left a January budget row: rows=%d err=%v", januaryRows, err)
	}
}

func TestUnpersistedKnownOverrunColdChildRejectsUnmarkedFixture(t *testing.T) {
	directory := newKnownOverrunFixtureDir(t)
	path := filepath.Join(directory, knownOverrunChildDatabase)
	dsn, err := knownOverrunSQLiteDSN(path, "rwc")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE synthetic_sentinel (value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	output, err := invokeKnownOverrunColdStartChild(t, directory, strings.Repeat("0", 64))
	if err == nil || !bytes.Contains(output, []byte("fixture identity")) {
		t.Fatalf("unmarked fixture child result err=%v output=%s, want fail-closed identity rejection", err, output)
	}
	readOnlyDSN, err := knownOverrunSQLiteDSN(path, "ro")
	if err != nil {
		t.Fatal(err)
	}
	readOnly, err := sql.Open("sqlite", readOnlyDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := readOnly.Close(); err != nil {
			t.Errorf("close unmarked fixture inspection: %v", err)
		}
	})
	var sentinelTables, budgetTables int
	if err := readOnly.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'synthetic_sentinel'`).Scan(&sentinelTables); err != nil {
		t.Fatal(err)
	}
	if err := readOnly.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('ai_budget_reservations', 'ai_budget_overrun_latches')`).Scan(&budgetTables); err != nil {
		t.Fatal(err)
	}
	if sentinelTables != 1 || budgetTables != 0 {
		t.Fatalf("unmarked child changed fixture before identity validation: sentinelTables=%d budgetTables=%d", sentinelTables, budgetTables)
	}
}

func TestUnpersistedKnownOverrunColdChildRejectsURISensitivePathWithoutWrites(t *testing.T) {
	parent := t.TempDir()
	directory, err := os.MkdirTemp(parent, "known-overrun-?unsafe-")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, knownOverrunChildDatabase)
	fixtureURL := &url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	fixtureQuery := url.Values{}
	fixtureQuery.Set("mode", "rwc")
	fixtureURL.RawQuery = fixtureQuery.Encode()
	fixture, err := NewBudgetStore(fixtureURL.String())
	if err != nil {
		t.Fatalf("create escaped synthetic URI fixture: %v", err)
	}
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	if err := fixture.reserveAIUsage(context.Background(), "first", 120, at); err != nil {
		t.Fatal(err)
	}
	if err := fixture.persistKnownAIUsageOverrunLatch(context.Background(), "first", 120, 121); err != nil {
		t.Fatal(err)
	}
	if err := fixture.Close(); err != nil {
		t.Fatal(err)
	}
	identity := writeKnownOverrunFixtureIdentity(t, directory)
	if _, err := knownOverrunSQLiteDSN(path, "rw"); err == nil {
		t.Fatal("URI-sensitive fixture path was accepted by the shared SQLite DSN builder")
	}

	decoyPath := filepath.Join(parent, knownOverrunURIDecoyName)
	if filepath.Dir(decoyPath) != parent || decoyPath != strings.SplitN(directory, "?", 2)[0] {
		t.Fatalf("unexpected URI-decoy location %q", decoyPath)
	}
	decoyBefore := []byte("synthetic decoy must remain untouched")
	if err := os.WriteFile(decoyPath, decoyBefore, 0o600); err != nil {
		t.Fatalf("create SQLite URI decoy: %v", err)
	}
	parentRoot, err := os.OpenRoot(parent)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := parentRoot.Close(); err != nil {
			t.Errorf("close URI-decoy directory: %v", err)
		}
	})
	fixtureRoot, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := fixtureRoot.Close(); err != nil {
			t.Errorf("close URI-fixture directory: %v", err)
		}
	})
	databaseBefore, err := fixtureRoot.ReadFile(knownOverrunChildDatabase)
	if err != nil {
		t.Fatal(err)
	}
	parentEntriesBefore, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	fixtureEntriesBefore, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}

	output, err := invokeKnownOverrunColdStartChild(t, directory, identity)
	if err == nil || !bytes.Contains(output, []byte("URI-sensitive")) {
		t.Fatalf("URI-sensitive child result err=%v output=%s, want fail-closed path rejection", err, output)
	}
	assertKnownOverrunDirectoryEntries(t, parent, parentEntriesBefore)
	assertKnownOverrunDirectoryEntries(t, directory, fixtureEntriesBefore)
	databaseAfter, err := fixtureRoot.ReadFile(knownOverrunChildDatabase)
	if err != nil {
		t.Fatal(err)
	}
	decoyAfter, err := parentRoot.ReadFile(knownOverrunURIDecoyName)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(databaseBefore, databaseAfter) || !bytes.Equal(decoyBefore, decoyAfter) {
		t.Fatal("URI-sensitive child changed the fixture database or alternate destination")
	}
}

func assertKnownOverrunDirectoryEntries(t *testing.T, directory string, before []os.DirEntry) {
	t.Helper()
	after, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("read synthetic fixture directory: %v", err)
	}
	if len(after) != len(before) {
		t.Fatalf("synthetic fixture directory changed: entries=%d want=%d", len(after), len(before))
	}
	for i := range before {
		if after[i].Name() != before[i].Name() {
			t.Fatalf("synthetic fixture directory entry %d changed: got=%q want=%q", i, after[i].Name(), before[i].Name())
		}
	}
}

func writeKnownOverrunFixtureIdentity(t *testing.T, directory string) string {
	t.Helper()
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		t.Fatalf("could not create synthetic fixture identity: %v", err)
	}
	identity := hex.EncodeToString(token[:])
	markerPath := filepath.Join(directory, knownOverrunFixtureMarker)
	if err := os.WriteFile(markerPath, []byte(identity), 0o600); err != nil {
		t.Fatalf("could not mark synthetic fixture directory: %v", err)
	}
	return identity
}

func newKnownOverrunFixtureDir(t *testing.T) string {
	t.Helper()
	directory, err := os.MkdirTemp(t.TempDir(), "known-overrun-")
	if err != nil {
		t.Fatalf("could not create private synthetic fixture directory: %v", err)
	}
	return directory
}

func validateKnownOverrunChildFixture(directory, identity string) (path string, resultErr error) {
	if len(identity) != 64 {
		return "", errors.New("invalid synthetic fixture identity")
	}
	if _, err := hex.DecodeString(identity); err != nil {
		return "", errors.New("invalid synthetic fixture identity")
	}
	if !filepath.IsAbs(directory) || filepath.Clean(directory) != directory {
		return "", errors.New("fixture directory must be an absolute clean path")
	}
	if strings.ContainsAny(directory, "?#%") {
		return "", errors.New("fixture directory contains SQLite URI-sensitive characters")
	}
	tempRoot := os.Getenv("TMPDIR")
	if tempRoot == "" {
		tempRoot = os.TempDir()
	}
	tempRoot, err := filepath.Abs(tempRoot)
	if err != nil {
		return "", fmt.Errorf("resolve test temporary root: %w", err)
	}
	directory, err = filepath.Abs(directory)
	if err != nil {
		return "", fmt.Errorf("resolve fixture directory: %w", err)
	}
	relative, err := filepath.Rel(tempRoot, directory)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("fixture directory is outside the parent test temporary root")
	}
	resolvedRoot, err := filepath.EvalSymlinks(tempRoot)
	if err != nil {
		return "", fmt.Errorf("resolve test temporary root: %w", err)
	}
	if filepath.Clean(resolvedRoot) != tempRoot {
		return "", errors.New("test temporary root contains a symlink")
	}
	resolvedDirectory, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return "", fmt.Errorf("resolve fixture directory: %w", err)
	}
	if filepath.Clean(resolvedDirectory) != directory {
		return "", errors.New("fixture directory path contains a symlink")
	}
	resolvedRelative, err := filepath.Rel(resolvedRoot, resolvedDirectory)
	if err != nil || resolvedRelative == "." || resolvedRelative == ".." || strings.HasPrefix(resolvedRelative, ".."+string(filepath.Separator)) {
		return "", errors.New("resolved fixture directory escaped the parent test temporary root")
	}
	current := tempRoot
	parts := strings.Split(relative, string(filepath.Separator))
	var directoryInfo os.FileInfo
	for index, part := range parts {
		current = filepath.Join(current, part)
		// #nosec G703 -- each component is beneath the checked temp root; this lstat rejects symlinks before opening the fixture root.
		info, err := os.Lstat(current)
		if err != nil {
			return "", fmt.Errorf("inspect fixture directory path: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("fixture directory path contains a symlink")
		}
		if !info.IsDir() {
			return "", errors.New("fixture directory path contains a non-directory component")
		}
		if index == len(parts)-1 {
			directoryInfo = info
		}
	}
	if directoryInfo == nil || directoryInfo.Mode().Perm()&0o077 != 0 {
		return "", errors.New("fixture directory is not a private real directory")
	}
	// #nosec G703 -- directory is an absolute, temp-root-contained path whose components were checked above.
	root, err := os.OpenRoot(directory)
	if err != nil {
		return "", fmt.Errorf("open validated fixture directory: %w", err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close validated fixture directory: %w", closeErr))
		}
	}()
	openedDirectoryInfo, err := root.Stat(".")
	if err != nil {
		return "", fmt.Errorf("inspect opened fixture directory: %w", err)
	}
	if !os.SameFile(directoryInfo, openedDirectoryInfo) {
		return "", errors.New("fixture directory changed after symlink validation")
	}
	markerInfo, err := root.Lstat(knownOverrunFixtureMarker)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 || markerInfo.Mode().Perm()&0o077 != 0 {
		return "", errors.New("fixture identity marker is missing or unsafe")
	}
	marker, err := root.ReadFile(knownOverrunFixtureMarker)
	if err != nil || string(marker) != identity {
		return "", errors.New("fixture identity marker does not match the parent")
	}
	databaseInfo, err := root.Lstat(knownOverrunChildDatabase)
	if err != nil || !databaseInfo.Mode().IsRegular() || databaseInfo.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("fixture database is missing or unsafe")
	}
	return filepath.Join(directory, knownOverrunChildDatabase), nil
}

func verifyKnownOverrunChildFixtureReadOnly(ctx context.Context, path string) (resultErr error) {
	dsn, err := knownOverrunSQLiteDSN(path, "ro")
	if err != nil {
		return fmt.Errorf("build read-only fixture URI: %w", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("open fixture read-only: %w", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close fixture preflight: %w", closeErr))
		}
	}()
	if err := verifyKnownOverrunChildFixture(ctx, db); err != nil {
		return fmt.Errorf("read-only fixture identity: %w", err)
	}
	return nil
}

func verifyKnownOverrunChildFixture(ctx context.Context, db *sql.DB) error {
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("read fixture identity: %w", err)
	}
	var reservations, latches, januaryRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_budget_reservations WHERE id = 'first' AND reserved_microusd = 120 AND status = 'reserved' AND actual_microusd IS NULL`).Scan(&reservations); err != nil {
		return fmt.Errorf("read synthetic reservation identity: %w", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_budget_overrun_latches WHERE reservation_id = 'first' AND reserved_microusd = 120 AND actual_microusd = 121`).Scan(&latches); err != nil {
		return fmt.Errorf("read synthetic overrun identity: %w", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_monthly_budget WHERE month = '2027-01'`).Scan(&januaryRows); err != nil {
		return fmt.Errorf("read January fixture identity: %w", err)
	}
	if reservations != 1 || latches != 1 || januaryRows != 0 {
		return fmt.Errorf("unexpected synthetic fixture state: reservations=%d latches=%d januaryRows=%d", reservations, latches, januaryRows)
	}
	return nil
}

func knownOverrunSQLiteDSN(path, mode string) (string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return "", errors.New("SQLite fixture path must be absolute and clean")
	}
	if strings.ContainsAny(path, "?#%") {
		return "", errors.New("SQLite fixture path contains URI-sensitive characters")
	}
	if mode != "ro" && mode != "rw" && mode != "rwc" {
		return "", errors.New("unsupported SQLite fixture mode")
	}
	u := &url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	query := url.Values{}
	query.Set("mode", mode)
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func runKnownOverrunColdStartChild(t *testing.T, directory, identity string) {
	t.Helper()
	output, err := invokeKnownOverrunColdStartChild(t, directory, identity)
	if err != nil {
		t.Fatalf("cold recovery child rejected the expected durable fence: %v\n%s", err, output)
	}
}

func invokeKnownOverrunColdStartChild(t *testing.T, directory, identity string) ([]byte, error) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("could not resolve test executable for cold recovery: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// #nosec G204 -- executable is this test binary and the test selector is fixed.
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestUnpersistedKnownOverrunColdStartChild$")
	cmd.Env = []string{
		knownOverrunChildMode + "=run-fixed-b02-check",
		knownOverrunChildDir + "=" + directory,
		knownOverrunChildIdentity + "=" + identity,
		"TMPDIR=" + os.TempDir(),
	}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("cold recovery child exceeded its fixed timeout: %s", output)
	}
	return output, err
}

func TestUnpersistedKnownOverrunLatchFailureWarnsRestart(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "all-fallback-writes-fail.db")
	db, _ := openKnownOverrunStore(t, path)
	for _, query := range []string{
		"CREATE TRIGGER fail_receipt BEFORE INSERT ON main.ai_usage_receipts BEGIN SELECT RAISE(ABORT,'mock receipt failed'); END",
		"CREATE TRIGGER fail_pause BEFORE UPDATE ON main.ai_budget_admission_state BEGIN SELECT RAISE(ABORT,'mock settlement failed'); END",
		"CREATE TRIGGER fail_liability BEFORE UPDATE ON main.ai_budget_reservations WHEN NEW.status = 'unknown' BEGIN SELECT RAISE(ABORT,'mock liability write failed'); END",
		"CREATE TRIGGER fail_latch BEFORE INSERT ON main.ai_budget_overrun_latches BEGIN SELECT RAISE(ABORT,'mock latch write failed'); END",
	} {
		if _, err := db.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := graderSnapshot(at)
	session, err := NewSession(snapshot.PinnedModel, snapshot.PinnedEffort)
	if err != nil {
		t.Fatal(err)
	}
	rate := budgetTestRateCard()
	rate.MaxInputTokens, rate.MaxOutputTokens = 100, 20
	transport := budgetTestTransport(t, snapshot, at)
	transport.actual = 121
	adapter := newMockAdapter(transport, db, rate)
	adapter.now = func() time.Time { return at }
	result, err := adapter.Evaluate(ctx, session, snapshot, "first")
	if err == nil || !strings.Contains(err.Error(), "mock liability write failed") || !strings.Contains(err.Error(), "mock latch write failed") || !strings.Contains(err.Error(), "process restart cannot be guaranteed") || !errors.Is(err, errAIUsageEvidenceUnavailable) || transport.calls.Load() != 1 || result.Proposal.Action != "" {
		t.Fatalf("expected explicit process-local-only failure with no proposal, got %v", err)
	}
	assertKnownOverrunLiability(t, db, "reserved", -1, 120, 0, 0)
	if err := db.reserveAIUsage(ctx, "same-process-check", 1, at); !errors.Is(err, errAIBudgetPaused) {
		t.Fatalf("local guard did not deny after every durable fallback failed: %v", err)
	}
}

func assertKnownOverrunLiability(t *testing.T, db *BudgetStore, status string, actual, held, spent, paused int64) {
	t.Helper()
	var gotStatus string
	var gotActual sql.NullInt64
	var gotHeld, gotSpent, gotPaused, receipts int64
	if err := db.db.QueryRow(`SELECT r.status, r.actual_microusd, b.reserved_microusd, b.spent_microusd, p.paused, (SELECT COUNT(*) FROM ai_usage_receipts WHERE reservation_id = 'first') FROM ai_budget_reservations r JOIN ai_monthly_budget b ON r.month = b.month CROSS JOIN ai_budget_admission_state p WHERE r.id = 'first'`).Scan(&gotStatus, &gotActual, &gotHeld, &gotSpent, &gotPaused, &receipts); err != nil {
		t.Fatal(err)
	}
	var actualValue int64 = -1
	if gotActual.Valid {
		actualValue = gotActual.Int64
	}
	if gotStatus != status || actualValue != actual || gotHeld != held || gotSpent != spent || gotPaused != paused || receipts != 0 {
		t.Fatalf("known-overrun liability status=%s actual=%d held=%d spent=%d paused=%d receipts=%d", gotStatus, actualValue, gotHeld, gotSpent, gotPaused, receipts)
	}
}

func openKnownOverrunStore(t *testing.T, path string) (*BudgetStore, func() error) {
	t.Helper()
	dsn, err := knownOverrunSQLiteDSN(path, "rwc")
	if err != nil {
		t.Fatalf("build known-overrun SQLite fixture URI: %v", err)
	}
	db, err := NewBudgetStore(dsn)
	if err != nil {
		t.Fatalf("open known-overrun test store: %v", err)
	}
	closed := false
	closeStore := func() error {
		if closed {
			return nil
		}
		closed = true
		return db.Close()
	}
	t.Cleanup(func() {
		if !closed {
			if err := closeStore(); err != nil {
				t.Errorf("close known-overrun test store: %v", err)
			}
		}
	})
	return db, closeStore
}
