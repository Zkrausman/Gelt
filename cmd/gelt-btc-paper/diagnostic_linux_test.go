//go:build gelt_btc_paper

package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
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
