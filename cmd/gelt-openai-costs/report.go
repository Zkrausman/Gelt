//go:build gelt_openai_costs

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type object map[string]json.RawMessage

// Exact names, including escaped duplicates. No case folding, unknown
// fields, implicit zero values, or trailing JSON at any object boundary.
func decode(raw []byte, allowed string) object {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	names := strings.Fields(allowed)
	m := object{}
	for d.More() {
		tok, err := d.Token()
		k, ok := tok.(string)
		if err != nil || !ok || m[k] != nil || !slices.Contains(names, k) {
			return nil
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil
		}
		m[k] = v
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') {
		return nil
	}
	if _, err := d.Token(); err != io.EOF {
		return nil
	}
	return m
}

func text(raw []byte) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

var number = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]{1,2})?$`)

func amount(raw []byte) *big.Rat {
	m := decode(raw, "currency value")
	s := string(m["value"])
	if text(m["currency"]) != "usd" || len(s) > 64 || !number.MatchString(s) {
		return nil
	}
	n, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil
	}
	return n
}

func result(raw []byte) *big.Rat {
	m := decode(raw, "object amount list_amount line_item project_id api_key_id api_source completion_window model model_family quantity quantity_unit token_type user_id")
	if text(m["object"]) != "organization.costs.result" || string(m["line_item"]) != "null" || string(m["project_id"]) != "null" {
		return nil
	}
	for name, v := range m {
		switch name {
		case "object", "amount":
		case "list_amount":
			if string(v) != "null" && amount(v) == nil {
				return nil
			}
		default:
			// No grouping was requested. Reject attributed rows rather than
			// mixing breakdowns with organization totals.
			if string(v) != "null" {
				return nil
			}
		}
	}
	return amount(m["amount"])
}

type report struct {
	start, end, last int64
	buckets          int
	total            big.Rat
}

func (r *report) cost() string {
	// A <=64-byte decimal literal with a <=2-digit exponent has at most
	// 64+99 fractional places. Addition never increases that scale.
	s := r.total.FloatString(163)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

func (r *report) bucket(raw []byte) bool {
	b := decode(raw, "object start_time end_time results")
	start, e1 := strconv.ParseInt(string(b["start_time"]), 10, 64)
	end, e2 := strconv.ParseInt(string(b["end_time"]), 10, 64)
	const day = 86400
	if text(b["object"]) != "bucket" || e1 != nil || e2 != nil || start < r.start || start >= r.end || start%day != 0 || start < r.last || end != min(start+day, r.end) {
		return false
	}
	var rows []json.RawMessage
	if json.Unmarshal(b["results"], &rows) != nil || rows == nil || len(rows) > 1 {
		return false
	}
	if len(rows) == 1 {
		n := result(rows[0])
		if n == nil {
			return false
		}
		r.total.Add(&r.total, n)
	}
	r.buckets++
	r.last = end
	return true
}

func (r *report) page(raw []byte) (string, bool) {
	if !utf8.Valid(raw) {
		return "", false
	}
	p := decode(raw, "object has_more next_page data")
	var buckets []json.RawMessage
	if text(p["object"]) != "page" || json.Unmarshal(p["data"], &buckets) != nil || buckets == nil || len(buckets) > pageLimit {
		return "", false
	}
	for _, b := range buckets {
		if !r.bucket(b) {
			return "", false
		}
	}
	switch string(p["has_more"]) {
	case "false":
		return "", string(p["next_page"]) == "null"
	case "true":
		s := text(p["next_page"])
		if len(s) == 0 || len(s) > 2048 {
			return "", false
		}
		for _, c := range s {
			if c < 0x21 || c > 0x7e {
				return "", false
			}
		}
		return s, true
	default:
		return "", false
	}
}
