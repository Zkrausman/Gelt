//go:build legacy_parked

package aistage1

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

var at = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

const sentinel = "test-only-placeholder"
const validBody = `{
  "id":"resp_example","object":"response","status":"completed","error":null,"incomplete_details":null,
  "model":"gpt-6.2-sol","reasoning":{"effort":"low"},"service_tier":"default","store":false,"tools":[],
  "metadata":{"gelt_campaign":"gelt-openai-stage1-v1"},
  "output":[{"type":"reasoning","summary":[]},{"type":"message","role":"assistant","status":"completed",
  "content":[{"type":"output_text","text":"{\"status\":\"ok\"}"}]}],
  "usage":{"input_tokens":500,"input_tokens_details":{"cached_tokens":20},
  "output_tokens":80,"output_tokens_details":{"reasoning_tokens":40},"total_tokens":580}
}`

// Only tests observe a temporary directory to construct a synthetic approval.
func testParent(t *testing.T, dir string) persistentParent {
	t.Helper()
	st, err := privateEntry(dir, true)
	var fs unix.Statfs_t
	if err != nil || unix.Statfs(dir, &fs) != nil {
		t.Fatal("cannot identify disposable parent")
	}
	return persistentParent{path: dir, uid: os.Geteuid(), device: st.Dev, inode: st.Ino, fsType: int64(fs.Type),
		installation: sha256.Sum256([]byte("fixture installation"))}
}

func testApproval(t *testing.T, dir string) approval {
	t.Helper()
	return approval{ownerApproved: true, hardCapVerified: true, project: "proj_fixture", parent: testParent(t, dir),
		inputEvidence: sha256.Sum256([]byte("fixture input")), rateEvidence: sha256.Sum256([]byte("fixture rates")),
		ceilingEvidence: sha256.Sum256([]byte("fixture ceiling")),
		keySHA256:       sha256.Sum256([]byte(sentinel)), requestSHA256: sha256.Sum256(smokeRequest()),
		validFrom: at.Add(-time.Hour), expires: at.Add(time.Hour), hardLimit: totalLimit, verifiedInputBound: maxInputTokens}
}

func fixture(t *testing.T) approval {
	t.Helper()
	dir, err := os.MkdirTemp(t.TempDir(), "ledger-")
	if err != nil {
		t.Fatal(err)
	}
	a := testApproval(t, dir)
	id, err := prepare(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	a.ledgerID = id
	a.reviewedScope = a.scope()
	return a
}

func openTestLedger(t *testing.T, a approval) *ledger {
	t.Helper()
	l, err := openLedger(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.db.Close() })
	return l
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func okResponse(raw string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}
}

func simulate(ctx context.Context, a approval, rt roundTrip) (Result, error) {
	return run(ctx, a, func() time.Time { return at }, func() string { return sentinel }, func() http.RoundTripper { return rt })
}

func checkState(t *testing.T, l *ledger, want string, held, exposure int64, nReceipts, operator, liabilityPause int) {
	t.Helper()
	var state string
	var reserved, settled int64
	var receipts, op, pause int
	err := l.db.QueryRow(`SELECT phase,CASE WHEN settled_exposure IS NULL THEN reserved ELSE 0 END,COALESCE(settled_exposure,0),
      (SELECT COUNT(*) FROM stage1_receipts),operator_paused,liability_paused
      FROM stage1_reservations CROSS JOIN stage1_control WHERE id=?`, campaignID).
		Scan(&state, &reserved, &settled, &receipts, &op, &pause)
	if err != nil || state != want || reserved != held || settled != exposure || receipts != nReceipts || op != operator || pause != liabilityPause {
		t.Fatalf("phase=%s held=%d settled=%d receipts=%d operator=%d liability=%d err=%v", state, reserved, settled, receipts, op, pause, err)
	}
}

func execSQL(t *testing.T, l *ledger, stmt string) {
	t.Helper()
	if _, err := l.db.Exec(stmt); err != nil {
		t.Fatal(err)
	}
}

