package broker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gelt/internal/money"
)

const paperTestID = "11111111-2222-4333-8444-555555555555"
const paperTestSymbol = "DEMO270115C00100000"
const paperTestOtherSymbol = "DEMO270115C00110000"
const paperOrderExample = `{"id":"` + paperTestID + `","client_order_id":"test-one","status":"new","qty":"2","filled_qty":"0","limit_price":"1.25","filled_avg_price":null,"type":"limit","time_in_force":"day","order_class":"simple","asset_class":"us_option","symbol":"` + paperTestSymbol + `","side":"buy","position_intent":"buy_to_open","legs":null}`

func paperTestRequest() PaperOrderRequest {
	return PaperOrderRequest{ClientOrderID: "test-one", Quantity: 2, LimitPrice: money.MustParse("1.25"), Legs: []PaperOrderLeg{{paperTestSymbol, "buy", 1, "buy_to_open"}}}
}

func paperOrderFixture(t *testing.T, handler http.Handler) (*PaperOrderAdapter, *atomic.Int32) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewPaperOrderAdapter(examplePaperOrigin+"/v2/", syntheticPaperKey, syntheticPaperSecret)
	if err != nil {
		t.Fatal(err)
	}
	transport := server.Client().Transport.(*http.Transport)
	transport.DisableCompression = true
	transport.DisableKeepAlives = true
	calls := &atomic.Int32{}
	a.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		if req.URL.Scheme != "https" || req.URL.Host != "paper-api.alpaca.markets" ||
			req.Header.Get("APCA-API-KEY-ID") != syntheticPaperKey || req.Header.Get("APCA-API-SECRET-KEY") != syntheticPaperSecret {
			return nil, errors.New("unexpected outbound destination")
		}
		local := req.Clone(req.Context())
		local.URL.Scheme, local.URL.Host = target.Scheme, target.Host
		local.Host = req.URL.Host
		return transport.RoundTrip(local)
	})
	return a, calls
}

func paperExampleStatus(status, qty, average string) string {
	s := strings.Replace(paperOrderExample, `"status":"new"`, `"status":"`+status+`"`, 1)
	s = strings.Replace(s, `"filled_qty":"0"`, `"filled_qty":"`+qty+`"`, 1)
	return strings.Replace(s, `"filled_avg_price":null`, `"filled_avg_price":`+average, 1)
}

