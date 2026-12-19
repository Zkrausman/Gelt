//go:build gelt_btc_paper

package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"
)

var (
	errOutcomeUnavailable = errors.New("outcome unavailable")
	errBeforePost         = errors.New("before post")
	errNoResponse         = errors.New("no response")
	errInvalidResponse    = errors.New("invalid response")
	errInvalidBinding     = errors.New("invalid binding")
)

type postStatus struct{ status, code int }

func (postStatus) Error() string { return "paper submit HTTP status" }

// Only these literal integer pairs can contribute a provider code. Never
// forward message, headers, unknown numbers, fragments or duplicate codes.
func postFailure(res *http.Response, media string) error {
	d := postStatus{status: res.StatusCode}
	if d.status < 100 || d.status > 599 {
		return errInvalidResponse
	}
	if media != "application/json" || (d.status != 422 && d.status != 403) || res.Header.Get("Content-Range") != "" {
		return d
	}
	const limit = 8192
	raw, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil || len(raw) > limit || !utf8.Valid(raw) || (res.ContentLength >= 0 && res.ContentLength != int64(len(raw))) {
		return d
	}
	code := string(selectFields(raw, "code")["code"])
	switch {
	case d.status == 422 && code == "42210000":
		d.code = 42210000
	case d.status == 403 && code == "40310000":
		d.code = 40310000
	}
	return d
}

// Never format an underlying error. The category concerns this invocation
// only, not whether the broker accepted any earlier request.
func failureText(args []string, err error) string {
	const generic = "paper action unavailable; preserve state and reconcile any existing intent"
	if len(args) == 0 || args[0] != "--submit-once" {
		return generic
	}
	category := "output_unavailable"
	switch err {
	case errHold, errBeforePost:
		category = "before_post"
	case errOutcomeUnavailable:
		category = "outcome_unavailable"
	case errNoResponse:
		category = "no_response"
	case errInvalidResponse:
		category = "response_invalid"
	case errInvalidBinding:
		category = "response_binding"
	default:
		if d, ok := err.(postStatus); ok {
			category = "http_status=" + strconv.Itoa(d.status)
			if d.code != 0 {
				category += " provider_code=" + strconv.Itoa(d.code)
			}
		}
	}
	return "paper submit " + category + "; preserve state and reconcile any existing intent"
}

// A diagnostic has no authority over admission, settlement or recovery.
// No provider strings, headers, identifiers or error text are serialized.
type postOutcome struct {
	Phase        string `json:"phase"`
	HTTPStatus   int    `json:"http_status,omitempty"`
	ProviderCode int    `json:"provider_code,omitempty"`
}

func (o postOutcome) persist(s store, cause error) bool {
	if cause == errInvalidBinding {
		o.Phase = "response_binding"
	} else if d, ok := cause.(postStatus); ok && d.status == o.HTTPStatus {
		o.Phase = "http_status"
		o.ProviderCode = d.code // postFailure admits only the two fixed pairs.
	}
	b, err := json.Marshal(o)
	return err == nil && s.once("post-outcome", b) == nil
}