func TestSingleWireAttemptAndColdReceipt(t *testing.T) {
	a := fixture(t)
	a.priorLocal = 88_000_000
	a.otherGross = 10_000_000
	a.reviewedScope = a.scope()
	l := openTestLedger(t, a)
	calls := 0
	rt := func(req *http.Request) (*http.Response, error) {
		calls++
		checkState(t, l, "consumed", campaignLimit, 0, 0, 0, 0)
		body, err := io.ReadAll(req.Body)
		if err != nil || !bytes.Equal(body, smokeRequest()) || req.URL.String() != endpoint || req.Method != "POST" ||
			req.GetBody != nil || req.Header.Get("Authorization") != "Bearer "+sentinel ||
			req.Header.Get("OpenAI-Project") != a.project || req.Header.Get("Idempotency-Key") != "" ||
			req.Header.Get("Content-Type") != "application/json" || req.Header.Get("Accept") != "application/json" {
			t.Fatal("unexpected request contract")
		}
		if _, ok := req.Context().Deadline(); !ok {
			t.Fatal("unbounded request")
		}
		return okResponse(validBody), nil
	}
	result, err := simulate(t.Context(), a, rt)
	if err != nil || !result.BackstopVerified || result.Attempts != 1 || result.Status != "reconciled" || calls != 1 {
		t.Fatalf("result=%+v calls=%d err=%v", result, calls, err)
	}
	checkState(t, l, "settled", 0, 21780, 1, 0, 0)
	execSQL(t, l, `UPDATE stage1_control SET operator_paused=1`)
	recovered, err := run(t.Context(), a, func() time.Time { return a.expires.Add(24 * time.Hour) }, func() string { t.Fatal("recovery read credentials"); return "" }, nil)
	if err != nil || recovered.BackstopVerified || recovered.Attempts != 0 || recovered.Status != "reconciled" || calls != 1 {
		t.Fatalf("recovered=%+v calls=%d err=%v", recovered, calls, err)
	}
	checkState(t, l, "settled", 0, 21780, 1, 1, 0)
}

