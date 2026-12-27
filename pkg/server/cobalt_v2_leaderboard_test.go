package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const boardSetting = "GELT_COBALT_LEADERBOARD"

// Synthetic comparison.v1 data only. Alpaca reverses the first two ranks.
// A long recurring ratio exercises the compiled runner's >512-byte scores.
func syntheticBoard(t *testing.T, count int) string {
	t.Helper()
	digest := strings.Repeat("a", 64)
	tape := map[string]any{"first_utc": "2023-01-01T00:00:00Z", "last_utc": "2024-01-01T00:00:00Z",
		"sessions": 252, "sha256": digest}
	var rows []any
	tuples := []manifestTuple{
		{"macro6_120d", "donchian_55_20", "fixed"},
		{"macro6_120d", "volcap_55_20", "fixed"},
		{"macro6_lowvol_60", "volcap_55_20", "fixed"},
		{"macro6_trend200", "volcap_55_20", "fixed"},
		{"macro6_lowvol_60", "volcap_55_20", "invvol"},
		{"macro6_trend200", "volcap_55_20", "invvol"},
		{"macro6_lowvol_60", "volcap_55_20", "spyscale"},
		{"macro6_skew252_monthly", "volcap_55_20", "fixed"},
		{"macro6_skew252_monthly", "volcap_55_20", "invvol"},
		{"macro6_120d", "volcap_55_20", "invvol"},
		{"macro6_120d", "donchian_55_20", "invvol"},
		{"macro6_120d", "volcap_55_20", "fixed_25bp"},
		{"macro6_lowvol_60", "volcap_55_20", "fixed_25bp"},
		{"macro6_monthmin_veto", "volcap_55_20", "fixed"},
		{"macro6_monthmin_veto", "volcap_55_20", "invvol"},
		{"macro6_120d", "signedvar_55_20", "invvol"},
		{"macro6_120d", "signedvar_55_20", "fixed_25bp"},
		{"macro6_lowvol_60", "signedvar_55_20", "invvol"},
		{"macro6_lowvol_60", "signedvar_55_20", "fixed_25bp"},
		{"macro6_120d", "signedvar_volcap_55_20", "invvol"},
		{"macro6_120d", "signedvar_volcap_55_20", "fixed_25bp"},
		{"macro6_lowvol_60", "signedvar_volcap_55_20", "invvol"},
		{"macro6_lowvol_60", "signedvar_volcap_55_20", "fixed_25bp"},
	}
	for i, tuple := range tuples[:count] {
		candidate := fmt.Sprintf("example-%d", i+1)
		profile := "legacy_etf_5_5_crypto_15_25_bp"
		if tuple.allocator == "invvol" || tuple.allocator == "fixed_25bp" {
			profile = "batch23_etf_5_5_crypto_25_25_bp"
		}
		venues := map[string]any{}
		for _, venue := range []string{"coinbase", "alpaca"} {
			rank := i + 1
			if venue == "alpaca" && rank <= 2 {
				rank = 3 - rank
			}
			evaluation := "EVALUATED"
			if rank == count {
				evaluation = "FAIL"
			}
			runs := map[string]any{}
			for tier, net := range map[string]string{
				"1x": "1/" + strings.Repeat("9", 640), "2x": strconv.Itoa(6 - rank), "3x": "-50/3",
			} {
				trips := 0
				if tier == "3x" {
					trips = 1
				}
				runs[tier] = map[string]any{"net_return_pct": net, "max_dd_pct": "20/3",
					"breaker_trips": trips, "hard": trips, "peak": trips}
			}
			venues[venue] = map[string]any{"evaluation": evaluation, "cost_profile": profile,
				"rank": rank, "report_sha256": digest, "runs": runs}
		}
		rows = append(rows, map[string]any{"candidate": candidate, "manifest": candidate + ".json",
			"manifest_sha256": digest, "etf_variant": tuple.etf, "crypto_variant": tuple.crypto,
			"allocator": tuple.allocator, "enforce_breaker": true, "venues": venues})
	}
	raw, err := json.Marshal(map[string]any{
		"schema": "gelt.barbell.comparison.v1", "split": "trainval", "holdout_materialized": false,
		"status": "NOT_QUALIFIED", "route": "ROUTE_SHADOW_ONLY", "tier3_locked": true,
		"evaluator_sha256": digest, "venue_order": []string{"coinbase", "alpaca"},
		"tapes": map[string]any{"coinbase": tape, "alpaca": tape, "etf": tape}, "rows": rows,
	})
	mustCobalt(t, err)
	return string(raw)
}

