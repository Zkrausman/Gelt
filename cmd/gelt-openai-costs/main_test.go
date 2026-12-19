//go:build gelt_openai_costs

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

var sampleTime = time.Date(2026, 12, 31, 23, 59, 59, 900000000, time.UTC)
var fixtureKey = "sk-" + "admin-" + strings.Repeat("Z", 32)

const private = "SYNTHETIC_PRIVATE_MARKER"

type fake func(*http.Request) (*http.Response, error)

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(r *http.Request, s string) *http.Response {
	return &http.Response{Request: r, StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(s)), ContentLength: int64(len(s))}
}

func bucket(day int, v string) string {
	start := time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC).Unix()
	row := ""
	if v != "" {
		row = fmt.Sprintf(`{"object":"organization.costs.result","amount":{"value":%s,"currency":"usd"},"line_item":null,"project_id":null,"list_amount":null}`, v)
	}
	return fmt.Sprintf(`{"object":"bucket","start_time":%d,"end_time":%d,"results":[%s]}`, start, min(start+86400, sampleTime.Unix()), row)
}

func page(rows, cursor string) string {
	next := "null"
	if cursor != "" {
		next = strconv.Quote(cursor)
	}
	return fmt.Sprintf(`{"object":"page","data":[%s],"has_more":%t,"next_page":%s}`, rows, cursor != "", next)
}

func invoke(t *testing.T, args []string, input string, rt fake, want int) string {
	t.Helper()
	var out, diag bytes.Buffer
	now := sampleTime
	code := run(args, strings.NewReader(input), &out, &diag, rt, func() time.Time { v := now; now = now.Add(time.Second); return v })
	if code != want || code != 0 && out.Len() != 0 || code == 0 && diag.Len() != 0 {
		t.Fatalf("status %d wanted %d, stdout size %d stderr size %d", code, want, out.Len(), diag.Len())
	}
	for _, s := range []string{fixtureKey, private, "Authorization", "Bearer", "list_amount", "project_id", "next_page"} {
		if strings.Contains(out.String()+diag.String(), s) {
			t.Fatal("unsafe output")
		}
	}
	return out.String()
}

func collect(t *testing.T, rt fake, want int) receipt {
	t.Helper()
	out := invoke(t, []string{"--read-mtd"}, fixtureKey+"\n", rt, want)
	var r receipt
	if want == 0 {
		if json.Unmarshal([]byte(out), &r) != nil || !r.ReportOnly || !r.Unknown || !r.Disabled || !r.Unproven || r.Currency != "usd" || r.Pages != len(r.Received) {
			t.Fatal("receipt")
		}
	}
	return r
}

func TestWindow(t *testing.T) {
	cursor := private + "+/=&?%#"
	calls := 0
	r := collect(t, func(req *http.Request) (*http.Response, error) {
		calls++
		q := url.Values{"start_time": {"1796083200"}, "end_time": {"1798761599"},
			"limit": {"31"}, "bucket_width": {"1d"}}
		if calls == 2 {
			q.Set("page", cursor)
		}
		until, ok := req.Context().Deadline()
		if !ok || time.Until(until) <= 0 || time.Until(until) > requestTimeout ||
			req.Method != "GET" || req.Host != "api.openai.com" || req.URL.String() != "https://api.openai.com/v1/organization/costs?"+q.Encode() ||
			req.Body != nil || req.Header.Get("Authorization") != "Bearer "+fixtureKey || len(req.Header) != 2 || req.Header.Get("Accept") != "application/json" {
			t.Fatal("unexpected request")
		}
		if calls == 1 {
			a := strings.Replace(bucket(1, "123456789.123456789123456789"), `"list_amount":null`, `"list_amount":{"currency":"usd","value":999}`, 1)
			return response(req, page(a+","+bucket(2, "-0.000001"), cursor)), nil
		}
		return response(req, page(strings.Replace(bucket(31, "1e-7"), `,"list_amount":null`, "", 1), "")), nil
	}, 0)
	if calls != 2 || r.Cost != "123456789.123455889123456789" || r.Start != 1796083200 || r.End != 1798761599 || r.Buckets != 3 || r.Pages != 2 || !r.Received[1].Equal(sampleTime.Add(2*time.Second)) {
		t.Fatal("wrong total or window")
	}
}