func TestGateAndAdmissionDenyBeforeWire(t *testing.T) {
	if result, err := Run(t.Context()); !errors.Is(err, ErrDisabled) || result.Attempts != 0 || result.BackstopVerified {
		t.Fatalf("production gate result=%+v err=%v", result, err)
	}
	for name, mutate := range map[string]func(*approval){
		"missing input proof":       func(a *approval) { a.inputEvidence = [32]byte{} },
		"missing rate proof":        func(a *approval) { a.rateEvidence = [32]byte{} },
		"missing aggregate proof":   func(a *approval) { a.ceilingEvidence = [32]byte{} },
		"missing installation":      func(a *approval) { a.parent.installation = [32]byte{} },
		"missing parent device":     func(a *approval) { a.parent.device = 0 },
		"missing parent inode":      func(a *approval) { a.parent.inode = 0 },
		"missing filesystem":        func(a *approval) { a.parent.fsType = 0 },
		"missing owner":             func(a *approval) { a.ownerApproved = false },
		"missing provider proof":    func(a *approval) { a.hardCapVerified = false },
		"above shared ceiling":      func(a *approval) { a.hardLimit = totalLimit + 1 },
		"negative baseline":         func(a *approval) { a.priorLocal = -1 },
		"negative outside exposure": func(a *approval) { a.otherGross = -1 },
		"unverified token count":    func(a *approval) { a.verifiedInputBound = 0 },
		"above token maximum":       func(a *approval) { a.verifiedInputBound++ },
		"request mismatch":          func(a *approval) { a.requestSHA256[0] ^= 1 },
		"absent key binding":        func(a *approval) { a.keySHA256 = [32]byte{} },
		"missing pin":               func(a *approval) { a.ledgerID = [32]byte{} },
		"missing project":           func(a *approval) { a.project = "" },
		"spans month":               func(a *approval) { a.expires = at.AddDate(0, 1, 0) },
		"untrusted location":        func(a *approval) { a.parent.path = "relative" },
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp(t.TempDir(), "private-")
			if err != nil {
				t.Fatal(err)
			}
			a := testApproval(t, dir)
			a.ledgerID = sha256.Sum256([]byte("fixture"))
			mutate(&a)
			a.reviewedScope = a.scope()
			res, err := run(t.Context(), a, nil, nil, nil)
			if (err != errProof && err != ErrDisabled) || res != (Result{Status: "disabled"}) {
				t.Fatalf("result=%+v err=%v", res, err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatal("denied preflight touched state")
			}
		})
	}
	for name, mutate := range map[string]func(*approval){
		"local one micro over":    func(a *approval) { a.priorLocal = 88_000_001 },
		"combined one micro over": func(a *approval) { a.priorLocal = 88_000_000; a.otherGross = 10_000_001 },
		"lower provider stop":     func(a *approval) { a.hardLimit = campaignLimit; a.otherGross = 1 },
		"wrong key binding":       func(a *approval) { a.keySHA256[0] ^= 1 },
		"expired":                 func(a *approval) { a.expires = at },
		"expires during request":  func(a *approval) { a.expires = at.Add(exchangeTimeout) },
		"not started":             func(a *approval) { a.validFrom = at.Add(1) },
		"operator pause":          func(*approval) {},
		"liability pause":         func(*approval) {},
		"cancelled":               func(*approval) {},
	} {
		t.Run(name, func(t *testing.T) {
			a := fixture(t)
			mutate(&a)
			a.reviewedScope = a.scope()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			l := openTestLedger(t, a)
			switch name {
			case "operator pause":
				execSQL(t, l, "UPDATE stage1_control SET operator_paused=1")
			case "liability pause":
				execSQL(t, l, "UPDATE stage1_control SET liability_paused=1")
			case "cancelled":
				cancel()
			}
			result, err := simulate(ctx, a, func(*http.Request) (*http.Response, error) { t.Fatal("denied path reached wire"); return nil, nil })
			if err == nil || result.BackstopVerified || result.Attempts != 0 {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			var generation, n int
			if err := l.db.QueryRow(`SELECT generation,(SELECT COUNT(*) FROM stage1_reservations) FROM stage1_control`).Scan(&generation, &n); err != nil || n != 0 || generation != 0 {
				t.Fatalf("partial admission generation=%d n=%d err=%v", generation, n, err)
			}
		})
	}
}

func TestWholeRequestAndDirectTransport(t *testing.T) {
	a := fixture(t)
	body := smokeRequest()
	if len(body) != 485 || fmt.Sprintf("%x", sha256.Sum256(body)) != "11a773891d1e117edce0554dbd7242abf3029797256c70fa9b420e710da89fa5" {
		t.Fatal("review the entire request and its exposure before changing the pin")
	}
	if err := a.verify(body); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"", "with space", "x\r\nX-Other: y", "💰"} {
		bad := a
		bad.keySHA256 = sha256.Sum256([]byte(value))
		bad.reviewedScope = bad.scope()
		if _, err := prepareRequest(t.Context(), bad, body, value); err == nil {
			t.Fatal("invalid credential syntax accepted")
		}
	}
	for _, b := range [][]byte{append(bytes.Clone(body), ' '), bytes.Repeat([]byte(" "), maxRequestBytes+1), bytes.Replace(body, []byte("4096"), []byte("4097"), 1)} {
		a.requestSHA256 = sha256.Sum256(b)
		a.reviewedScope = a.scope()
		if a.verify(b) == nil {
			t.Fatal("accepted changed whole request")
		}
	}
	if cost, ok := liability(maxInputTokens, maxOutputTokens); !ok || cost != 1_920_336 || cost > campaignLimit {
		t.Fatalf("bound=%d valid=%t", cost, ok)
	}
	for _, pair := range [][2]int64{{-1, 0}, {0, -1}, {math.MaxInt64, 1}, {1, math.MaxInt64}, {math.MaxInt64 / inputPrice, 1}} {
		if _, ok := liability(pair[0], pair[1]); ok {
			t.Fatalf("accepted invalid counts %v", pair)
		}
	}
	rt := directTransport().(*http.Transport)
	if rt.Proxy != nil || !rt.DisableKeepAlives || !rt.DisableCompression || !rt.Protocols.HTTP1() || rt.Protocols.HTTP2() || rt.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("direct transport can replay or redirect")
	}
}