func TestPaperOrderLifecycle(t *testing.T) {
	var polls atomic.Int32
	a, calls := paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v2/orders":
			var got paperWireRequest
			err := json.NewDecoder(r.Body).Decode(&got)
			want := paperWireRequest{ClientOrderID: "test-one", Quantity: "2", LimitPrice: "1.25", Type: "limit", TimeInForce: "day", OrderClass: "simple", Symbol: paperTestSymbol, Side: "buy", Intent: "buy_to_open"}
			if err != nil || !reflect.DeepEqual(got, want) || r.Header.Get("Content-Type") != "application/json" {
				t.Error("bad submit payload")
			}
			paperAccountJSON(w, paperOrderExample)
		case r.Method == "GET" && r.URL.Path == "/v2/orders/"+paperTestID:
			if r.URL.Query().Get("nested") != "true" {
				t.Error("nested status query missing")
			}
			switch polls.Add(1) {
			case 1:
				paperAccountJSON(w, paperExampleStatus("partially_filled", "1", `"1.20"`))
			case 2:
				paperAccountJSON(w, paperExampleStatus("filled", "2", `"1.20"`))
			case 3:
				paperAccountJSON(w, paperExampleStatus("partially_filled", "1", `"1.20"`))
			default:
				paperAccountJSON(w, paperExampleStatus("canceled", "1", `"1.20"`))
			}
		case r.Method == "GET" && r.URL.Path == "/v2/orders:by_client_order_id":
			if r.URL.Query().Get("client_order_id") != "test-one" {
				t.Error("identity missing")
			}
			paperAccountJSON(w, paperOrderExample)
		case r.Method == "GET" && r.URL.Path == "/v2/orders":
			if r.URL.Query().Get("status") != "open" || r.URL.Query().Get("limit") != "50" || r.URL.Query().Get("asset_class") != "us_option" || r.URL.Query().Get("nested") != "true" {
				t.Error("bad list query")
			}
			paperAccountJSON(w, "["+paperOrderExample+"]")
		case r.Method == "DELETE" && r.URL.Path == "/v2/orders/"+paperTestID:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected route: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	ctx := context.Background()
	journal := filepath.Join(t.TempDir(), "order.json")
	submitted, err := a.SubmitJournaled(ctx, journal, paperTestRequest())
	if err != nil || submitted.State != "ACKNOWLEDGMENT_RECORDED" || submitted.Request == nil {
		t.Fatalf("submit: %+v %v", submitted, err)
	}
	data, err := os.ReadFile(journal) // #nosec G304 -- test-owned temporary path.
	if err != nil {
		t.Fatal(err)
	}
	canonical, got, err := RoundTripPaperOrderJournal(data)
	if err != nil || string(canonical) != string(data) || !reflect.DeepEqual(got, submitted) {
		t.Fatal("journal roundtrip mismatch", err)
	}
	st, err := os.Stat(journal)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("journal not private")
	}
	if _, err := a.SubmitJournaled(ctx, journal, paperTestRequest()); !errors.Is(err, ErrPaperOrderJournal) || calls.Load() != 1 {
		t.Fatal("existing journal must prevent another submit")
	}
	for _, state := range []string{"PARTIAL_FILL_RECORDED", "FULL_FILL_RECORDED"} {
		got, err := a.GetStatus(ctx, paperTestID)
		if err != nil || got.State != state {
			t.Fatalf("status: %+v %v", got, err)
		}
	}
	if p, err := a.GetByClientOrderID(ctx, "test-one"); err != nil || p.Observation.OrderID != paperTestID {
		t.Fatal("lookup", err)
	}
	if list, err := a.ListOpen(ctx); err != nil || len(list) != 1 {
		t.Fatal("list", err)
	}
	if ack, err := a.Cancel(ctx, paperTestID); err != nil || !ack.CancelRequestAcknowledged {
		t.Fatal("cancel", err)
	}
	if got, err := a.GetStatus(ctx, paperTestID); err != nil || got.Observation.Status != "canceled" || got.RecordedFillQuantity != 1 {
		t.Fatal("cancel status", err)
	}
	if calls.Load() != 8 {
		t.Fatal("request count", calls.Load())
	}
}

func TestPaperOrderJournalReconcileObserveAndCancel(t *testing.T) {
	var statusCalls atomic.Int32
	a, calls := paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/orders:by_client_order_id":
			if r.URL.Query().Get("client_order_id") != "test-one" {
				t.Error("reconcile used wrong client order ID")
			}
			paperAccountJSON(w, paperOrderExample)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/orders/"+paperTestID:
			switch statusCalls.Add(1) {
			case 1, 2:
				paperAccountJSON(w, paperOrderExample)
			default:
				paperAccountJSON(w, paperExampleStatus("canceled", "0", "null"))
			}
		case r.Method == http.MethodDelete && r.URL.Path == "/v2/orders/"+paperTestID:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected journal lifecycle route: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	path := filepath.Join(t.TempDir(), "order.json")
	request := paperTestRequest()
	if err := SavePaperOrderReceipt(path, newPaperReceipt(&request, nil)); err != nil {
		t.Fatal(err)
	}
	reconciled, err := a.ReconcileJournaled(context.Background(), path, request.ClientOrderID)
	if err != nil || reconciled.Request == nil || reconciled.Observation == nil || reconciled.Observation.OrderID != paperTestID {
		t.Fatalf("reconcile: receipt=%+v err=%v", reconciled, err)
	}
	canceled, err := a.CancelJournaled(context.Background(), path)
	if err != nil || !canceled.CancelRequestAcknowledged || canceled.Observation.Status != "new" {
		t.Fatalf("cancel acknowledgment: receipt=%+v err=%v", canceled, err)
	}
	observed, err := a.ObserveJournaled(context.Background(), path)
	if err != nil || !observed.CancelRequestAcknowledged || observed.Observation.Status != "canceled" {
		t.Fatalf("canceled status: receipt=%+v err=%v", observed, err)
	}
	persisted, err := LoadPaperOrderReceipt(path)
	if err != nil || persisted.Observation.Status != "canceled" || !persisted.CancelRequestAcknowledged {
		t.Fatalf("journal did not retain cancel lifecycle: receipt=%+v err=%v", persisted, err)
	}
	if calls.Load() != 5 {
		t.Fatalf("unexpected journal lifecycle transport count: %d", calls.Load())
	}
}