func boardState(t *testing.T, h http.Handler, count int) manifestBoard {
	t.Helper()
	body := opsRequest(t, h, "GET", "/api/state?leaderboard=private.json&qualification=PASS", 200)
	for _, forbidden := range []string{"50/3", "20/3", "private.json", "PASS", ".json", "sha256", "first_utc", "last_utc", "cost_profile"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("unexpected leaderboard output %q", forbidden)
		}
	}
	var doc struct {
		Board manifestBoard `json:"leaderboard"`
	}
	mustCobalt(t, json.Unmarshal([]byte(body), &doc))
	b := doc.Board
	if !b.Tier3Locked || b.Route != "ROUTE_SHADOW_ONLY" || b.Qualification != "NOT_QUALIFIED" || b.OwnerFloor != "0.000207247" {
		t.Fatal("missing leaderboard locks")
	}
	if count == 0 {
		if b.Status != "UNAVAILABLE" || b.Rows != nil {
			t.Fatal("expected unavailable without claims")
		}
	} else if b.Status != "AVAILABLE" || len(b.Rows) != count {
		t.Fatalf("got %s, %d rows, want %d", b.Status, len(b.Rows), count)
	}
	return b
}

func TestCobaltManifestBoard(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "private.json")
	t.Setenv(boardSetting, "")
	off := NewCobaltConsole(CobaltFiles{})
	t.Setenv(boardSetting, path)
	on := NewCobaltConsole(CobaltFiles{}).(*console)
	t.Setenv(boardSetting, "")
	boardState(t, on, 0)
	page := opsRequest(t, on, "GET", "/", 200)
	for _, want := range []string{"Train+Val Manifest Leaderboard", "manifestBoard(s.leaderboard)", "manifestBoard(null)", "function manifestBoard", "#board-results", "aria-pressed", "run.breaker_trips"} {
		if !strings.Contains(page, want) {
			t.Fatalf("missing %s", want)
		}
	}
	opsRequest(t, on, "POST", "/api/state", 405)
	opsRequest(t, on, "GET", "/api/leaderboard", 404)
	root, err := os.OpenRoot(filepath.Dir(path))
	mustCobalt(t, err)
	defer func() { _ = root.Close() }()
	for _, count := range []int{7, 9, 11, 15, 19, 23} {
		raw := syntheticBoard(t, count)
		writeBench(t, path, raw)
		boardState(t, off, 0)
		view := boardState(t, on, count)
		for i, row := range view.Rows {
			if row.Conjunction != (i >= 19) || row.Plateau != "" || len(row.Venues) != 2 || row.Candidate != fmt.Sprintf("example-%d", i+1) || !row.Enforce {
				t.Fatal("wrong manifest")
			}
			for _, venue := range []string{"coinbase", "alpaca"} {
				score := row.Venues[venue]
				rank := i + 1
				if venue == "alpaca" && rank <= 2 {
					rank = 3 - rank
				}
				if score.Rank != rank || (score.Evaluation == "FAIL") != (rank == count) || len(score.Runs) != 3 {
					t.Fatal("wrong venue score")
				}
				for tier, want := range map[string]string{"1x": "0.00", "2x": strconv.Itoa(6-rank) + ".00", "3x": "-16.67"} {
					got := score.Runs[tier]
					trips := "0"
					if tier == "3x" {
						trips = "1"
					}
					if got.Net.String() != want || got.DD.String() != "6.67" || got.Trips.String() != trips {
						t.Fatalf("%s %s: got %+v", venue, tier, got)
					}
				}
			}
		}
		after, err := root.ReadFile("private.json")
		mustCobalt(t, err)
		if string(after) != raw {
			t.Fatal("publication changed")
		}
	}
	before := on.fingerprint()
	mustCobalt(t, os.Remove(path))
	on.checked = time.Time{}
	if on.fingerprint() == before {
		t.Fatal("withdrawal did not change refresh fingerprint")
	}
	boardState(t, on, 0)
}

