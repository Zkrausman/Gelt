//go:build gelt_btc_paper

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	accountID = "11111111-1111-4111-8111-111111111111"
	orderID   = "22222222-2222-4222-8222-222222222222"
	release   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

type fixture struct {
	brokerID                                                                                            string
	intentDir                                                                                           string
	activityStart                                                                                       string
	t                                                                                                   *testing.T
	mu                                                                                                  sync.Mutex
	home                                                                                                string
	now                                                                                                 instant
	lookups, higherAt, posts, deletes, reads                                                            int
	client, status, filled, cash, positions, open, activities                                           string
	duplicateID, otherClient, duplicateStatus, wrongQty, wrongAccount, redirect, lost, missing, wrongID bool
}

func setup(t *testing.T) *fixture {
	return &fixture{t: t, home: t.TempDir(), now: instant{time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), 100, "synthetic"}, status: "new", filled: "0", cash: "200.00", positions: "[]", open: "[]", activities: "[]"}
}
func (f *fixture) runner() runner {
	s, e := openStore(f.home)
	if e != nil {
		f.t.Fatal(e)
	}
	f.t.Cleanup(func() { _ = s.dir.Close() })
	return runner{paperAPI{"test-only", "fake", f}, s, release, func() instant { return f.now }}
}
func (f *fixture) prepare() []string {
	return []string{"--prepare", accountID, release, "2030-01-02T00:00:00Z", "1.00", "100", "1", "101", "200"}
}
func (f *fixture) perform(args ...string) receipt {
	f.t.Helper()
	r, err := f.runner().execute(f.t.Context(), args)
	if err != nil {
		f.t.Fatal(args[0], err)
	}
	return r
}
func (f *fixture) deny(args ...string) {
	f.t.Helper()
	if _, err := f.runner().execute(f.t.Context(), args); err == nil {
		f.t.Fatal("unexpected success", args[0])
	}
}
func (f *fixture) arm() string {
	r := f.perform(f.prepare()...)
	if r.Status != "prepared" || len(r.ClientID) > 48 {
		f.t.Fatal("prepare")
	}
	f.perform("--verify-rollback", r.Approval)
	return r.Approval
}

func (f *fixture) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Scheme != "https" || r.URL.Host != "paper-api.alpaca.markets" || r.Host != r.URL.Host || r.URL.User != nil || r.GetBody != nil ||
		r.Header.Get("APCA-API-KEY-ID") != "test-only" || r.Header.Get("APCA-API-SECRET-KEY") != "fake" {
		f.t.Error("route or auth")
		return nil, errHold
	}
	h := http.Header{"Content-Type": {"application/json"}}
	status := 200
	body := ""
	f.reads++
	switch r.Method + " " + r.URL.Path {
	case "GET /v2/account":
		id := accountID
		if f.wrongAccount {
			id = orderID
		}
		body = fmt.Sprintf(`{"id":%q,"currency":"USD","status":"ACTIVE","trading_blocked":false,"account_blocked":false,"cash":%q,"unused":0,"unused":null}`, id, f.cash)
	case "GET /v2/orders":
		if r.URL.RawQuery != "limit=1&status=open" {
			f.t.Error("filtered open list")
		}
		body = f.open
	case "GET /v2/positions":
		body = f.positions
	case "GET /v2/account/activities":
		start := f.activityStart
		if start == "" {
			start = "2030-01-01T00:00:00Z"
		}
		if r.URL.Query().Get("after") != start || r.URL.Query().Get("direction") != "asc" {
			f.t.Error("activity scope")
		}
		body = f.activities
	case "POST /v2/orders":
		f.posts++
		raw, e := io.ReadAll(r.Body)
		var w wire
		if e != nil || json.Unmarshal(raw, &w) != nil || w != (wire{"BTC/USD", "1.00", "buy", "limit", "gtc", "100", w.Client}) || len(w.Client) != 44 || r.URL.RawQuery != "" {
			f.t.Error("order")
		}
		dir := f.intentDir
		if dir == "" {
			dir = filepath.Join(f.home, ".gelt-btc-paper-once")
		}
		root, e := os.OpenRoot(dir)
		if e != nil {
			f.t.Error("missing journal")
			return nil, errHold
		}
		defer func() { _ = root.Close() }()
		data, e := root.ReadFile("intent")
		if e != nil || !strings.HasSuffix(string(data), "\n101\n"+w.Client+"\n"+string(raw)) {
			f.t.Error("no durable reservation before POST")
		}
		f.client = w.Client
		if f.lost {
			return nil, context.DeadlineExceeded
		}
		body = f.order()
	case "GET /v2/orders:by_client_order_id":
		if f.client == "" || r.URL.Query().Get("client_order_id") != f.client {
			f.t.Error("different identity")
		}
		f.lookups++
		if f.lookups == f.higherAt {
			f.filled = "0.40"
		}
		if f.missing {
			status = 404
		} else {
			body = f.order()
			if f.otherClient {
				body = strings.Replace(body, f.client, "different", 1)
			}
			if f.duplicateID {
				body = strings.Replace(body, `"id":`, `"id":"other","id":`, 1)
			}
			if f.duplicateStatus {
				body = strings.Replace(body, `"status":`, `"status":"new","status":`, 1)
			}
		}
	case "DELETE /v2/orders/" + orderID:
		f.deletes++
		status = 204
	default:
		f.t.Error("unexpected operation")
		return nil, errHold
	}
	if f.redirect {
		status = 307
		h.Set("Location", "https://example.invalid/")
	}
	return &http.Response{Request: r, StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
}
func (f *fixture) order() string {
	id := orderID
	if f.brokerID != "" {
		id = f.brokerID
	}
	if f.wrongID {
		id = accountID
	}
	qty := "1"
	if f.wrongQty {
		qty = "2"
	}
	return fmt.Sprintf(`{"id":%q,"client_order_id":%q,"symbol":"BTCUSD","asset_class":"crypto","side":"buy","type":"limit","time_in_force":"gtc","limit_price":"100.00","qty":%q,"filled_qty":%q,"status":%q,"unused":{"metadata":null}}`, id, f.client, qty, f.filled, f.status)
}