func TestPaperOrderNetworkTimeoutReconcilesByClientIDWithoutResubmit(t *testing.T) {
	var serverAccepted atomic.Bool
	var postCalls, lookupCalls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v2/orders:by_client_order_id" {
			lookupCalls.Add(1)
			if !serverAccepted.Load() || r.URL.Query().Get("client_order_id") != "test-one" {
				t.Error("ambiguous order was not reconciled by its original client ID")
			}
			paperAccountJSON(w, paperOrderExample)
			return
		}
		t.Errorf("unexpected server request: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewPaperOrderAdapter(examplePaperOrigin, syntheticPaperKey, syntheticPaperSecret)
	if err != nil {
		t.Fatal(err)
	}
	transport := server.Client().Transport.(*http.Transport)
	a.client.Transport = paperFixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPost && req.URL.Path == "/v2/orders" {
			postCalls.Add(1)
			serverAccepted.Store(true)
			return nil, errors.New("simulated response timeout after provider acceptance")
		}
		local := req.Clone(req.Context())
		local.URL.Scheme, local.URL.Host = target.Scheme, target.Host
		local.Host = req.URL.Host
		return transport.RoundTrip(local)
	})
	path := filepath.Join(t.TempDir(), "timed-out-order.json")
	if _, err := a.SubmitJournaled(context.Background(), path, paperTestRequest()); !errors.Is(err, ErrPaperOrderUnavailable) {
		t.Fatalf("ambiguous submission error=%v", err)
	}
	reconciled, err := a.ReconcileJournaled(context.Background(), path, "test-one")
	if err != nil || reconciled.Observation == nil || reconciled.Observation.OrderID != paperTestID {
		t.Fatalf("client ID reconciliation: receipt=%+v err=%v", reconciled, err)
	}
	if postCalls.Load() != 1 || lookupCalls.Load() != 1 {
		t.Fatalf("ambiguous submit was retried or not reconciled: posts=%d lookups=%d", postCalls.Load(), lookupCalls.Load())
	}
}

func TestPaperOrderListOnlyReceiptCanBeJournaledCancelledAndReconciled(t *testing.T) {
	var statusCalls atomic.Int32
	a, _ := paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/orders":
			paperAccountJSON(w, "["+paperOrderExample+"]")
		case r.Method == http.MethodGet && r.URL.Path == "/v2/orders/"+paperTestID:
			if statusCalls.Add(1) < 3 {
				paperAccountJSON(w, paperOrderExample)
			} else {
				paperAccountJSON(w, paperExampleStatus("canceled", "0", "null"))
			}
		case r.Method == http.MethodDelete && r.URL.Path == "/v2/orders/"+paperTestID:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected list-only lifecycle route: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	open, err := a.ListOpen(context.Background())
	if err != nil || len(open) != 1 || open[0].Request != nil {
		t.Fatalf("open orders: %+v err=%v", open, err)
	}
	path := filepath.Join(t.TempDir(), "order.json")
	if err := SavePaperOrderReceipt(path, open[0]); err != nil {
		t.Fatal(err)
	}
	canceled, err := a.CancelJournaled(context.Background(), path)
	if err != nil || !canceled.CancelRequestAcknowledged || canceled.Observation.Status != "new" {
		t.Fatalf("cancel request was not journaled: %+v err=%v", canceled, err)
	}
	observed, err := a.ObserveJournaled(context.Background(), path)
	if err != nil || !observed.CancelRequestAcknowledged || observed.Observation.Status != "canceled" {
		t.Fatalf("terminal cancellation was not journaled: %+v err=%v", observed, err)
	}
	persisted, err := LoadPaperOrderReceipt(path)
	if err != nil || persisted.Observation.Status != "canceled" || !persisted.CancelRequestAcknowledged || persisted.Request != nil {
		t.Fatalf("persisted list-only lifecycle changed identity: %+v err=%v", persisted, err)
	}
}