func TestNoRead(t *testing.T) {
	deny := func(*http.Request) (*http.Response, error) { t.Fatal("network attempted"); return nil, nil }
	for _, input := range []string{"", private, fixtureKey + "\n\n", fixtureKey + " x", fixtureKey + "\r\n", strings.Repeat("a", 600), "sk-" + "admin-short"} {
		invoke(t, []string{"--read-mtd"}, input, deny, 2)
	}
	for _, a := range [][]string{nil, {private}, {"--read-mtd", private}, {"--base-url", private}} {
		invoke(t, a, fixtureKey, deny, 2)
	}
	invoke(t, []string{"--help"}, "", deny, 0)
	tr := transport()
	if tr.Proxy != nil || !tr.DisableKeepAlives || !tr.DisableCompression || tr.TLSClientConfig.RootCAs != nil || tr.TLSClientConfig.InsecureSkipVerify || tr.Protocols.HTTP2() {
		t.Fatal("transport defaults")
	}
}

func TestEmptyAndSigned(t *testing.T) {
	for v, want := range map[string]string{"empty": "0", "": "0", "-1E-8": "-0.00000001",
		"-0": "0", "1e+3": "1000"} {
		rows := bucket(1, v)
		if v == "empty" {
			rows = ""
		}
		got := collect(t, func(r *http.Request) (*http.Response, error) { return response(r, page(rows, "")), nil }, 0)
		if got.Cost != want {
			t.Fatal("signed amount")
		}
	}
}

func TestMalformed(t *testing.T) {
	valid := page(bucket(1, "12.5"), "")
	replace := func(from, to string) string {
		if !strings.Contains(valid, from) {
			t.Fatal("fixture")
		}
		return strings.Replace(valid, from, to, 1)
	}
	cases := map[string]string{
		"missing":      replace(`"has_more":false,`, ""),
		"null":         replace("false", "null"),
		"bool":         replace("false", "0"),
		"no-next":      replace(`,"next_page":null`, ""),
		"blank":        page("", " "),
		"control":      page("", "a\nb"),
		"oversize":     page("", strings.Repeat("z", 2049)),
		"wrong-next":   replace(`"next_page":null`, `"next_page":"x"`),
		"true-null":    replace("false", "true"),
		"error":        `{"error":{"message":"SYNTHETIC_PRIVATE_MARKER"}}`,
		"wrong-object": replace(`"bucket"`, `"page"`),
		"duplicate":    replace(`"value":12.5`, `"value":12.5,"v\u0061lue":12.5`),
		"dup-page":     replace(`"has_more":false`, `"has_more":true,"has_more":false`),
		"trailing":     valid + "{}",
		"partial":      valid[:len(valid)-1],
		"currency":     replace("usd", "eur"),
		"dup-currency": replace(`"currency":"usd"`, `"currency":"usd","currency":"usd"`),
		"bool-value":   replace("12.5", "true"),
		"null-value":   replace("12.5", "null"),
		"string":       replace("12.5", `"12.5"`),
		"huge":         replace("12.5", "1e999999"),
		"long":         replace("12.5", strings.Repeat("9", 90)),
		"no-amount":    replace(`"amount":`, `"other":`),
		"array-null":   page("null", ""),
		"rows-null":    `{"object":"page","data":null,"has_more":false,"next_page":null}`,
		"early":        page(bucket(0, "1"), ""),
		"future":       page(bucket(32, "1"), ""),
		"repeat":       page(bucket(1, "1")+","+bucket(1, "1"), ""),
		"offset":       replace("1796083200", "1796083201"),
		"end":          replace("1796169600", "1796169599"),
		"time-bool":    replace("1796083200", "false"),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			calls := 0
			collect(t, func(r *http.Request) (*http.Response, error) { calls++; return response(r, body), nil }, 1)
			if calls != 1 {
				t.Fatal("retry")
			}
		})
	}
}

