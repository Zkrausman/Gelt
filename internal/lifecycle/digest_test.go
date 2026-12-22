package lifecycle

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func digestFile(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

const funnelFixture = `{"schema":"gelt.research.funnel.v1","total_count":3,"duplicate_count":1,
"stage_counts":{"discovered":1,"screened":0,"extracted":0,"compiled":1,"qualified":0,"rejected":1,"not_representable":0},
"top_blockers":[{"tag":"never-print","count":1}],"paid_llm_cost_usd":"0"}`

func TestDigestFull(t *testing.T) {
	dir := t.TempDir()
	tick(t, dir, 0, "0", "current", "5", 0, 1)
	f, _, at := inputs(0, "0", "current", "5")
	const records = `{"table":"strategies","config_json":"never-print"}
{"table":"fills","bar_ts":"2024-12-25T00:00:00Z"}
{"table":"fills","bar_ts":"2024-12-31T00:00:00Z"}
{"table":"fills","bar_ts":"2025-01-01T00:00:00Z"}
{"table":"fills","bar_ts":"2025-01-01T00:00:00.001Z"}
{"table":"alerts","ts_utc":"2025-01-01T00:00:00Z","message":"Authorization: Bearer never-print"}
{"table":"alerts","ts_utc":"2025-01-01T00:00:00Z","message":"unclassified-value"}
{"table":"lifecycle_receipts","ts_utc":"2024-12-30T00:00:00Z","reason_code":"never-print"}
`
	paths := DigestInputs{Fleet: digestFile(t, string(f)), Lifecycle: filepath.Join(dir, "snapshot.json"), Store: digestFile(t, records), Research: digestFile(t, funnelFixture)}
	for _, tc := range []struct {
		period          string
		fills, receipts int
	}{{"daily", 1, 0}, {"weekly", 2, 1}} {
		d, err := Digest(paths, tc.period, at)
		if err != nil {
			t.Fatal(err)
		}
		if d.Fleet.Mode != "replay" || d.Fleet.Counts["latest_bar_in_window"] != 1 ||
			d.Lifecycle.Counts["recent_receipts_in_window"] != 1 || d.Research.Counts["total"] != 3 ||
			d.Store.Counts["fills"] != tc.fills || d.Store.Counts["alerts"] != 2 || d.Store.Counts["redacted_alerts"] != 1 || d.Store.Counts["lifecycle_receipts"] != tc.receipts {
			t.Fatal("unexpected digest counts")
		}
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"never-print", "unclassified-value", "Bearer", "alpha", "rule_digest"} {
			if bytes.Contains(raw, []byte(text)) {
				t.Fatal("digest exposed source text")
			}
		}
		again, err := Digest(paths, tc.period, at.In(time.FixedZone("offset", 3600)))
		if err != nil {
			t.Fatal(err)
		}
		repeated, err := json.Marshal(again)
		if err != nil || !bytes.Equal(raw, repeated) {
			t.Fatal("unstable digest", err)
		}
	}
	if string(read(t, paths.Store)) != records {
		t.Fatal("modified store export")
	}
}

func TestDigestMissingAndMalformed(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent")
	d, err := Digest(DigestInputs{Fleet: missing, Research: digestFile(t, funnelFixture)}, "weekly", start)
	if err != nil || d.Fleet.Status != "unavailable" || d.Fleet.Counts != nil || strings.Count(d.Markdown, "unavailable") != 3 || d.Research.Counts["duplicates"] != 1 {
		t.Fatal("missing input handling", err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("created missing input")
	}
	for _, input := range []DigestInputs{
		{Store: digestFile(t, `{"table":"alerts","ts_utc":"never-print"}`)},
		{Store: digestFile(t, `{"table":"fills","bar_ts":null}`)},
		{Research: digestFile(t, strings.Replace(funnelFixture, `"total_count":3`, `"total_count":4`, 1))},
		{Research: digestFile(t, strings.Replace(funnelFixture, `"screened":0`, `"screened":null`, 1))},
		{Lifecycle: digestFile(t, `{"tier3_locked":false}`)},
		{Fleet: digestFile(t, `{"Schema":"never-print","Schema":"duplicate"}`)},
	} {
		if _, err := Digest(input, "daily", start); err == nil || strings.Contains(err.Error(), "never-print") {
			t.Fatal("missing or unsafe error")
		}
	}
}