func TestLostAcknowledgement(t *testing.T) {
	f := setup(t)
	pin := f.arm()
	f.lost = true
	f.deny("--submit-once", pin)
	f.missing = true
	f.deny("--inspect", pin)
	f.deny("--submit-once", pin)
	f.missing = false
	f.now.UTC = f.now.UTC.Add(25 * time.Hour)
	f.perform("--stop")
	f.status = "partially_filled"
	f.filled = "0.4"
	if r := f.perform("--inspect", pin); !r.Hold || r.BrokerID != orderID {
		t.Fatal("open after Stop")
	}
	f.deny("--cancel", pin, accountID)
	f.wrongAccount = true
	f.deny("--cancel", pin, orderID)
	f.wrongAccount = false
	if r := f.perform("--cancel", pin, orderID); r.Status != "cancel_acknowledged" || !r.Hold {
		t.Fatal("204 released")
	}
	f.deny("--cancel", pin, orderID)
	f.status = "pending_cancel"
	f.filled = "0.50"
	if !f.perform("--inspect", pin).Hold {
		t.Fatal("pending")
	}
	f.status = "canceled"
	f.cash = "150"
	f.positions = `[{"symbol":"BTCUSD","asset_class":"crypto","side":"long","qty":"0.499"}]`
	a := `{"id":"one","activity_type":"FILL","symbol":"BTCUSD","order_id":"` + orderID + `","side":"buy","qty":"0.40","price":"100"}`
	b := strings.ReplaceAll(strings.ReplaceAll(a, "one", "two"), "0.40", "0.10")
	fee := `{"id":"fee","activity_type":"CFEE","symbol":"BTCUSD","net_amount":"0","qty":"-0.001"}`
	f.activities = "[" + a + "," + b + "]"
	if !f.perform("--inspect", pin).Hold {
		t.Fatal("missing fee")
	}
	f.activities = "[" + a + "," + fee + "]"
	if !f.perform("--inspect", pin).Hold {
		t.Fatal("missing fill")
	}
	f.activities = "[" + b + "," + a + "," + a + "," + fee + "]"
	f.open = `[{"id":"` + accountID + `","client_order_id":"unrelated"}]`
	if !f.perform("--inspect", pin).Hold {
		t.Fatal("open order")
	}
	f.open = "[]"
	f.cash = "149"
	if !f.perform("--inspect", pin).Hold {
		t.Fatal("cash")
	}
	f.cash = "150"
	f.positions = "[]"
	if !f.perform("--inspect", pin).Hold {
		t.Fatal("missing position")
	}
	f.positions = `[{"symbol":"BTCUSD","asset_class":"crypto","side":"long","qty":"0.499"}]`
	r := f.perform("--inspect", pin)
	if r.Hold || r.Status != "canceled" || r.settlement == nil || r.ClosingCashUSD != "150" || r.UniqueActivities != 3 || !same(r.FeeBTC, num("0.001")) || !same(r.ResidualBTC, num("0.499")) || f.posts != 1 || f.deletes != 1 {
		t.Fatal(r)
	}
	f.filled = "0"
	f.deny("--inspect", pin)
	f.deny("--submit-once", pin)
}