func TestFailures(t *testing.T) {
	for name, n := range map[string]int{
		"redirect":   1,
		"401":        1,
		"429":        1,
		"timeout":    1,
		"huge":       1,
		"partial":    1,
		"changed":    1,
		"page2":      2,
		"cycle":      3,
		"overlap":    2,
		"pages":      maxPages,
		"total":      4,
		"wrong-type": 1,
		"close":      1,
		"body":       1} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			collect(t, func(r *http.Request) (*http.Response, error) {
				calls++
				res := response(r, page(bucket(1, "1"), ""))
				switch name {
				case "redirect":
					res.StatusCode = 307
					res.Header.Set("Location", "https://example.invalid/"+private)
				case "401", "429":
					res.StatusCode, _ = strconv.Atoi(name)
					res.Header.Set("Retry-After", "1")
				case "timeout":
					return nil, context.DeadlineExceeded
				case "huge":
					res = response(r, strings.Repeat(" ", maxPageBytes+1))
					res.ContentLength = -1
				case "partial":
					res.StatusCode = 206
				case "changed":
					u := *r.URL
					u.Host = "example.invalid"
					r.URL = &u
				case "page2", "overlap":
					if calls == 1 {
						return response(r, page(bucket(1, "1"), private)), nil
					}
					if name == "page2" {
						return nil, errors.New(private)
					}
				case "cycle":
					return response(r, page("", private+strconv.Itoa(calls%2))), nil
				case "pages", "total":
					body := page("", private+strconv.Itoa(calls))
					if name == "total" {
						body += strings.Repeat(" ", maxPageBytes-len(body))
					}
					return response(r, body), nil
				case "wrong-type":
					res.Header.Set("Content-Type", "text/html")
				case "close":
					res.Body = badClose{res.Body}
				case "body":
					res.ContentLength++
				}
				return res, nil
			}, 1)
			if calls != n {
				t.Fatalf("got %d requests want %d", calls, n)
			}
		})
	}
}

type badClose struct{ io.ReadCloser }

func (b badClose) Close() error { _ = b.ReadCloser.Close(); return errors.New(private) }

func TestTimeAndCancellation(t *testing.T) {
	deny := fake(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected request"); return nil, nil })
	month := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, ok := fetch(context.Background(), deny, func() time.Time { return month }, fixtureKey); ok {
		t.Fatal("empty window")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := fetch(ctx, deny, func() time.Time { return sampleTime }, fixtureKey); ok {
		t.Fatal("canceled")
	}
	now := sampleTime
	rt := fake(func(req *http.Request) (*http.Response, error) {
		now = now.Add(-time.Second)
		return response(req, page("", "")), nil
	})
	if _, ok := fetch(context.Background(), rt, func() time.Time { return now }, fixtureKey); ok {
		t.Fatal("reversed clock")
	}
}

func TestAdditionalReportMetadata(t *testing.T) {
	// Entirely synthetic. Neither the labels nor the ISO display fields
	// participate in accounting, pagination or the sanitized receipt.
	body := `{"object":"page","display_label":"SYNTHETIC_PRIVATE_MARKER",
 "error":null,"extra":1,"extra":2,"notes":{"future":[true,null]},
 "has_more":false,"next_page":null,"data":[{
 "object":"bucket","start_time":1796083200,"end_time":1796169600,
 "start_time_iso":"2026-12-01T00:00:00Z","end_time_iso":"2026-12-02T00:00:00Z",
 "results":[{"object":"organization.costs.result",
 "organization_id":"SYNTHETIC_PRIVATE_MARKER","organization_name":"SYNTHETIC_PRIVATE_MARKER",
 "project_id":null,"line_item":null,"project_name":null,"user_email":null,
 "quantity":0,"model_family":"SYNTHETIC_PRIVATE_MARKER",
 "list_amount":{"future_shape":[{"value":false}]},"unused":null,"unused":1,
 "amount":{"currency":"usd","value":12.375,"future":"SYNTHETIC_PRIVATE_MARKER","future":0}}]}]}`
	got := collect(t, func(r *http.Request) (*http.Response, error) { return response(r, body), nil }, 0)
	if got.Cost != "12.375" || got.Buckets != 1 || got.Pages != 1 {
		t.Fatal("unexpected report")
	}
}