func TestPaperOrderJournalUpdateIsCompareAndReplace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "order.json")
	request := paperTestRequest()
	intent := newPaperReceipt(&request, nil)
	if err := SavePaperOrderReceipt(path, intent); err != nil {
		t.Fatal(err)
	}
	observed := newPaperReceipt(&request, &PaperOrderObservation{
		OrderID: paperTestID, ClientOrderID: request.ClientOrderID, Status: "new",
		Quantity: request.Quantity, LimitPrice: request.LimitPrice, Legs: request.Legs,
	})
	if err := UpdatePaperOrderReceipt(path, intent, observed); err != nil {
		t.Fatal(err)
	}
	average := money.MustParse("1.2")
	changed := newPaperReceipt(&request, &PaperOrderObservation{
		OrderID: paperTestID, ClientOrderID: request.ClientOrderID, Status: "partially_filled",
		Quantity: request.Quantity, FilledQuantity: 1, LimitPrice: request.LimitPrice,
		FilledAveragePrice: &average, Legs: request.Legs,
	})
	if err := UpdatePaperOrderReceipt(path, observed, changed); err != nil {
		t.Fatal(err)
	}
	if err := UpdatePaperOrderReceipt(path, observed, changed); !errors.Is(err, ErrPaperOrderJournal) {
		t.Fatalf("stale receipt overwrote newer state: %v", err)
	}
	decreased := newPaperReceipt(&request, &PaperOrderObservation{
		OrderID: paperTestID, ClientOrderID: request.ClientOrderID, Status: "new",
		Quantity: request.Quantity, LimitPrice: request.LimitPrice, Legs: request.Legs,
	})
	if err := UpdatePaperOrderReceipt(path, changed, decreased); !errors.Is(err, ErrPaperOrderJournal) {
		t.Fatalf("decreasing fill was accepted: %v", err)
	}
}

func TestPaperOrderJournalRecoversFromAbandonedUpdateLockFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "order.json")
	request := paperTestRequest()
	intent := newPaperReceipt(&request, nil)
	if err := SavePaperOrderReceipt(path, intent); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".update-lock", nil, 0600); err != nil {
		t.Fatal(err)
	}
	observation, err := decodePaperOrder([]byte(paperOrderExample))
	if err != nil {
		t.Fatal(err)
	}
	next := newPaperReceipt(&request, &observation)
	if err := UpdatePaperOrderReceipt(path, intent, next); err != nil {
		t.Fatalf("stale lock marker stranded the journal: %v", err)
	}
	got, err := LoadPaperOrderReceipt(path)
	if err != nil || got.Observation == nil || got.Observation.OrderID != paperTestID {
		t.Fatalf("receipt did not recover: got=%+v err=%v", got, err)
	}
}