type closeError struct{ io.Reader }

func (closeError) Close() error { return errors.New("private detail") }

func TestFailedWireDoesNotRetryOrRelease(t *testing.T) {
	for _, scenario := range []string{"301", "302", "303", "307", "308", "429", "500", "502", "503", "504",
		"lost", "cancelled", "close", "wrong media", "oversized", "ambiguous media", "empty encoding", "encoded trailer", "decompressed"} {
		t.Run(scenario, func(t *testing.T) {
			a := fixture(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			rt := func(req *http.Request) (*http.Response, error) {
				calls++
				resp := okResponse(validBody)
				switch scenario {
				case "lost":
					return nil, errors.New("private detail")
				case "cancelled":
					cancel()
					return nil, req.Context().Err()
				case "close":
					resp.Body = closeError{strings.NewReader(validBody)}
				case "wrong media":
					resp.Header.Set("Content-Type", "text/plain")
				case "ambiguous media":
					resp.Header.Add("Content-Type", "text/html")
				case "empty encoding":
					resp.Header.Set("Content-Encoding", "")
				case "encoded trailer":
					resp.Trailer = http.Header{"Content-Encoding": {"gzip"}}
				case "decompressed":
					resp.Uncompressed = true
				case "oversized":
					resp.Body = io.NopCloser(strings.NewReader(validBody + strings.Repeat(" ", maxResponseBytes)))
				default:
					if _, err := fmt.Sscan(scenario, &resp.StatusCode); err != nil {
						t.Fatal(err)
					}
					resp.Header.Set("Location", "https://redirect.invalid")
					resp.Header.Set("Retry-After", "0")
				}
				return resp, nil
			}
			result, err := simulate(ctx, a, rt)
			if err != errPending || result.Attempts != 1 || calls != 1 || result.Status != "pending" {
				t.Fatalf("first=%+v err=%v calls=%d", result, err, calls)
			}
			checkState(t, openTestLedger(t, a), "unknown", campaignLimit, 0, 0, 0, 0)
			second, err := simulate(t.Context(), a, rt)
			if err != errPending || second.Attempts != 0 || calls != 1 {
				t.Fatalf("second=%+v err=%v calls=%d", second, err, calls)
			}
		})
	}
}

func TestUntrustedCompletionCannotSettle(t *testing.T) {
	for name, change := range map[string][2]string{
		"incomplete":         {`"status":"completed"`, `"status":"incomplete"`},
		"incomplete details": {`"incomplete_details":null`, `"incomplete_details":{"reason":"max_output_tokens"}`},
		"error":              {`"error":null`, `"error":{"message":"sensitive"}`},
		"wrong model":        {model, "another-model"},
		"wrong effort":       {`"low"`, `"high"`},
		"wrong campaign":     {campaignID, "unrelated"},
		"wrong tier":         {`"default"`, `"priority"`},
		"empty output":       {`"type":"message"`, `"type":"function_call"`},
		"refusal":            {`"output_text"`, `"refusal"`},
		"response text":      {`\"ok\"`, `\"unknown\"`},
		"missing usage":      {`"usage"`, `"unavailable"`},
		"missing reasoning":  {`"reasoning_tokens"`, `"other"`},
		"null reasoning":     {`"reasoning_tokens":40`, `"reasoning_tokens":null`},
		"missing total":      {`"total_tokens"`, `"ignored"`},
		"wrong total":        {`"total_tokens":580`, `"total_tokens":579`},
		"excess cached":      {`"cached_tokens":20`, `"cached_tokens":501`},
		"excess reasoning":   {`"reasoning_tokens":40`, `"reasoning_tokens":81`},
		"ambiguous alias":    {`"input_tokens":500`, `"Input_Tokens":500`},
		"duplicate":          {`"input_tokens":500`, `"input_tokens":800,"input_tokens":500`},
		"negative":           {`"input_tokens":500`, `"input_tokens":-500`},
		"quoted":             {`"input_tokens":500`, `"input_tokens":"500"`},
		"exponent":           {`"input_tokens":500`, `"input_tokens":5e2`},
		"trailing object":    {validBody, validBody + "{}"},
	} {
		t.Run(name, func(t *testing.T) {
			a := fixture(t)
			raw := strings.Replace(validBody, change[0], change[1], 1)
			if raw == validBody {
				t.Fatal("test did not change input")
			}
			result, err := simulate(t.Context(), a, func(*http.Request) (*http.Response, error) { return okResponse(raw), nil })
			if err != errPending || result.Attempts != 1 {
				t.Fatalf("outcome=%+v err=%v", result, err)
			}
			checkState(t, openTestLedger(t, a), "unknown", campaignLimit, 0, 0, 0, 0)
		})
	}
}

func TestOverrunLiabilitySurvivesReopen(t *testing.T) {
	raw := strings.NewReplacer(`"input_tokens":500`, `"input_tokens":70000`, `"total_tokens":580`, `"total_tokens":70080`).Replace(validBody)
	for _, scenario := range []string{"completed", "rejected", "close", "malformed output", "receipt write failed"} {
		t.Run(scenario, func(t *testing.T) {
			a := fixture(t)
			l := openTestLedger(t, a)
			if scenario == "receipt write failed" {
				execSQL(t, l, `CREATE TRIGGER deny_receipt BEFORE INSERT ON stage1_receipts BEGIN SELECT RAISE(ABORT,'unavailable'); END`)
			}
			result, err := simulate(t.Context(), a, func(*http.Request) (*http.Response, error) {
				resp := okResponse(raw)
				switch scenario {
				case "rejected":
					resp.StatusCode = 502
				case "close":
					resp.Body = closeError{strings.NewReader(raw)}
				case "malformed output":
					resp = okResponse(strings.Replace(raw, "output_text", "refusal", 1))
				}
				return resp, nil
			})
			if err != errOverrun || result.Attempts != 1 || result.Status != "overrun_paused" {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			reopened := openTestLedger(t, a)
			if scenario == "completed" {
				checkState(t, reopened, "settled", 0, 2_315_280, 1, 0, 1)
				if err := reopened.reconcile(t.Context(), campaignID); err != errOverrun {
					t.Fatalf("lost overrun status: %v", err)
				}
			} else {
				checkState(t, reopened, "unknown", campaignLimit, 0, 0, 0, 1)
				var exposure int64
				if err := reopened.db.QueryRow("SELECT observed_exposure FROM stage1_reservations").Scan(&exposure); err != nil || exposure != 2_315_280 {
					t.Fatalf("exposure=%d err=%v", exposure, err)
				}
			}
		})
	}
}

func TestOwnerGenerationIsSingleUse(t *testing.T) {
	a := fixture(t)
	l := openTestLedger(t, a)
	other := openTestLedger(t, a)
	ctx := t.Context()
	now := func() time.Time { return at }
	grant, err := l.reserve(ctx, campaignID, campaignLimit, at)
	if err != nil {
		t.Fatal(err)
	}
	r, valid := parseReceipt([]byte(validBody))
	if !valid {
		t.Fatal("fixture invalid")
	}
	if other.record(ctx, grant, r) == nil || other.unknown(ctx, grant, r) == nil {
		t.Fatal("premature mutation")
	}
	if other.reconcile(ctx, campaignID) == nil {
		t.Fatal("released without evidence")
	}
	for _, alter := range []func(*owner){
		func(o *owner) { o.nonce += "x" }, func(o *owner) { o.generation++ }, func(o *owner) { o.month = "2027-01" },
		func(o *owner) { o.reserved-- }, func(o *owner) { o.hash[0] ^= 1 }, func(o *owner) { o.id += "x" },
	} {
		stale := grant
		alter(&stale)
		if other.consume(ctx, stale, now) == nil {
			t.Fatal("stale owner consumed authorization")
		}
	}
	if err := l.consume(ctx, grant, now); err != nil {
		t.Fatal(err)
	}
	if other.consume(ctx, grant, now) == nil {
		t.Fatal("authorization used twice")
	}
	stale := grant
	stale.generation++
	if other.record(ctx, stale, r) == nil || other.unknown(ctx, stale, r) == nil {
		t.Fatal("stale owner wrote outcome")
	}
	if err := l.record(ctx, grant, r); err != nil {
		t.Fatal(err)
	}
	if err := other.reconcile(ctx, campaignID); err != nil {
		t.Fatal(err)
	}
	checkState(t, l, "settled", 0, 21780, 1, 0, 0)
	if _, err := other.reserve(ctx, campaignID, 1, at); err == nil {
		t.Fatal("completed owner replayed")
	}
	if _, err := other.reserve(ctx, "over-limit", campaignLimit-r.exposure+1, at); err == nil {
		t.Fatal("one micro-USD over campaign accepted")
	}
	next, err := other.reserve(ctx, "distinct-operation", campaignLimit-r.exposure, at)
	if err != nil || next.generation != grant.generation+1 {
		t.Fatalf("new generation=%d err=%v", next.generation, err)
	}
	if l.consume(ctx, grant, now) == nil || l.record(ctx, grant, r) == nil || l.unknown(ctx, grant, r) == nil {
		t.Fatal("old owner replaced next generation")
	}
	execSQL(t, l, "UPDATE stage1_control SET operator_paused=1")
	if other.consume(ctx, next, now) == nil {
		t.Fatal("operator pause between reserve and consume ignored")
	}
}

func TestStage1UnquantifiedAndAbsentUsage(t *testing.T) {
	for _, tc := range []struct{ name, input, output, reason string }{
		{"input out of range", "9223372036854775808", "80", "usage_count_out_of_range"},
		{"output out of range", "500", "9223372036854775808", "usage_count_out_of_range"},
		{"input pricing", "9223372036854775807", "80", "usage_cost_uncomputable"},
		{"output pricing", "500", "9223372036854775807", "usage_cost_uncomputable"},
		{"bad second field", "9223372036854775808", "null", ""},
		{"bad first field", "1e4", "9223372036854775808", ""},
		{"quoted first field", `"1"`, "9223372036854775808", ""},
		{"fractional second field", "9223372036854775808", "0.5", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fixture(t)
			raw := strings.NewReplacer(`"input_tokens":500`, `"input_tokens":`+tc.input, `"output_tokens":80`, `"output_tokens":`+tc.output).Replace(validBody)
			l := openTestLedger(t, a)
			result, err := simulate(t.Context(), a, func(*http.Request) (*http.Response, error) {
				execSQL(t, l, `UPDATE stage1_control SET operator_paused=1`)
				return okResponse(raw), nil
			})
			wantErr, pause, status := errPending, 0, "pending"
			if tc.reason != "" {
				wantErr, pause, status = errUnquantified, 1, "unquantified_paused"
			}
			if err != wantErr || result.Status != status || result.Attempts != 1 {
				t.Fatalf("first=%+v err=%v", result, err)
			}
			checkState(t, l, "unknown", campaignLimit, 0, 0, 1, pause)
			var reason string
			var absent bool
			if err := l.db.QueryRow(`SELECT COALESCE(unquantified,''),observed_exposure IS NULL FROM stage1_reservations`).Scan(&reason, &absent); err != nil || reason != tc.reason || !absent {
				t.Fatalf("reason=%q absent=%t err=%v", reason, absent, err)
			}
			if got := children(t, a, "recover")[0]; got != status+"/0" {
				t.Fatalf("restart=%s", got)
			}
			checkState(t, l, "unknown", campaignLimit, 0, 0, 1, pause)
		})
	}
}

func TestStage1ReasoningPresence(t *testing.T) {
	for _, tc := range []struct {
		name, field, status, phase string
		hold, exposure             int64
		receipts                   int
	}{
		{"omitted", "", "pending", "unknown", campaignLimit, 0, 0},
		{"explicit zero", `"reasoning_tokens":0`, "reconciled", "settled", 0, 21780, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(validBody, `"reasoning_tokens":40`, tc.field, 1)
			a := fixture(t)
			result, err := simulate(t.Context(), a, func(*http.Request) (*http.Response, error) { return okResponse(raw), nil })
			if (err == nil) != (tc.receipts == 1) || result.Status != tc.status || result.Attempts != 1 {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if got := children(t, a, "recover")[0]; got != tc.status+"/0" {
				t.Fatalf("restart=%s", got)
			}
			checkState(t, openTestLedger(t, a), tc.phase, tc.hold, tc.exposure, tc.receipts, 0, 0)
		})
	}
}

func TestStage1RejectedEnvelopePreservesLiability(t *testing.T) {
	over := strings.NewReplacer(`"input_tokens":500`, `"input_tokens":70000`, `"total_tokens":580`, `"total_tokens":70080`).Replace(validBody)
	for _, tc := range []struct {
		name, body, replacement string
		want                    error
	}{
		{"mixed key overage", over, `"traceId":"x",`, errOverrun},
		{"duplicate unrelated key", over, `"note":"a","note":"b",`, errOverrun},
		{"deep unrelated value", over, `"deep":` + strings.Repeat("[", 34) + "0" + strings.Repeat("]", 34) + ",", errOverrun},
		{"mixed key unquantified", strings.Replace(over, "70000", "9223372036854775808", 1), `"traceId":"x",`, errUnquantified},
		{"invalid but within hold", validBody, `"traceId":"x",`, errPending},
		{"ambiguous model", strings.Replace(over, `"model":`, `"MODEL":"other","model":`, 1), "", errPending},
		{"ambiguous usage", strings.Replace(over, `"usage":`, `"usage":{},"usage":`, 1), "", errPending},
		{"ambiguous input", strings.Replace(over, `"input_tokens":70000`, `"input_tokens":70000,"Input_Tokens":1`, 1), "", errPending},
		{"ambiguous output", strings.Replace(over, `"output_tokens":80`, `"output_tokens":80,"output_tokens":90`, 1), "", errPending},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fixture(t)
			raw := strings.Replace(tc.body, `"metadata":{`, `"metadata":{`+tc.replacement, 1)
			result, err := simulate(t.Context(), a, func(*http.Request) (*http.Response, error) {
				resp := okResponse(raw)
				if strings.HasPrefix(tc.name, "mixed key") {
					resp.StatusCode = http.StatusBadGateway
				}
				return resp, nil
			})
			if err != tc.want || result.Attempts != 1 {
				t.Fatalf("result=%+v err=%v want=%v", result, err, tc.want)
			}
			l := openTestLedger(t, a)
			pause := 1
			if tc.want == errPending {
				pause = 0
			}
			checkState(t, l, "unknown", campaignLimit, 0, 0, 0, pause)
			var exposure int64
			if err := l.db.QueryRow(`SELECT COALESCE(observed_exposure,0) FROM stage1_reservations`).Scan(&exposure); err != nil {
				t.Fatal(err)
			}
			if tc.want == errOverrun && exposure != 2_315_280 || tc.want != errOverrun && exposure != 0 {
				t.Fatalf("observed=%d", exposure)
			}
			if got := children(t, a, "recover")[0]; got != result.Status+"/0" {
				t.Fatalf("restart=%s", got)
			}
		})
	}
}

