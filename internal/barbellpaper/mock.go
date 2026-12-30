package barbellpaper

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

var errHold = errors.New("mock Paper order unresolved")

type reply struct {
	URL        string          `json:"url"`
	Code       int             `json:"status"`
	RetryAfter string          `json:"retry_after,omitempty"`
	Body       json.RawMessage `json:"body"`
}

type script []reply

func (s *script) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer func() { _ = req.Body.Close() }()
	}
	if len(*s) == 0 {
		return nil, errHold
	}
	r := (*s)[0]
	*s = (*s)[1:]
	header := http.Header{}
	header.Set("Retry-After", r.RetryAfter)
	return &http.Response{Request: req, StatusCode: r.Code, Header: header, Body: io.NopCloser(bytes.NewReader(r.Body))}, nil
}

func request(ctx context.Context, rt http.RoundTripper, method, target string, body []byte) (reply, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body)) // #nosec G704 -- pinned Paper origin and in-process fixtures only.
	if err != nil || ctx.Err() != nil || req.URL.Scheme != "https" || req.URL.Host != "paper-api.alpaca.markets" ||
		req.URL.User != nil || req.URL.Fragment != "" || !strings.HasPrefix(target, origin+"/v2/") {
		return reply{}, errHold
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := rt.RoundTrip(req)
	if err != nil || res == nil || res.Body == nil {
		return reply{}, errHold
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(raw) > 65536 || ctx.Err() != nil || res.Request != req || req.URL.String() != target ||
		req.Host != "paper-api.alpaca.markets" || res.StatusCode >= 300 && res.StatusCode < 400 {
		return reply{}, errHold
	}
	return reply{Code: res.StatusCode, RetryAfter: res.Header.Get("Retry-After"), Body: raw}, nil
}

type exchange func(ctx context.Context, method, id string, body []byte) (reply, error)

// Replay only an explicitly recorded request URL. Bind each recorded reply
// to this exact operation and order before advancing the local transcript.
func (s *script) next(ctx context.Context, method, id string, body []byte) (reply, error) {
	if len(*s) == 0 {
		return reply{}, errHold
	}
	target := (*s)[0].URL
	resource, ok := strings.CutPrefix(target, origin+"/v2/")
	isLookup := method == http.MethodGet && resource == "orders:by_client_order_id?client_order_id="+id
	isSubmission := method == http.MethodPost && resource == "orders"
	isCancel := method == http.MethodDelete && brokerID.MatchString(id) && resource == "orders/"+id
	if isSubmission {
		var order Order
		if !canonical(body, &order) || order.ID != id || !order.validShape() {
			return reply{}, errHold
		}
	}
	if !ok || !isLookup && !isSubmission && !isCancel {
		return reply{}, errHold
	}
	return request(ctx, s, method, target, body)
}

// Only retry transient lookup responses. The fixed request deadline covers
// every attempt. Use stable per-ID jitter so fixture replays are repeatable.
func lookup(ctx context.Context, send exchange, id string) (reply, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for attempt := 0; attempt < 3; attempt++ {
		res, err := send(ctx, http.MethodGet, id, nil)
		if err != nil || attempt == 2 ||
			(res.Code != 429 && res.Code != 502 && res.Code != 503 && res.Code != 504) {
			return res, err
		}
		jitter := sha256.Sum256([]byte(id))
		delay := time.Duration(50<<attempt)*time.Millisecond + time.Duration(jitter[attempt]%30)*time.Millisecond
		if value := res.RetryAfter; value != "" {
			seconds, parseErr := strconv.ParseUint(value, 10, 32)
			if parseErr != nil {
				return reply{}, errHold
			}
			delay = max(delay, time.Duration(seconds)*time.Second)
		}
		if end, ok := ctx.Deadline(); !ok || time.Until(end) <= delay {
			return reply{}, errHold
		}
		select {
		case <-ctx.Done():
			return reply{}, errHold
		case <-time.After(delay):
		}
	}
	return reply{}, errHold
}

type acknowledgement struct {
	ID     string `json:"client_order_id"`
	Symbol string `json:"symbol"`
	Side   string `json:"side"`
	Status string `json:"status"`
}

func shortStatus(raw []byte, o Order) string {
	var a acknowledgement
	if !canonical(raw, &a) || a.ID != o.ID || a.Symbol != o.Symbol || a.Side != o.Side {
		return ""
	}
	switch a.Status {
	case "accepted", "new", "pending_new", "pending_cancel", "pending_replace", "partially_filled", "filled", "accepted_for_bidding":
		return a.Status
	}
	return ""
}

// Preserve a detailed acknowledgement as a lower bound on later lookups.
// Even a reported fill still needs a fresh GET and account reconciliation.
func (c *cycle) acknowledge(root *os.Root, o Order, raw []byte) bool {
	if status := shortStatus(raw, o); status != "" {
		if status == "filled" || status == "partially_filled" {
			c.Orders[len(c.Orders)-1].AckFill = status
			return c.save(root) == nil
		}
		return true
	}
	var a observation
	if !canonical(raw, &a) || !a.valid(o) {
		return false
	}
	c.Orders[len(c.Orders)-1].Last = &a
	return c.save(root) == nil
}

func sleeveClaim(o Order) string {
	if isCrypto(o.Symbol) {
		return "crypto-buy"
	}
	return "etf-buy"
}

func reserve(root *os.Root, o Order, raw []byte) error {
	// A new bar changes the order ID even while a GTC buy is outstanding.
	// Claim the sleeve first, across all symbols and bars in this journal.
	if o.Side == "buy" {
		if err := claim(root, sleeveClaim(o), raw); err != nil {
			return err
		}
	}
	return claim(root, o.ID, raw)
}

func claim(root *os.Root, id string, raw []byte) error {
	file, err := root.OpenFile(id+".json", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if _, err := file.Write(raw); err != nil || file.Sync() != nil {
		return errHold
	}
	return syncDir(root)
}

func (c *cycle) submit(ctx context.Context, send exchange, root *os.Root, o Order) string {
	res, err := lookup(ctx, send, o.ID)
	if err != nil {
		return "hold"
	}
	raw, err := json.Marshal(o)
	if err != nil {
		return "hold"
	}
	if res.Code == http.StatusOK {
		var a observation
		if shortStatus(res.Body, o) == "" && (!canonical(res.Body, &a) || !a.valid(o)) {
			return "hold"
		}
		err = reserve(root, o, raw)
		if errors.Is(err, os.ErrExist) || err == nil && c.record(root, o) == nil && c.acknowledge(root, o, res.Body) {
			return "existing"
		}
		return "hold"
	}
	var missing struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if res.Code != http.StatusNotFound || !canonical(res.Body, &missing) || missing.Code != 40410000 || missing.Message != "order not found" {
		return "hold"
	}
	if reserve(root, o, raw) != nil || c.record(root, o) != nil {
		return "hold"
	}
	res, err = send(ctx, http.MethodPost, o.ID, raw)
	if err != nil || res.Code != http.StatusOK || !c.acknowledge(root, o, res.Body) {
		return "hold"
	}
	return "submitted"
}

// A repeat of the original sell snapshot can identify an accepted order,
// never settle it. Legacy sell markers (even torn ones) only veto POST.
// Active cycles have already passed loadCycle's full marker validation.
func (c cycle) repeatSells(root *os.Root, f forward, s snapshot, p Plan) bool {
	if len(s.PendingBuys) != 0 || s.PendingSource != nil || !c.Confirmed.IsZero() {
		return false
	}
	if len(c.Orders) != 0 && (!reflect.DeepEqual(c.Before, s) || !reflect.DeepEqual(c.Receipt, f)) {
		return false
	}
	n := 0
	for _, i := range p.Intents {
		o := i.Order
		if o == nil {
			continue
		}
		if o.Side != "sell" {
			return false
		}
		if len(c.Orders) == 0 {
			if o.LimitPrice != nil {
				raw, err := readLocal(root, o.ID+".json")
				var marker Order
				if err != nil || !canonical(raw, &marker) || !reflect.DeepEqual(marker, *o) {
					return false
				}
			}
			info, err := root.Lstat(o.ID + ".json")
			if err != nil || !info.Mode().IsRegular() {
				return false
			}
		} else if n >= len(c.Orders) || !reflect.DeepEqual(c.Orders[n].Order, *o) || c.Orders[n].Last != nil || c.Orders[n].AckFill != "" {
			return false
		}
		n++
	}
	return n > 0 && (len(c.Orders) == 0 || n == len(c.Orders))
}

func lookupSell(ctx context.Context, send exchange, o Order) string {
	res, err := lookup(ctx, send, o.ID)
	if err == nil && res.Code == http.StatusOK {
		// Legacy acknowledgements prove identity only. A detailed terminal
		// observation needs a later snapshot and the full settlement path.
		var a observation
		if shortStatus(res.Body, o) != "" || canonical(res.Body, &a) && a.valid(o) && !a.terminal() {
			return "existing"
		}
	}
	return "hold"
}

// Simulate takes the same immutable inputs as Reconcile. Callers cannot
// inject an edited order or a network transport.
func Simulate(ctx context.Context, receipt, account, replies []byte, journal string, out io.Writer) error {
	return SimulateWithPost(ctx, receipt, account, nil, replies, journal, out)
}

// SimulateWithPost accepts a later account fixture when the triggering
// snapshot still shows commitments awaiting cancellation.
func SimulateWithPost(ctx context.Context, receipt, account, post, replies []byte, journal string, out io.Writer) error {
	return Pricing{}.SimulateWithPost(ctx, receipt, account, post, replies, journal, out)
}

// SimulateWithPost uses new quotes only for new plans. Prior claims always
// settle against their opening order terms.
func (pricing Pricing) SimulateWithPost(ctx context.Context, receipt, account, post, replies []byte, journal string, out io.Writer) error {
	c, err := pricing.parse()
	if err != nil {
		return err
	}
	var f forward
	var initial accountFixture
	if !canonical(receipt, &f) || !canonical(account, &initial) {
		return errInput
	}
	root, err := os.OpenRoot(journal)
	if err != nil {
		return errHold
	}
	defer func() { _ = root.Close() }()
	dir, err := lockDirectory(root)
	if err != nil {
		return errHold
	}
	defer func() { _ = dir.Close() }()
	latch, err := loadLatch(root)
	if err != nil {
		return errHold
	}
	before := initial.snapshot
	f.Episodes = nil
	p, err := initial.plan(root, &latch, f, c)
	if err != nil {
		return err
	}
	openingPlan := p
	emptyTarget := func(i Intent) bool {
		return i.Priority && (i.Sleeve == "crypto" && f.CryptoHeld == "" || i.Sleeve == "etf" && f.ETFHeld == "")
	}
	emptyExit := slices.ContainsFunc(p.Intents, emptyTarget)
	last := initial
	if post != nil {
		var later accountFixture
		if !canonical(post, &later) || !later.At.After(before.At) || (initial.Budget == nil) != (later.Budget == nil) {
			return errInput
		}
		last = later
		p, err = later.plan(root, &latch, f, c)
		if err != nil {
			return err
		}
		emptyExit = emptyExit || slices.ContainsFunc(p.Intents, emptyTarget)
	}
	after := last.snapshot
	var rt script
	if !canonical(replies, &rt) || rt == nil {
		return errInput
	}
	prior, err := loadCycle(root)
	if err != nil || after.At.Before(latch.At) {
		return errHold
	}
	// An explicitly empty book can settle existing claims only when
	// every new intent is deferred. No quote can authorize a new order.
	settlementOnly := c != nil && len(c.Quotes) == 0 && len(prior.Orders) > 0 && prior.Confirmed.IsZero() &&
		!slices.ContainsFunc(p.Intents, func(i Intent) bool { return i.Order != nil })
	if !p.Breaker && !settlementOnly && (pricing.checkBook(c, openingPlan) != nil ||
		post != nil && len(p.Intents) != 0 && pricing.checkBook(c, p) != nil) {
		return errInput
	}
	if initial.Budget != nil && before.PendingSource != nil || !last.matchesOpening(prior, p.Sleeve) {
		return errHold
	}
	opening, err := last.journalReceipt(f)
	if err != nil {
		return err
	}
	breaker := p.Breaker
	readOnly := post == nil && prior.repeatSells(root, opening, before, p)
	var failure error
	if !readOnly && prior.settle(ctx, root, rt.next, before, after, &breaker, post != nil, emptyExit, f) != nil {
		failure = errHold
	}
	if breaker && !p.Breaker {
		p, err = planAccount(f, after, true, c, last.Budget)
		if err != nil {
			return err
		}
	}
	current := cycle{Receipt: opening, Before: after, Breaker: p.Breaker, Flatten: p.Breaker, Pricing: c}
	result := struct {
		Plan Plan              `json:"plan"`
		Mock map[string]string `json:"mock_results"`
	}{p, map[string]string{}}
	blocked := failure != nil
	for _, i := range p.Intents {
		if i.Order == nil {
			continue
		}
		if blocked {
			// Preserve the mock report and reject unused replies without ever
			// attempting a new order against an unresolved prior cycle.
			result.Mock[i.Order.ID] = "hold"
			continue
		}
		if readOnly {
			status := lookupSell(ctx, rt.next, *i.Order)
			result.Mock[i.Order.ID] = status
			if status == "hold" {
				failure = errHold
			}
			continue
		}
		if raw, err := readLocal(root, i.Order.ID+".json"); err == nil {
			var marker Order
			if !canonical(raw, &marker) || marker.ID != i.Order.ID || marker.Symbol != i.Order.Symbol ||
				marker.Side != i.Order.Side || i.Order.LimitPrice != nil && !reflect.DeepEqual(marker, *i.Order) {
				return errHold
			}
			result.Mock[i.Order.ID] = "existing"
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return errHold
		}
		status := current.submit(ctx, rt.next, root, *i.Order)
		if status == "hold" {
			failure = errHold
		}
		result.Mock[i.Order.ID] = status
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return err
	}
	if len(rt) != 0 {
		return errInput
	}
	if failure == nil && !readOnly && !latch.At.IsZero() && len(p.Intents) == 0 {
		return latch.clearIfReconciled(root, after)
	}
	return failure
}