func TestPaperOrderMultilegAndReject(t *testing.T) {
	r := paperTestRequest()
	r.LimitPrice = money.MustParse("-1.25")
	r.Legs = append(r.Legs, PaperOrderLeg{paperTestOtherSymbol, "sell", 1, "sell_to_open"})
	leg := func(symbol, side, intent string) string {
		return fmt.Sprintf(`{"symbol":%q,"side":%q,"position_intent":%q,"asset_class":"us_option","ratio_qty":"1"}`, symbol, side, intent)
	}
	response := strings.Replace(paperExampleStatus("rejected", "0", "null"), `"order_class":"simple"`, `"order_class":"mleg"`, 1)
	response = strings.Replace(response, `"limit_price":"1.25"`, `"limit_price":"-1.25"`, 1)
	response = strings.Replace(response, `"side":"buy"`, `"side":null`, 1)
	response = strings.Replace(response, `"symbol":"`+paperTestSymbol+`"`, `"symbol":null`, 1)
	response = strings.Replace(response, `"legs":null`, `"legs":[`+leg(paperTestOtherSymbol, "sell", "sell_to_open")+","+leg(paperTestSymbol, "buy", "buy_to_open")+"]", 1)
	a, _ := paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var got paperWireRequest
		if err := json.NewDecoder(req.Body).Decode(&got); err != nil || got.OrderClass != "mleg" || got.Symbol != "" || got.Side != "" || got.Intent != "" || got.LimitPrice != "-1.25" || len(got.Legs) != 2 || got.Legs[1].Ratio != "1" {
			t.Error("bad mleg payload")
		}
		paperAccountJSON(w, response)
	}))
	p, err := a.Submit(context.Background(), r)
	if err != nil || p.Observation.Status != "rejected" || p.RecordedFillQuantity != 0 {
		t.Fatal("rejected paper receipt", err)
	}
}

func TestPaperOrderValidationNoNetwork(t *testing.T) {
	for _, base := range []string{"", "https://api.alpaca.markets", "http://paper-api.alpaca.markets", examplePaperOrigin + ":443", examplePaperOrigin + "/v2/orders", examplePaperOrigin + "@other.test"} {
		if a, err := NewPaperOrderAdapter(base, "key", "secret"); a != nil || !errors.Is(err, ErrPaperOrderConfig) {
			t.Fatal("invalid origin accepted")
		}
	}
	for _, pair := range [][2]string{{"", "secret"}, {"key", ""}, {"key", "bad\nvalue"}} {
		if a, err := NewPaperOrderAdapter(examplePaperOrigin, pair[0], pair[1]); a != nil || !errors.Is(err, ErrPaperOrderConfig) {
			t.Fatal("invalid key accepted")
		}
	}
	a, calls := paperOrderFixture(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("invalid input reached fixture") }))
	for _, mutate := range []func(*PaperOrderRequest){
		func(r *PaperOrderRequest) { r.Quantity = 0 }, func(r *PaperOrderRequest) { r.Quantity = -1 }, func(r *PaperOrderRequest) { r.LimitPrice = money.Ratio(math.NaN()) }, func(r *PaperOrderRequest) { r.LimitPrice = money.Ratio(math.Inf(1)) }, func(r *PaperOrderRequest) { r.LimitPrice = money.Int(-1) }, func(r *PaperOrderRequest) { r.LimitPrice = money.MustParse("1.234") }, func(r *PaperOrderRequest) { r.Legs[0].Symbol = "" }, func(r *PaperOrderRequest) { r.Legs[0].Symbol = "AAPL" }, func(r *PaperOrderRequest) { r.Legs[0].Ratio = 0 }, func(r *PaperOrderRequest) { r.ClientOrderID = "../bad" },
	} {
		r := paperTestRequest()
		mutate(&r)
		if _, err := a.Submit(context.Background(), r); !errors.Is(err, ErrPaperOrderConfig) {
			t.Fatal("invalid request accepted")
		}
	}
	if _, err := a.GetStatus(context.Background(), "../orders"); !errors.Is(err, ErrPaperOrderConfig) {
		t.Fatal("bad ID")
	}
	if _, err := a.Cancel(context.Background(), "../orders"); !errors.Is(err, ErrPaperOrderConfig) {
		t.Fatal("bad cancel ID")
	}
	a.baseURL = "https://api.alpaca.markets"
	if _, err := a.Submit(context.Background(), paperTestRequest()); !errors.Is(err, ErrPaperOrderConfig) {
		t.Fatal("request time origin guard")
	}
	if _, err := a.ListOpen(context.Background()); !errors.Is(err, ErrPaperOrderConfig) {
		t.Fatal("request time list guard")
	}
	if calls.Load() != 0 {
		t.Fatal("invalid request made call")
	}
}

