//go:build legacy_parked

package aistage1

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestStage1CacheWriteSettlement(t *testing.T) {
	const reads = `"cached_tokens":20`
	const writes = reads + `,"cache_write_tokens":480`
	const split = writes + `,"cache_write_tokens_details":`
	for _, tc := range []struct {
		name, fields string
		accept       bool
	}{
		{"legacy", reads, true},
		{"zero", reads + `,"cache_write_tokens":0`, true},
		{"zero split", reads + `,"cache_write_tokens":0,"cache_write_tokens_details":{"ttl_30m_tokens":0,"ttl_12h_tokens":0}`, true},
		{"writes without split", writes, true},
		{"mixed retention", split + `{"ttl_12h_tokens":180,"ttl_30m_tokens":300}`, true},
		{"short only", split + `{"ttl_30m_tokens":480,"ttl_12h_tokens":0}`, true},
		{"long only", split + `{"ttl_30m_tokens":0,"ttl_12h_tokens":480}`, true},
		{"ordinary input remains", reads + `,"cache_write_tokens":50`, true},
		{"missing reads", `"cache_write_tokens":0`, false},
		{"missing writes", reads + `,"cache_write_tokens_details":{"ttl_30m_tokens":0,"ttl_12h_tokens":0}`, false},
		{"excess writes", reads + `,"cache_write_tokens":481`, false},
		{"overflowing subset", reads + `,"cache_write_tokens":9223372036854775807`, false},
		{"out of range", reads + `,"cache_write_tokens":9223372036854775808`, false},
		{"negative", reads + `,"cache_write_tokens":-1`, false},
		{"fraction", reads + `,"cache_write_tokens":0.5`, false},
		{"exponent", reads + `,"cache_write_tokens":1e1`, false},
		{"string", reads + `,"cache_write_tokens":"0"`, false},
		{"null writes", reads + `,"cache_write_tokens":null`, false},
		{"duplicate writes", writes + `,"cache_write_tokens":480`, false},
		{"case alias", writes + `,"Cache_Write_Tokens":480`, false},
		{"unpriced class", writes + `,"other_tokens":0`, false},
		{"null split", split + `null`, false},
		{"partial split", split + `{"ttl_30m_tokens":480}`, false},
		{"split too small", split + `{"ttl_30m_tokens":479,"ttl_12h_tokens":0}`, false},
		{"split too large", split + `{"ttl_30m_tokens":1,"ttl_12h_tokens":480}`, false},
		{"negative split", split + `{"ttl_30m_tokens":481,"ttl_12h_tokens":-1}`, false},
		{"invalid split type", split + `{"ttl_30m_tokens":false,"ttl_12h_tokens":480}`, false},
		{"duplicate retention", split + `{"ttl_30m_tokens":0,"ttl_12h_tokens":480,"ttl_12h_tokens":480}`, false},
		{"unpriced retention", split + `{"ttl_30m_tokens":0,"ttl_12h_tokens":480,"ttl_24h_tokens":0}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(validBody, reads, tc.fields, 1)
			a := fixture(t)
			calls := 0
			rt := func(*http.Request) (*http.Response, error) {
				calls++
				return okResponse(raw), nil
			}
			// The second invocation must recover the original decision without sending.
			for _, attempts := range []int{1, 0} {
				result, err := simulate(t.Context(), a, rt)
				if result.Attempts != attempts || calls != 1 {
					t.Fatalf("attempts=%d calls=%d", result.Attempts, calls)
				}
				l := openTestLedger(t, a)
				if !tc.accept {
					if err != errPending || result.Status != "pending" {
						t.Fatalf("status=%s err=%v", result.Status, err)
					}
					checkState(t, l, "unknown", campaignLimit, 0, 0, 0, 0)
					continue
				}
				if err != nil || result.Status != "reconciled" {
					t.Fatalf("status=%s err=%v", result.Status, err)
				}
				// All 500 inputs at 33 plus 80 outputs at 66, independent of cache mix.
				checkState(t, l, "settled", 0, 21_780, 1, 0, 0)
				var cached int64
				if err := l.db.QueryRow("SELECT cached FROM stage1_receipts").Scan(&cached); err != nil || cached != 20 {
					t.Fatalf("cached reads=%d err=%v", cached, err)
				}
			}
		})
	}
}

func TestStage1CacheWriteOverrun(t *testing.T) {
	for _, tc := range []struct {
		name          string
		input, writes int
		observed      int64
		settle        bool
	}{
		{"inconsistent breakdown", 70_000, 70_000, 2_315_280, false},
		{"last short input", 272_000, 271_980, 8_981_280, true},
		{"unpriced long context", 272_001, 271_981, 8_981_313, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.NewReplacer(
				`"input_tokens":500`, fmt.Sprintf(`"input_tokens":%d`, tc.input),
				`"total_tokens":580`, fmt.Sprintf(`"total_tokens":%d`, tc.input+80),
				`"cached_tokens":20`, fmt.Sprintf(`"cached_tokens":20,"cache_write_tokens":%d`, tc.writes),
			).Replace(validBody)
			a := fixture(t)
			result, err := simulate(t.Context(), a, func(*http.Request) (*http.Response, error) { return okResponse(raw), nil })
			if err != errOverrun || result.Status != "overrun_paused" || result.Attempts != 1 {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if got := children(t, a, "recover")[0]; got != "overrun_paused/0" {
				t.Fatalf("restart=%s", got)
			}
			l := openTestLedger(t, a)
			if tc.settle {
				checkState(t, l, "settled", 0, tc.observed, 1, 0, 1)
			} else {
				checkState(t, l, "unknown", campaignLimit, 0, 0, 0, 1)
				var got int64
				if err := l.db.QueryRow("SELECT observed_exposure FROM stage1_reservations").Scan(&got); err != nil || got != tc.observed {
					t.Fatalf("observed=%d err=%v", got, err)
				}
			}
		})
	}
}

func TestStage1UnpricedReceiptOnRestart(t *testing.T) {
	a := fixture(t)
	l := openTestLedger(t, a)
	grant, err := l.reserve(t.Context(), campaignID, campaignLimit, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.consume(t.Context(), grant, func() time.Time { return at }); err != nil {
		t.Fatal(err)
	}
	// Recreate a previously recorded overrun with a matching commitment
	// but no applicable price for the full context.
	r, ok := parseReceipt([]byte(validBody))
	if !ok {
		t.Fatal("invalid control receipt")
	}
	r.input, r.exposure = 272_000, 8_981_280
	if err := l.record(t.Context(), grant, r); err != nil {
		t.Fatal(err)
	}
	r.input, r.exposure = 272_001, 8_981_313
	digest := l.commitment(grant, r)
	if _, err := l.db.Exec("UPDATE stage1_receipts SET input=?, exposure=?, commitment=?", r.input, r.exposure, digest[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := l.db.Exec("UPDATE stage1_reservations SET observed_exposure=?", r.exposure); err != nil {
		t.Fatal(err)
	}
	if got := children(t, a, "recover")[0]; got != "pending/0" {
		t.Fatalf("restart=%s", got)
	}
	checkState(t, l, "recorded", campaignLimit, 0, 1, 0, 1)
	var observed int64
	if err := l.db.QueryRow("SELECT observed_exposure FROM stage1_reservations").Scan(&observed); err != nil || observed != r.exposure {
		t.Fatalf("observed=%d err=%v", observed, err)
	}
}
