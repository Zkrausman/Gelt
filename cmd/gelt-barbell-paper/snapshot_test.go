package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/barbellpaper"
)

const envFixture = "APCA_API_KEY_ID=fakeKey808\nAPCA_API_SECRET_KEY=fakeSecret808\nAPCA_API_BASE_URL=" + paperOrigin + "\n"
const acct = `{"equity":"500","cash":"500.001"}`
const btc = `[{"symbol":"BTCUSD","side":"long","qty":"0.001207247","qty_available":"0.001207247","current_price":"50000"}]`
const buys = `[{"side":"buy","symbol":"GLD","notional":"100"},{"side":"buy","symbol":"GLD","qty":"1","limit_price":"100.001"},{"side":"sell","symbol":"ETHUSD"}]`

func clock() time.Time { return time.Date(2025, 7, 2, 15, 0, 0, 0, time.UTC) }

func setupFetch(t *testing.T) (string, []string) {
	t.Helper()
	// The shared Go build cache can be group-writable. Use a sticky test parent.
	t.Setenv("GOTMPDIR", "/tmp")
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.Chmod(".", 0700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"origin":"https://paper-api.alpaca.markets","purpose":"fetch-snapshot","route":"ROUTE_SHADOW_ONLY","tier3_locked":true,"OwnerBTCFloor":"0.000207247"}`
	fixture(t, dir, "manifest.json", manifest)
	fixture(t, dir, "OWNER_APPROVED", fmt.Sprintf(`{"packet":"SUPERVISED_PAPER_SOAK_2","manifest_sha256":"%x","approved_at":"2025-07-02T15:00:00Z","expires_at":"2025-07-02T16:00:00Z"}`, sha256.Sum256([]byte(manifest))))
	fixture(t, dir, "paper.env", envFixture)
	return dir, []string{"--fetch-snapshot", "--state-dir", dir, "--out", "snapshot.json"}
}

func TestSnapshotCLI(t *testing.T) {
	dir, args := setupFetch(t)
	dest := fixture(t, dir, "snapshot.json", "previous")
	calls := 0
	rt := roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.String() != paperOrigin+[]string{"/v2/account", "/v2/positions", "/v2/orders?status=open"}[calls] ||
			r.Header.Get("APCA-API-KEY-ID") != "fakeKey808" || r.Header.Get("APCA-API-SECRET-KEY") != "fakeSecret808" {
			t.Fatal("wrong request")
		}
		calls++
		return response(200, []string{acct, btc, buys}[calls-1]), nil
	})
	var out bytes.Buffer
	if err := runWith(t.Context(), args, &out, rt, clock); err != nil || calls != 3 || out.Len() != 0 {
		t.Fatal("fetch failed", err, calls)
	}
	raw, info, err := read(dest, ".json")
	want := `{"at":"2025-07-02T15:00:00Z","equity":"500.00","free_cash":"300.00","positions":[{"symbol":"BTC/USD","qty":"0.001207247","available":"0.001207247","price":"50000.000000000"}],"pending_buys":["GLD"]}`
	if err != nil || info.Mode() != 0600 || string(raw) != want {
		t.Fatal("snapshot content or mode")
	}
	receipt := fmt.Sprintf(`{"schema":"gelt.barbell.forward.v1","crypto_tape_sha256":"%s","etf_tape_sha256":"%s",
"strategy":"barbell500-lowvol-capped-core-invvol","mode":"invvol","state":"active","as_of":"2025-07-02T00:00:00Z",
"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY","status":"NOT_QUALIFIED","equity":"500.00","reserve_cash":"50.00",
"etf_cap":"200.00","crypto_cap":"225.00","max_dd_pct":"0.000000","breaker_trips":0,"etf_held":"QQQ","crypto_held":"",
"bars_processed":90,"etf_bars_processed":60,"crypto_first_date":"2025-04-03T00:00:00Z","etf_first_date":"2025-04-04T00:00:00Z"}`, strings.Repeat("a", 64), strings.Repeat("b", 64))
	p, err := (barbellpaper.Pricing{}).Reconcile([]byte(receipt), raw)
	if err != nil || len(p.Intents) != 2 || p.Intents[0].Order == nil || p.Intents[0].Order.Qty.String() != "0.001000000" || p.Intents[1].Deferred != "PENDING_BUY" {
		t.Fatal("floor or pending buy", err)
	}
}

func TestBeforeTransport(t *testing.T) {
	dir, args := setupFetch(t)
	blocked := func(extra ...string) {
		t.Helper()
		rt := roundTrip(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected request"); return nil, nil })
		var out bytes.Buffer
		err := runWith(t.Context(), append(args, extra...), &out, rt, clock)
		if err == nil || strings.Contains(err.Error(), "fake") || out.Len() != 0 {
			t.Fatal("unsafe gate")
		}
	}
	for _, flag := range []string{"--mock-replies=x", "--mock-journal=x", "--mock-journal=", "--dry-run=false", "--out=other.json", "--forward=x"} {
		blocked(flag)
	}
	for _, bad := range []string{"", envFixture + "OTHER=x", envFixture + envFixture, strings.Replace(envFixture, paperOrigin, paperOrigin+"/v2", 1), strings.Replace(envFixture, "fakeKey808", "", 1)} {
		fixture(t, dir, "paper.env", bad)
		blocked()
	}
	fixture(t, dir, "paper.env", envFixture)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	must(err)
	must(root.Chmod(".", 0755))
	blocked()
	must(root.Chmod(".", 0700))
	for _, name := range []string{"paper.env", "OWNER_APPROVED", "manifest.json"} {
		path, alias := filepath.Join(dir, name), filepath.Join(t.TempDir(), "alias")
		must(root.Chmod(name, 0644))
		blocked()
		must(root.Chmod(name, 0600))
		must(os.Link(path, alias))
		blocked()
		must(os.Remove(alias))
		must(os.Rename(path, alias))
		blocked()
		must(os.Symlink(alias, path))
		blocked()
		must(os.Remove(path))
		must(os.Rename(alias, path))
	}
	must(root.Close())
	blocked("--dry-run=false", "--dry-run=true")
	must(os.Symlink("paper.env", filepath.Join(dir, "snapshot.json")))
	blocked()
	must(os.Remove(filepath.Join(dir, "snapshot.json")))
	fixture(t, dir, "OWNER_APPROVED", "{}")
	blocked()
}

func TestRevocationAndBadData(t *testing.T) {
	dir, args := setupFetch(t)
	old := fixture(t, dir, "snapshot.json", "old")
	calls := 0
	rt := roundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		fixture(t, dir, "OWNER_APPROVED", "{}")
		return response(200, acct), nil
	})
	err := runWith(t.Context(), args, io.Discard, rt, clock)
	if b, _, e := read(old, ".json"); e != nil || string(b) != "old" || err == nil || calls != 1 {
		t.Fatal("revocation")
	}
	for _, bad := range [][3]string{
		{`{"cash":"1","equity":"1.001"}`, btc, buys}, {`{"equity":"1","cash":"2","cash":"3"}`, btc, buys},
		{acct, "null", buys}, {acct, strings.Replace(btc, "long", "short", 1), buys},
		{acct, strings.Replace(btc, "0.001207247", "0.0012072471", 1), buys}, {acct, btc, "null"},
		{acct, btc, `[{"symbol":"GLD","side":"buy"}]`}, {acct, btc, strings.Replace(buys, "GLD", "OTHER", 1)},
	} {
		if _, err := convert(clock(), []byte(bad[0]), []byte(bad[1]), []byte(bad[2])); err == nil {
			t.Fatal("accepted unsafe data")
		}
	}
}

func TestSnapshotExpiryAndEmptyLists(t *testing.T) {
	dir, args := setupFetch(t)
	rt := roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v2/account" {
			return response(200, acct), nil
		}
		return response(200, "[]"), nil
	})
	for _, shift := range []time.Duration{-time.Second, time.Hour} {
		if runWith(t.Context(), args, io.Discard, rt, func() time.Time { return clock().Add(shift) }) == nil {
			t.Fatal("outside approval")
		}
	}
	if err := runWith(t.Context(), args, io.Discard, rt, clock); err != nil {
		t.Fatal(err)
	}
	raw, _, err := read(filepath.Join(dir, "snapshot.json"), ".json")
	if err != nil || !bytes.Contains(raw, []byte(`"free_cash":"500.001","positions":[],"pending_buys":[]`)) {
		t.Fatal("empty lists or subcent balance")
	}
}