func TestPaperOnly(t *testing.T) {
	tr := fixedTransport()
	if tr.Proxy != nil || !tr.DisableKeepAlives || tr.Protocols.HTTP2() || tr.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("insecure transport")
	}
	for _, bad := range []string{"wrong-account", "funds", "redirect", "position", "open", "release", "fee", "overlong", "zero", "live-flag"} {
		t.Run(bad, func(t *testing.T) {
			f := setup(t)
			args := f.prepare()
			switch bad {
			case "wrong-account":
				f.wrongAccount = true
			case "funds":
				f.cash = "99"
			case "redirect":
				f.redirect = true
			case "position":
				f.positions = "[{}]"
			case "open":
				f.open = `[{"id":"` + accountID + `","client_order_id":"unrelated"}]`
			case "release":
				args[2] = "other"
			case "fee":
				args[7] = "100"
			case "overlong":
				args[3] = "2030-01-02T00:00:01Z"
			case "zero":
				args[4] = "0"
			case "live-flag":
				args = append(args, "--base-url", "https://example.invalid")
			}
			f.deny(args...)
			if f.posts != 0 || f.deletes != 0 || bad == "redirect" && f.reads != 1 {
				t.Fatal("side effect")
			}
		})
	}
}

func TestStops(t *testing.T) {
	for _, fault := range []string{"stop", "expiry", "boot", "restart", "baseline", "owner", "rollback", "account"} {
		t.Run(fault, func(t *testing.T) {
			f := setup(t)
			pin := f.perform(f.prepare()...).Approval
			if fault != "owner" {
				f.perform("--verify-rollback", pin)
			}
			switch fault {
			case "stop":
				f.perform("--stop")
			case "expiry":
				f.now.UTC = f.now.UTC.Add(24 * time.Hour)
			case "boot":
				f.now.Boot += int64(24 * time.Hour)
			case "restart":
				f.now.Epoch = "next"
			case "baseline":
				f.cash = "201"
			case "rollback":
				f.now.UTC = f.now.UTC.Add(-time.Second)
			case "account":
				f.wrongAccount = true
			}
			f.deny("--submit-once", pin)
			f.now = setup(t).now
			f.cash = "200"
			f.wrongAccount = false
			f.deny("--submit-once", pin)
			if f.posts != 0 {
				t.Fatal("no fence")
			}
		})
	}
}

func TestConcurrentAndConflictingBrokerID(t *testing.T) {
	f := setup(t)
	pin := f.arm()
	first, second := f.runner(), f.runner()
	var wg sync.WaitGroup
	for _, r := range []runner{first, second} {
		wg.Go(func() { _, _ = r.execute(t.Context(), []string{"--submit-once", pin}) })
	}
	wg.Wait()
	if f.posts != 1 {
		t.Fatal("submission count", f.posts)
	}
	f.wrongID = true
	f.filled = "0.40"
	f.deny("--inspect", pin)
	f.wrongID = false
	f.filled = "0"
	f.status = "rejected"
	if r := f.perform("--inspect", pin); !r.Hold || r.Status != "reconciliation_pending" {
		t.Fatal("forgot conflicting broker identity", r)
	}
	f.deny("--submit-once", pin)
}

func TestCleanZeroFillRejection(t *testing.T) {
	f := setup(t)
	pin := f.arm()
	f.perform("--submit-once", pin)
	f.status = "rejected"
	if r := f.perform("--inspect", pin); r.Hold || r.Status != "rejected" {
		t.Fatal(r)
	}
	f.deny("--submit-once", pin)
}

type crashTransport struct{ f *fixture }

func (c crashTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := c.f.RoundTrip(req)
	if req.Method == http.MethodPost && err == nil && !c.f.t.Failed() {
		// Parent retains the fake broker's acceptance across abrupt child exit.
		_, _ = fmt.Print(c.f.client)
		os.Exit(77)
	}
	return res, err
}

