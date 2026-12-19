//go:build gelt_btc_paper

package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type diagnosticTransport struct {
	f      *fixture
	status int
	body   string
}

func (d diagnosticTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := d.f.RoundTrip(req)
	if req.Method != http.MethodPost || err != nil {
		return res, err
	}
	if d.status == 0 {
		return nil, errors.New("private https://example.invalid/" + accountID)
	}
	res.StatusCode = d.status
	res.Header.Set("X-Private", orderID)
	if d.body != "" {
		res.Body = io.NopCloser(strings.NewReader(d.body))
		res.ContentLength = int64(len(d.body))
	}
	return res, nil
}

func TestSubmitDiagnostic(t *testing.T) {
	const suffix = "; preserve state and reconcile any existing intent"
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"validation", 422, `{"code":42210000,"message":"secret","account":"` + accountID + `","extra":null,"extra":[]}`, "http_status=422 provider_code=42210000"},
		{"denied", 403, `{"code":40310000,"other":123}`, "http_status=403 provider_code=40310000"},
		{"wrong-status", 403, `{"code":42210000}`, "http_status=403"},
		{"string-code", 422, `{"code":"42210000"}`, "http_status=422"},
		{"duplicate", 422, `{"code":42210000,"code":42210000}`, "http_status=422"},
		{"unknown", 422, `{"code":12345678}`, "http_status=422"},
		{"trailing", 422, `{"code":42210000}{}`, "http_status=422"},
		{"oversize", 422, `{"code":42210000}` + strings.Repeat(" ", 8193), "http_status=422"},
		{"redirect", 307, "secret", "http_status=307"},
		{"unavailable", 503, "secret", "http_status=503"},
		{"unexpected-success", 201, "secret", "http_status=201"},
		{"timeout", 0, "", "no_response"},
		{"malformed", 200, "{secret", "response_invalid"},
		{"unbound", 200, `{"id":"` + orderID + `","unexpected":"secret"}`, "response_binding"},
		{"wrong-terms", 200, "", "response_binding"},
		{"metadata", 200, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			pin := f.arm()
			r := f.runner()
			f.wrongQty = tc.name == "wrong-terms"
			r.api.rt = diagnosticTransport{f, tc.status, tc.body}
			args := []string{"--submit-once", pin}
			out, err := r.execute(t.Context(), args)
			if tc.want == "" {
				if err != nil || !out.Hold || out.Status != "submitted" {
					t.Fatal("metadata changed success")
				}
			} else if err == nil || failureText(args, err) != "paper submit "+tc.want+suffix || out != (receipt{}) {
				t.Fatal("unexpected diagnostic")
			}
			if r.state.absent("intent") {
				t.Fatal("lost intent")
			}
			f.deny(args...)
			if f.posts != 1 || f.deletes != 0 {
				t.Fatal("replayed mutation")
			}
		})
	}
}

func TestBeforePostDiagnostic(t *testing.T) {
	f := setup(t)
	pin := f.arm()
	f.perform("--stop")
	args := []string{"--submit-once", pin}
	_, err := f.runner().execute(t.Context(), args)
	if err == nil || !strings.Contains(failureText(args, err), " before_post;") || f.posts != 0 {
		t.Fatal("stop")
	}
	if failureText([]string{"--inspect", pin}, postStatus{422, 42210000}) != "paper action unavailable; preserve state and reconcile any existing intent" {
		t.Fatal("unrelated action changed")
	}
}

func TestDurablePostOutcome(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"rejected", 422, `{"code":42210000,"message":"private","extra":"` + accountID + `","other":null}`, `{"phase":"http_status","http_status":422,"provider_code":42210000}`},
		{"unknown", 422, `{"code":98765432}`, `{"phase":"http_status","http_status":422}`},
		{"transport", 0, "", `{"phase":"no_response"}`},
		{"invalid", 200, "{", `{"phase":"response_invalid","http_status":200}`},
		{"binding", 200, `{"id":"` + orderID + `","message":"private"}`, `{"phase":"response_binding","http_status":200}`},
		{"bound", 200, "", `{"phase":"response_bound","http_status":200}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			pin := f.arm()
			r := f.runner()
			r.api.rt = diagnosticTransport{f, tc.status, tc.body}
			args := []string{"--submit-once", pin}
			out, err := r.execute(t.Context(), args)
			if (err == nil) != (tc.name == "bound") || err == nil && !out.Hold {
				t.Fatal("unexpected acceptance")
			}
			intent := string(r.state.read("intent"))
			f.perform("--stop")
			f.deny(args...)
			cold := f.runner().state
			if got := string(cold.read("post-outcome")); got != tc.want || intent == "" || string(cold.read("intent")) != intent || f.posts != 1 || f.deletes != 0 || cold.absent("stop") {
				t.Fatal("outcome, intent or fence changed")
			}
		})
	}
}

type failRecord struct {
	f *fixture
	s store
}

func (x failRecord) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := x.f.RoundTrip(req)
	if req.Method == http.MethodPost && x.s.once("post-outcome", []byte("occupied")) != nil {
		x.f.t.Fatal("fixture")
	}
	return res, err
}

func TestOutcomeWriteFailure(t *testing.T) {
	f := setup(t)
	pin := f.arm()
	r := f.runner()
	r.api.rt = failRecord{f, r.state}
	args := []string{"--submit-once", pin}
	out, err := r.execute(t.Context(), args)
	if err != errOutcomeUnavailable || out != (receipt{}) || !strings.Contains(failureText(args, err), "outcome_unavailable") {
		t.Fatal("missing diagnostic failure")
	}
	f.deny(args...)
	cold := f.runner().state
	if cold.absent("intent") || string(cold.read("post-outcome")) != "occupied" || f.posts != 1 || f.deletes != 0 {
		t.Fatal("replacement or retry")
	}
	if !f.perform("--inspect", pin).Hold || f.posts != 1 {
		t.Fatal("lost hold")
	}
}

func TestOutcomeBeforeTransport(t *testing.T) {
	f := setup(t)
	pin := f.arm()
	r := f.runner()
	r.now = func() instant {
		if !r.state.absent("intent") {
			f.now.Boot += int64(24 * time.Hour)
		}
		return f.now
	}
	if _, err := r.execute(t.Context(), []string{"--submit-once", pin}); err == nil || f.posts != 0 || string(f.runner().state.read("post-outcome")) != `{"phase":"before_post"}` {
		t.Fatal("expiry")
	}
}