func TestPaperOrderMalformedAndAmbiguous(t *testing.T) {
	for _, bad := range []string{
		"null", "[]", paperOrderExample + "{}",
		strings.Replace(paperOrderExample, `"qty":"2"`, `"qty":"2","qty":"2"`, 1),
		strings.Replace(paperOrderExample, `"qty":"2"`, `"qty":null`, 1),
		strings.Replace(paperOrderExample, `"qty":"2"`, `"qty":"-2"`, 1),
		strings.Replace(paperOrderExample, "test-one", "wrong-client", 1),
		strings.Replace(paperOrderExample, "us_option", "us_equity", 1),
		paperExampleStatus("filled", "1", `"1.2"`),
		paperExampleStatus("partially_filled", "1", `"NaN"`),
		strings.Repeat("x", paperOrderBodyLimit+1),
	} {
		a, calls := paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { paperAccountJSON(w, bad) }))
		journal := filepath.Join(t.TempDir(), "intent.json")
		if p, err := a.SubmitJournaled(context.Background(), journal, paperTestRequest()); !errors.Is(err, ErrPaperOrderResponse) || p.Observation != nil || calls.Load() != 1 {
			t.Fatal("malformed response accepted or retried", err)
		}
		data, err := os.ReadFile(journal) // #nosec G304 -- test-owned temporary path.
		if err != nil {
			t.Fatal(err)
		}
		_, p, err := RoundTripPaperOrderJournal(data)
		if err != nil || p.AcknowledgmentRecorded || p.State != "REQUEST_RECORDED" {
			t.Fatal("ambiguous submit fabricated receipt")
		}
	}
	a, calls := paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(422)
		_, _ = io.WriteString(w, syntheticPaperSecret)
	}))
	_, err := a.Submit(context.Background(), paperTestRequest())
	var httpErr *PaperOrderHTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != 422 || strings.Contains(err.Error(), syntheticPaperSecret) || calls.Load() != 1 {
		t.Fatal("structured sanitized error", err)
	}
}

func TestPaperOrderConcurrentJournal(t *testing.T) {
	a, calls := paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { paperAccountJSON(w, paperOrderExample) }))
	path := filepath.Join(t.TempDir(), "order.json")
	var wg sync.WaitGroup
	var succeeded atomic.Int32
	for range 12 {
		wg.Go(func() {
			if _, err := a.SubmitJournaled(context.Background(), path, paperTestRequest()); err == nil {
				succeeded.Add(1)
			} else if !errors.Is(err, ErrPaperOrderJournal) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if succeeded.Load() != 1 || calls.Load() != 1 {
		t.Fatal("duplicate journal was submitted")
	}
	// Concurrent reads do not share mutable state.
	for range 12 {
		wg.Go(func() {
			if _, err := a.GetStatus(context.Background(), paperTestID); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 13 {
		t.Fatal("wrong status count")
	}
}

func TestPaperOrderRedirectAndMismatchedStatus(t *testing.T) {
	a, calls := paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://api.alpaca.markets/v2/orders", http.StatusTemporaryRedirect)
	}))
	_, err := a.Submit(context.Background(), paperTestRequest())
	var httpErr *PaperOrderHTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusTemporaryRedirect || calls.Load() != 1 {
		t.Fatal("redirect followed or not sanitized", err)
	}

	a, calls = paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		paperAccountJSON(w, strings.Replace(paperOrderExample, paperTestID, "22222222-2222-4333-8444-555555555555", 1))
	}))
	if _, err := a.Cancel(context.Background(), paperTestID); !errors.Is(err, ErrPaperOrderResponse) || calls.Load() != 1 {
		t.Fatal("mismatched ID must not cancel", err)
	}
}