func TestStage1PartialReasoningCannotSettle(t *testing.T) {
	a := fixture(t)
	raw := strings.Replace(validBody, `"type":"reasoning"`, `"type":"reasoning","status":"incomplete"`, 1)
	result, err := simulate(t.Context(), a, func(*http.Request) (*http.Response, error) { return okResponse(raw), nil })
	if err != errPending || result.Attempts != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if got := children(t, a, "recover")[0]; got != "pending/0" {
		t.Fatalf("restart=%s", got)
	}
	checkState(t, openTestLedger(t, a), "unknown", campaignLimit, 0, 0, 0, 0)
}

func TestStage1ReviewedScope(t *testing.T) {
	a := fixture(t)
	// Independently calculated from a fixed synthetic set of terms. A
	// change in units, date formatting or field order requires review.
	vector := a
	vector.parent.path, vector.parent.uid = "/fixture/private-parent", 1000
	vector.parent.device, vector.parent.inode, vector.parent.fsType = 1, 2, unix.EXT4_SUPER_MAGIC
	vector.ledgerID = sha256.Sum256([]byte("fixture ledger"))
	if fmt.Sprintf("%x", vector.scope()) != "2c4f0a52624d5b0e2671d54648b97ee0f66c44a949b4c38e8ae11e4b11d2a48c" {
		t.Fatal("unexpected release commitment")
	}
	for name, change := range map[string]func(*approval){
		"missing seal":      func(b *approval) { b.reviewedScope = [32]byte{} },
		"input evidence":    func(b *approval) { b.inputEvidence[0] ^= 1 },
		"pricing evidence":  func(b *approval) { b.rateEvidence[0] ^= 1 },
		"ceiling evidence":  func(b *approval) { b.ceilingEvidence[0] ^= 1 },
		"verified tokens":   func(b *approval) { b.verifiedInputBound-- },
		"month exposure":    func(b *approval) { b.priorLocal++ },
		"other liabilities": func(b *approval) { b.otherGross++ },
		"provider limit":    func(b *approval) { b.hardLimit-- },
		"window":            func(b *approval) { b.expires = b.expires.Add(-time.Minute) },
		"project":           func(b *approval) { b.project = "proj_other" },
		"key":               func(b *approval) { b.keySHA256[0] ^= 1 },
		"ledger":            func(b *approval) { b.ledgerID[0] ^= 1 },
		"installation":      func(b *approval) { b.parent.installation[0] ^= 1 },
		"parent":            func(b *approval) { b.parent.inode++ },
	} {
		t.Run(name, func(t *testing.T) {
			b := a
			change(&b)
			result, err := run(t.Context(), b, nil, nil, nil)
			if err != errProof || result != (Result{Status: "disabled"}) {
				t.Fatal("changed terms survived the original scope pin")
			}
		})
	}
}

func TestStage1CostBoundary(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		input, output, expected int64
		paused                  int
	}{
		{"at maximum", 50_000, 4096, 1_920_336, 0},
		{"extra input", 50_001, 4096, 1_920_369, 1},
		{"extra output", 50_000, 4097, 1_920_402, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fixture(t)
			body := strings.NewReplacer(
				`"input_tokens":500`, fmt.Sprintf(`"input_tokens":%d`, tc.input),
				`"output_tokens":80`, fmt.Sprintf(`"output_tokens":%d`, tc.output),
				`"total_tokens":580`, fmt.Sprintf(`"total_tokens":%d`, tc.input+tc.output),
			).Replace(validBody)
			r, err := simulate(t.Context(), a, func(*http.Request) (*http.Response, error) {
				return okResponse(body), nil
			})
			if r.Attempts != 1 || (tc.paused == 0 && err != nil) || (tc.paused == 1 && err != errOverrun) {
				t.Fatalf("unexpected accounting status %q: %v", r.Status, err)
			}
			checkState(t, openTestLedger(t, a), "settled", 0, tc.expected, 1, 0, tc.paused)
		})
	}
}