func TestCobaltManifestBoardBatch30(t *testing.T) {
	raw, err := os.ReadFile("../../docs/research/barbell500-unified-trainval-leaderboard.json")
	mustCobalt(t, err)
	path := filepath.Join(clockFixtureDir(t), "private.json")
	t.Setenv(boardSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	writeBench(t, path, string(raw))
	view := boardState(t, h, 15)

	var publication map[string]any
	mustCobalt(t, json.Unmarshal(raw, &publication))
	rows := publication["rows"].([]any)
	reject := func() {
		t.Helper()
		bad, err := json.Marshal(publication)
		mustCobalt(t, err)
		writeBench(t, path, string(bad))
		boardState(t, h, 0)
	}
	matched := 0
	for i, value := range rows {
		row := value.(map[string]any)
		if view.Rows[i].Candidate != row["candidate"] || view.Rows[i].Allocator != row["allocator"] {
			t.Fatalf("wrong candidate or allocator at rank %d", i+1)
		}
		if row["allocator"] != "fixed_25bp" {
			continue
		}
		matched++
		for _, value := range row["venues"].(map[string]any) {
			score := value.(map[string]any)
			score["cost_profile"] = "legacy_etf_5_5_crypto_15_25_bp"
			reject()
			score["cost_profile"] = "batch23_etf_5_5_crypto_25_25_bp"
		}
	}
	if matched != 2 {
		t.Fatalf("got %d fixed_25bp manifests, want 2", matched)
	}
	publication["rows"] = rows[:14]
	reject()
}

func TestCobaltManifestBoardPrivate(t *testing.T) {
	dir := clockFixtureDir(t)
	path := filepath.Join(dir, "private.json")
	raw := syntheticBoard(t, 7)
	exact := raw + strings.Repeat(" ", manifestBoardLimit-len(raw))
	writeBench(t, path, exact)
	t.Setenv(boardSetting, path)
	on := NewCobaltConsole(CobaltFiles{})
	boardState(t, on, 7)
	writeBench(t, path, exact+" ")
	boardState(t, on, 0)
	writeBench(t, path, raw)
	link := filepath.Join(dir, "link")
	mustCobalt(t, os.Symlink(path, link))
	alias := filepath.Join(t.TempDir(), "alias")
	mustCobalt(t, os.Symlink(dir, alias))
	for _, bad := range []string{"private.json", dir, dir + "/./private.json", link, filepath.Join(alias, "private.json")} {
		t.Setenv(boardSetting, bad)
		boardState(t, NewCobaltConsole(CobaltFiles{}), 0)
	}
	// Restricted names must fail even for otherwise valid synthetic boards.
	mustCobalt(t, os.Mkdir(filepath.Join(dir, "gelt-datalake"), 0700))
	for _, name := range []string{"sealed-holdout-fixture.json", "gelt-datalake/fixture.json"} {
		bad := filepath.Join(dir, name)
		writeBench(t, bad, raw)
		t.Setenv(boardSetting, bad)
		boardState(t, NewCobaltConsole(CobaltFiles{}), 0)
	}
	for _, mode := range []os.FileMode{0400, 0640, 0644, 0700} {
		mustCobalt(t, os.Chmod(path, mode))
		boardState(t, on, 0)
	}
	mustCobalt(t, os.Chmod(path, 0600))
	boardState(t, on, 7)
	mustCobalt(t, os.Link(path, filepath.Join(dir, "extra")))
	boardState(t, on, 0)
}

func TestCobaltManifestBoardMalformed(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "private.json")
	t.Setenv(boardSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	valid := syntheticBoard(t, 7)
	writeBench(t, path, valid)
	boardState(t, h, 7)
	for _, pair := range [][2]string{
		{"comparison.v1", "comparison.v2"}, {"trainval", "other"}, {"NOT_QUALIFIED", "PASS"},
		{"ROUTE_SHADOW_ONLY", "other"}, {`"tier3_locked":true`, `"tier3_locked":false`},
		{`"holdout_materialized":false`, `"holdout_materialized":null`},
		{"2024-01-01", "2025-09-11"}, {"example-1", "example-2"}, {"example-1", "../example"},
		{"macro6_120d", "macro6_unknown"}, {"donchian_55_20", "volcap_55_20"},
		{`"rank":2`, `"rank":1`}, {`"rank":2`, `"rank":2,"Rank":2`},
		{`"net_return_pct":"4"`, `"net_return_pct":"6"`},
		{`"breaker_trips":0`, `"breaker_trips":null`}, {`"breaker_trips":0,`, ""},
		{`"breaker_trips":0`, `"breaker_trips":1`}, {"20/3", "100.00001"}, {"20/3", "1/0"},
		{"-50/3", "-90.00001"}, {"-50/3", "1e99"}, {"-50/3", strings.Repeat("1", 4097)},
		{"3x", "4x"}, {"alpaca", "unlisted"}, {"EVALUATED", "PASS"}, {"max_dd_pct", "MAX_DD_PCT"},
		{"example-1", "\xff"}, {`"split"`, `"qualification":"PASS","split"`},
	} {
		bad := strings.Replace(valid, pair[0], pair[1], 1)
		if bad == valid {
			t.Fatalf("missing mutation target %q", pair[0])
		}
		writeBench(t, path, bad)
		boardState(t, h, 0)
	}
	// A later, valid fixed tuple cannot replace a missing historical tuple.
	mixed := strings.Replace(syntheticBoard(t, 11), "macro6_skew252_monthly", "macro6_monthmin_veto", 1)
	for _, bad := range []string{"", valid + "{}", syntheticBoard(t, 6), syntheticBoard(t, 8), syntheticBoard(t, 10), mixed} {
		writeBench(t, path, bad)
		boardState(t, h, 0)
	}
}

func TestCobaltManifestBoardExactRanks(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "private.json")
	t.Setenv(boardSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	// Both scores display as 4.00. Alpaca rank 2 is first in file order.
	raw := strings.Replace(syntheticBoard(t, 7), `"net_return_pct":"5"`, `"net_return_pct":"40001/10000"`, 1)
	writeBench(t, path, raw)
	view := boardState(t, h, 7)
	if view.Rows[0].Venues["coinbase"].Runs["2x"].Net.String() != "4.00" {
		t.Fatal("wrong displayed score")
	}
	writeBench(t, path, strings.Replace(raw, "40001/10000", "39999/10000", 1))
	boardState(t, h, 0)
}

func TestCobaltManifestBoardProducerNames(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "private.json")
	t.Setenv(boardSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	raw := strings.NewReplacer(`"example-1"`, `"Barbell 500"`, `"example-1.json"`, `"v1.0.json"`).Replace(syntheticBoard(t, 7))
	writeBench(t, path, raw)
	if got := boardState(t, h, 7).Rows[0].Candidate; got != "Barbell 500" {
		t.Fatalf("candidate = %q", got)
	}
	for _, pair := range [][2]string{
		{"Barbell 500", "   "}, {"Barbell 500", `Barbell\n500`},
		{"v1.0.json", "../v1.0.json"}, {"v1.0.json", "v1.0.txt"},
	} {
		bad := strings.Replace(raw, pair[0], pair[1], 1)
		if bad == raw {
			t.Fatal("missing name mutation target")
		}
		writeBench(t, path, bad)
		boardState(t, h, 0)
	}
}

func TestCobaltManifestBoardBreakerWireError(t *testing.T) {
	// Force a real WireDecimal conversion failure with an invalid scale.
	if _, ok := manifestCount(1, -1); ok {
		t.Fatal("accepted invalid wire scale")
	}
	if trips, ok := manifestCount(0, 0); !ok || trips.String() != "0" {
		t.Fatal("lost explicit zero breaker count")
	}
}

// Extend the published aggregate with invented scores. No tape is opened.
func plateauBoard(t *testing.T, count int) string {
	t.Helper()
	reference, err := os.ReadFile("../../docs/research/barbell500-unified-trainval-leaderboard.json")
	mustCobalt(t, err)
	var ref, board map[string]json.RawMessage
	mustCobalt(t, json.Unmarshal(reference, &ref))
	mustCobalt(t, json.Unmarshal([]byte(syntheticBoard(t, count)), &board))
	var original, rows []json.RawMessage
	mustCobalt(t, json.Unmarshal(ref["rows"], &original))
	mustCobalt(t, json.Unmarshal(board["rows"], &rows))
	rows = append(original, rows[15:]...)
	board["rows"], err = json.Marshal(rows)
	mustCobalt(t, err)
	board["tapes"] = ref["tapes"]
	board["evaluator_sha256"] = json.RawMessage(`"3ee96f0e6651c893f9c8c1c553f45b6d678510c2138942804051e3ae12b8bf9b"`)
	source, err := os.ReadFile("../../docs/research/batch31-120d-plateau-and-btc-var.json")
	mustCobalt(t, err)
	var meta struct {
		Passed    int `json:"passed_neighbors"`
		Neighbors int `json:"neighbors"`
	}
	mustCobalt(t, json.Unmarshal(source, &meta))
	board["plateau"] = fmt.Appendf(nil, `{"candidate":"barbell500-120d-volcap-invvol","verified":true,"neighbors":%d,"passed_neighbors":%d,"source_sha256":"%x"}`,
		meta.Neighbors, meta.Passed, sha256.Sum256(source))
	raw, err := json.Marshal(board)
	mustCobalt(t, err)
	return string(raw)
}

func TestCobaltManifestBoardPlateau(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "private.json")
	t.Setenv(boardSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	valid := plateauBoard(t, 19)
	writeBench(t, path, valid)
	view := boardState(t, h, 19)
	for i, row := range view.Rows {
		if i == 0 {
			if row.Candidate != "barbell500-120d-volcap-invvol" || row.Plateau != "26/26" {
				t.Fatal("missing VolCap center badge")
			}
		} else if row.Plateau != "" {
			t.Fatal("badge on another row")
		}
	}
	for _, pair := range [][2]string{
		{"3ee96f0e6651c893f9c8c1c553f45b6d678510c2138942804051e3ae12b8bf9b", strings.Repeat("0", 64)},
		{`"evaluator_sha256":"3`, `"evaluator_sha256":"4`},
		{`"verified":true`, `"verified":false`}, {`"verified":true`, `"verified":true,"Verified":true`},
		{`"neighbors":26`, `"neighbors":27`}, {`"passed_neighbors":26`, `"passed_neighbors":25`},
		{`"neighbors":26`, `"neighbors":"26"`}, {`"verified":true,`, ""},
		{`"source_sha256":"0`, `"source_sha256":"1`}, {`"plateau":`, `"unknown":`},
		{"barbell500-120d-volcap-invvol", "barbell500-120d-signedvar-invvol"},
		{`"sessions":921`, `"sessions":920`}, {`"enforce_breaker":true`, `"enforce_breaker":false`},
		{`"report_sha256":"3`, `"report_sha256":"4`}, {`"net_return_pct":"`, `"net_return_pct":"1`},
		{"signedvar_55_20", "signedvar_volcap_55_20"}, {"signedvar_55_20", "volcap_55_20"},
	} {
		bad := strings.Replace(valid, pair[0], pair[1], 1)
		if bad == valid {
			t.Fatalf("missing mutation target %q", pair[0])
		}
		writeBench(t, path, bad)
		boardState(t, h, 0)
	}
	var board map[string]json.RawMessage
	mustCobalt(t, json.Unmarshal([]byte(valid), &board))
	var rows []json.RawMessage
	mustCobalt(t, json.Unmarshal(board["rows"], &rows))
	reject := func(items []json.RawMessage) {
		t.Helper()
		var err error
		board["rows"], err = json.Marshal(items)
		mustCobalt(t, err)
		raw, err := json.Marshal(board)
		mustCobalt(t, err)
		writeBench(t, path, string(raw))
		boardState(t, h, 0)
	}
	// A genuine center on the old 15-row comparison cannot carry the extension.
	reject(rows[:15])
	board["plateau"] = json.RawMessage("null")
	reject(rows)
	delete(board, "plateau")
	for _, n := range []int{16, 17, 18} {
		reject(rows[:n])
	}
	reject(append(rows, rows[0]))
	for i := 15; i < 19; i++ {
		original := rows[i]
		rows[i] = json.RawMessage(strings.Replace(string(original), "batch23_etf_5_5_crypto_25_25_bp", "legacy_etf_5_5_crypto_15_25_bp", 1))
		reject(rows)
		rows[i] = original
	}
}

func TestCobaltManifestBoardConjunction(t *testing.T) {
	path := filepath.Join(clockFixtureDir(t), "private.json")
	t.Setenv(boardSetting, path)
	h := NewCobaltConsole(CobaltFiles{})
	valid := plateauBoard(t, 23)
	writeBench(t, path, valid)
	for i, row := range boardState(t, h, 23).Rows {
		if row.Conjunction != (i >= 19) || (row.Plateau == "26/26") != (i == 0) {
			t.Fatalf("misplaced signal or plateau at %d", i)
		}
	}
	for _, pair := range [][2]string{
		{"signedvar_volcap_55_20", "signedvar_55_20"},
		{"signedvar_volcap_55_20", "volcap_55_20"},
		{"signedvar_volcap_55_20", "signedvar_volcap_20_55"},
		{`"passed_neighbors":26`, `"passed_neighbors":25`},
		{`"evaluator_sha256":"3`, `"evaluator_sha256":"4`},
		{"barbell500-120d-volcap-invvol", "example-20"},
		{`"sessions":921`, `"sessions":922`},
	} {
		bad := strings.Replace(valid, pair[0], pair[1], 1)
		if bad == valid {
			t.Fatalf("missing mutation target %q", pair[0])
		}
		writeBench(t, path, bad)
		boardState(t, h, 0)
	}
	var doc map[string]json.RawMessage
	mustCobalt(t, json.Unmarshal([]byte(valid), &doc))
	var rows []json.RawMessage
	mustCobalt(t, json.Unmarshal(doc["rows"], &rows))
	delete(doc, "plateau")
	reject := func(items []json.RawMessage) {
		t.Helper()
		var err error
		doc["rows"], err = json.Marshal(items)
		mustCobalt(t, err)
		raw, err := json.Marshal(doc)
		mustCobalt(t, err)
		writeBench(t, path, string(raw))
		boardState(t, h, 0)
	}
	for _, n := range []int{20, 21, 22} {
		reject(rows[:n])
	}
	reject(append(rows, rows[0]))
	reject(append(rows[:18:18], rows[19]))
	for i := 19; i < 23; i++ {
		original := rows[i]
		for _, venue := range []string{"coinbase", "alpaca"} {
			prefix := `"` + venue + `":{"cost_profile":"`
			rows[i] = json.RawMessage(strings.Replace(string(original), prefix+"batch23_etf_5_5_crypto_25_25_bp", prefix+"legacy_etf_5_5_crypto_15_25_bp", 1))
			reject(rows)
		}
		rows[i] = original
	}
}