func TestPaperOrderJournalRejectsAlteredEvidence(t *testing.T) {
	o, err := decodePaperOrder([]byte(paperOrderExample))
	if err != nil {
		t.Fatal(err)
	}
	p := newPaperReceipt(nil, &o)
	p.CancelRequestAcknowledged = true
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	canonical, replayed, err := RoundTripPaperOrderJournal(raw)
	if err != nil || !reflect.DeepEqual(p, replayed) || len(canonical) == 0 {
		t.Fatal("cancel receipt roundtrip", err)
	}
	for _, bad := range []string{
		strings.Replace(string(raw), `"acknowledgment_recorded":true`, `"acknowledgment_recorded":false`, 1),
		strings.Replace(string(raw), `"filled_quantity":0`, `"filled_quantity":0,"filled_quantity":0`, 1),
		strings.Replace(string(raw), `"source":"ALPACA-PAPER-OBSERVATION"`, `"source":"SYNTHETIC-FIXTURE-ONLY"`, 1),
		strings.Replace(string(raw), `"symbol":`, `"Symbol":`, 1),
		string(raw) + "{}",
	} {
		if _, _, err := RoundTripPaperOrderJournal([]byte(bad)); !errors.Is(err, ErrPaperOrderJournal) {
			t.Fatal("altered record replayed", err)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "observation.json")
	if err := SavePaperOrderReceipt(path, p); err != nil {
		t.Fatal(err)
	}
	if err := SavePaperOrderReceipt(path, p); !errors.Is(err, ErrPaperOrderJournal) {
		t.Fatal("existing receipt overwritten", err)
	}
}

func TestPaperOrderRequestJSONStrict(t *testing.T) {
	valid, err := json.Marshal(paperTestRequest())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodePaperOrderRequest(valid); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(string(valid), `"quantity":2`, `"quantity":2,"quantity":1`, 1),
		strings.Replace(string(valid), `"quantity":2`, `"Quantity":2`, 1),
		strings.Replace(string(valid), `"ratio":1`, `"ratio":null`, 1),
		strings.Replace(string(valid), `"ratio":1`, `"ratio":1,"other":2`, 1),
		string(valid) + "{}",
	} {
		if _, err := DecodePaperOrderRequest([]byte(bad)); !errors.Is(err, ErrPaperOrderConfig) {
			t.Fatal("malformed request accepted", err)
		}
	}
}

func TestPaperOrderListValidation(t *testing.T) {
	for _, bad := range []string{"null", "[" + paperOrderExample + "," + paperOrderExample + "]", "[" + paperExampleStatus("filled", "2", `"1.2"`) + "]"} {
		a, _ := paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { paperAccountJSON(w, bad) }))
		if out, err := a.ListOpen(context.Background()); !errors.Is(err, ErrPaperOrderResponse) || out != nil {
			t.Fatal("invalid list accepted", err)
		}
	}
}