func TestProcessCrash(t *testing.T) {
	f := setup(t)
	if pin := os.Getenv("GELT_BTC_FIXTURE_CHILD"); len(pin) == 64 {
		f.home = "."
		r := f.runner()
		r.api.rt = crashTransport{f}
		_, _ = r.execute(t.Context(), []string{"--submit-once", pin})
		t.Fatal("missing simulated acceptance")
	}
	pin := f.arm()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G204 -- only this test executable and a constant selector.
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestProcessCrash$")
	cmd.Dir = f.home
	cmd.Env = []string{"GELT_BTC_FIXTURE_CHILD=" + pin}
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 77 || string(out) != "btc-"+pin[:40] {
		t.Fatalf("child %v %q", err, out)
	}
	f.client = string(out)
	f.deny("--submit-once", pin)
	if got := f.perform("--inspect", pin); !got.Hold || got.BrokerID != orderID || f.posts != 0 {
		t.Fatal("recovery", got)
	}
}

func TestFinalFence(t *testing.T) {
	f := setup(t)
	pin := f.arm()
	r := f.runner()
	r.now = func() instant {
		if !r.state.absent("intent") {
			f.now.Boot += int64(24 * time.Hour)
		}
		return f.now
	}
	if _, err := r.execute(t.Context(), []string{"--submit-once", pin}); err == nil || f.posts != 0 || r.state.absent("intent") {
		t.Fatal("expiry at commit")
	}
	f.deny("--submit-once", pin)
}

func TestStopStatFailure(t *testing.T) {
	// A regular file supports flock and fsync but lookup beneath it fails
	// with ENOTDIR. A failed lookup must never acknowledge Stop.
	file, err := os.CreateTemp(t.TempDir(), "not-a-dir")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if (store{file}).stop() == nil {
		t.Fatal("acknowledged unproven marker")
	}
}

func TestTerminalContradictionSurvivesRestart(t *testing.T) {
	for _, where := range []string{"fresh", "confirmation", "activity"} {
		t.Run(where, func(t *testing.T) {
			f := setup(t)
			pin := f.arm()
			f.perform("--submit-once", pin)
			f.status = "canceled"
			switch where {
			case "fresh":
				f.open = `[{"id":"` + accountID + `","client_order_id":"unrelated"}]`
				if !f.perform("--inspect", pin).Hold {
					t.Fatal("premature release")
				}
				f.open = "[]"
				f.filled = "0.40"
				f.deny("--inspect", pin)
			case "confirmation":
				f.higherAt = 2
				if !f.perform("--inspect", pin).Hold {
					t.Fatal("conflicting confirmation")
				}
			case "activity":
				f.activities = `[{"id":"one","activity_type":"FILL","symbol":"BTCUSD","order_id":"` + orderID + `","side":"buy","qty":"0.40","price":"100"}]`
				if !f.perform("--inspect", pin).Hold {
					t.Fatal("conflicting execution")
				}
			}
			f.activities = "[]"
			f.filled = "0"
			if got := f.perform("--inspect", pin); !got.Hold || got.Status != "reconciliation_pending" {
				t.Fatal("lost higher fill", got)
			}
		})
	}
}

func TestPriorActivitiesRequired(t *testing.T) {
	for _, change := range []string{"same", "replacement", "repriced", "different-fee", "reassigned", "regressed"} {
		t.Run(change, func(t *testing.T) {
			f := setup(t)
			pin := f.arm()
			f.perform("--submit-once", pin)
			if change == "regressed" {
				f.status, f.filled = "partially_filled", "0.4"
				f.perform("--inspect", pin)
			}
			f.status, f.filled = "canceled", "0.4"
			fill := `{"id":"a","activity_type":"FILL","symbol":"BTCUSD","order_id":"` + orderID + `","side":"buy","qty":"0.40","price":"100"}`
			fee := `{"id":"fee","activity_type":"CFEE","symbol":"BTCUSD","net_amount":"0","qty":"-0.001"}`
			f.activities = "[" + fill + "]"
			if change == "different-fee" {
				f.activities = "[" + fill + "," + fee + "]"
			}
			if !f.perform("--inspect", pin).Hold {
				t.Fatal("premature release")
			}
			f.cash = "160"
			f.positions = `[{"symbol":"BTCUSD","asset_class":"crypto","side":"long","qty":"0.399"}]`
			switch change {
			case "same":
				fill = strings.Replace(fill, "0.40", "0.4", 1)
			case "replacement":
				fill = strings.Replace(fill, `"a"`, `"b"`, 1)
			case "regressed":
				f.status, f.filled = "rejected", "0"
				f.deny("--inspect", pin)
				f.status, f.filled = "canceled", "0.4"
			case "reassigned":
				f.activities = "[" + strings.Replace(fill, orderID, accountID, 1) + "]"
				if !f.perform("--inspect", pin).Hold {
					t.Fatal("reassigned fill")
				}
			case "repriced":
				fill = strings.Replace(fill, `"100"`, `"90"`, 1)
				f.cash = "164"
			case "different-fee":
				fee = strings.Replace(fee, `"fee"`, `"other"`, 1)
			}
			f.activities = "[" + fill + "," + fee + "]"
			if got := f.perform("--inspect", pin); got.Hold != (change != "same") {
				t.Fatal(got)
			}
		})
	}
}

func TestConflictBeforeEconomics(t *testing.T) {
	f := setup(t)
	pin := f.arm()
	f.perform("--submit-once", pin)
	f.wrongID, f.wrongQty = true, true
	f.filled = "0.40"
	f.deny("--inspect", pin)
	f.wrongID, f.wrongQty = false, false
	f.filled = "0"
	f.status = "rejected"
	if !f.perform("--inspect", pin).Hold {
		t.Fatal("lost UUID conflict on invalid quantity")
	}
}

func TestSameIdentityContradictoryFill(t *testing.T) {
	f := setup(t)
	pin := f.arm()
	f.perform("--submit-once", pin)
	f.wrongQty, f.filled = true, "0.40"
	f.deny("--inspect", pin)
	f.wrongQty, f.filled, f.status = false, "0", "rejected"
	if !f.perform("--inspect", pin).Hold {
		t.Fatal("forgot changed quantity and fill on original UUID")
	}
}

func TestOtherOrderEvidence(t *testing.T) {
	for _, where := range []string{"duplicate-status", "open-second-id", "open-same-id", "invalid-fill", "other-client", "ambiguous-id", "reverse-open", "later-fill", "duplicate-execution-id", "duplicate-open-id", "null-open-id", "zero-partial"} {
		t.Run(where, func(t *testing.T) {
			f := setup(t)
			pin := f.arm()
			f.perform("--submit-once", pin)
			f.filled = "0.40"
			switch where {
			case "zero-partial":
				f.status, f.filled = "partially_filled", "0"
				f.deny("--inspect", pin)
			case "other-client", "ambiguous-id":
				f.otherClient, f.duplicateID = where == "other-client", where == "ambiguous-id"
				f.deny("--inspect", pin)
				f.otherClient, f.duplicateID = false, false
			case "invalid-fill", "later-fill", "duplicate-execution-id":
				f.status, f.filled = "rejected", "0"
				f.activities = `[{"id":"x","activity_type":"FILL","symbol":"BTCUSD","order_id":"` + orderID + `","side":"buy","qty":"0.40","price":"101"}]`
				if where == "duplicate-execution-id" {
					f.activities = strings.Replace(strings.Replace(f.activities, "101", "100", 1), `"order_id":`, `"order_id":"`+orderID+`","order_id":`, 1)
				}
				if where == "later-fill" {
					f.activities = "[{}," + strings.Replace(f.activities[1:], "101", "100", 1)
				}
				if !f.perform("--inspect", pin).Hold {
					t.Fatal("invalid fill")
				}
				f.activities = "[]"
			case "duplicate-status":
				f.duplicateStatus = true
				f.deny("--inspect", pin)
				f.duplicateStatus = false
			default:
				f.wrongID = where == "open-second-id"
				f.open = "[" + f.order() + "]"
				if where == "null-open-id" {
					f.open = `[{"id":null,"client_order_id":null,"symbol":"BTCUSD","filled_qty":"0.40","status":"partially_filled"}]`
				}
				if where == "duplicate-open-id" {
					f.open = `[{"id":"` + orderID + `","id":"` + orderID + `"}]`
				}
				if where == "reverse-open" {
					f.open = strings.Replace(f.open, f.client, "other", 1)
				}
				f.wrongID = false
				f.status, f.filled = "rejected", "0"
				if !f.perform("--inspect", pin).Hold {
					t.Fatal("open order")
				}
				f.open = "[]"
			}
			f.status, f.filled = "rejected", "0"
			if !f.perform("--inspect", pin).Hold {
				t.Fatal("forgot contradictory order")
			}
		})
	}
}