func TestPaperOrderMultilegLifecycle(t *testing.T) {
	r := paperTestRequest()
	r.Legs = append(r.Legs, PaperOrderLeg{paperTestOtherSymbol, "sell", 1, "sell_to_open"})
	// Parent order response omits symbol/side for mleg. The nested legs use
	// Alpaca's ratio_qty string, with exact contract and side/intent.
	mleg := func(status, qty, avg string, nested bool) string {
		s := paperExampleStatus(status, qty, avg)
		s = strings.Replace(s, `"order_class":"simple"`, `"order_class":"mleg"`, 1)
		s = strings.Replace(s, `"symbol":"`+paperTestSymbol+`"`, `"symbol":""`, 1)
		s = strings.Replace(s, `"side":"buy"`, `"side":""`, 1)
		s = strings.Replace(s, `"asset_class":"us_option"`, `"asset_class":""`, 1)
		if nested {
			s = strings.Replace(s, `"legs":null`, `"legs":[{"symbol":"`+paperTestSymbol+`","side":"buy","position_intent":"buy_to_open","asset_class":"us_option","ratio_qty":"1"},{"symbol":"`+paperTestOtherSymbol+`","side":"sell","position_intent":"sell_to_open","asset_class":"us_option","ratio_qty":"1"}]`, 1)
		}
		return s
	}
	var reads atomic.Int32
	a, calls := paperOrderFixture(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodPost && req.URL.Path == "/v2/orders":
			paperAccountJSON(w, mleg("new", "0", "null", true))
		case req.Method == http.MethodGet && req.URL.Path == "/v2/orders:by_client_order_id":
			paperAccountJSON(w, mleg("partially_filled", "1", `"1.2"`, false))
		case req.Method == http.MethodGet && req.URL.Path == "/v2/orders/"+paperTestID:
			if req.URL.Query().Get("nested") != "true" {
				t.Error("missing nested parameter")
			}
			switch reads.Add(1) {
			case 1, 2:
				paperAccountJSON(w, mleg("partially_filled", "1", `"1.2"`, true))
			default:
				paperAccountJSON(w, mleg("canceled", "1", `"1.2"`, true))
			}
		case req.Method == http.MethodGet && req.URL.Path == "/v2/orders":
			paperAccountJSON(w, "["+mleg("partially_filled", "1", `"1.2"`, true)+"]")
		case req.Method == http.MethodDelete && req.URL.Path == "/v2/orders/"+paperTestID:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected mleg route")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	ctx := context.Background()
	p, err := a.Submit(ctx, r)
	if err != nil || len(p.Observation.Legs) != 2 || p.State != "ACKNOWLEDGMENT_RECORDED" {
		t.Fatal("mleg submit", err)
	}
	p, err = a.GetByClientOrderID(ctx, r.ClientOrderID)
	if err != nil || p.State != "PARTIAL_FILL_RECORDED" || len(p.Observation.Legs) != 2 {
		t.Fatal("mleg recovery", err)
	}
	list, err := a.ListOpen(ctx)
	if err != nil || len(list) != 1 || len(list[0].Observation.Legs) != 2 {
		t.Fatal("mleg list", err)
	}
	p, err = a.Cancel(ctx, paperTestID)
	if err != nil || !p.CancelRequestAcknowledged || p.Observation.Status != "partially_filled" {
		t.Fatal("mleg cancel acknowledgment", err)
	}
	p, err = a.GetStatus(ctx, paperTestID)
	if err != nil || p.Observation.Status != "canceled" || p.RecordedFillQuantity != 1 {
		t.Fatal("mleg cancel poll", err)
	}
	if calls.Load() != 7 {
		t.Fatal("unexpected request count", calls.Load())
	}
}

func TestExecutionPriceUsesEveryDigit(t *testing.T) {
	raw, err := json.Marshal(paperTestRequest())
	if err != nil {
		t.Fatal(err)
	}
	for _, price := range []string{"1.25000000000000000001", `"1.24999999999999999999"`} {
		if _, err := DecodePaperOrderRequest([]byte(strings.Replace(string(raw), "1.25", price, 1))); err == nil {
			t.Fatalf("sub-cent limit accepted: %s", price)
		}
	}
	for _, price := range []string{"1.24999999999999999999", `"1.24999999999999999999"`} {
		got, err := decodePaperOrder([]byte(paperExampleStatus("filled", "2", price)))
		if err != nil || got.FilledAveragePrice == nil || got.FilledAveragePrice.String() != "1.24999999999999999999" {
			t.Fatalf("fill %v: %v", got, err)
		}
	}
	if _, err := decodePaperOrder([]byte(paperExampleStatus("filled", "2", `"1.25000000000000000001"`))); err == nil {
		t.Fatal("buy filled above limit")
	}
}
