//go:build linux

package shadow_e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Only the assembler's fixed refusal vocabulary may reach CI. Never echo
// arbitrary child stderr, even if it resembles an otherwise valid diagnostic.
var assemblyDiagnostic = regexp.MustCompile("^Synthetic Stage 2 assembly refused\n" +
	"(stage=(?:arguments|paths|revision|assembly|inputs|evidence|soak|" +
	"soak_(?:adverse|healthy)(?:_setup|_sessions|_reports|_packet)?|" +
	"audit_adverse|audit_healthy|retain|healthcheck|recovery|gate|verify|manifest|publication) " +
	"reason=(?:TIMEOUT|CHILD_FAILED|ALREADY_EXISTS|IO_ERROR|UNSAFE_PATH|UNSAFE_BINARY|NO_SECCOMP|" +
	"COMPILED_GATE|CRASH|INTENT|TORN_COMMIT|RECOVERY|REPLAY|PREFLIGHT|PACKET_BYTES|PACKET|MORNING|" +
	"CRASH_TEMP_NONE|CRASH_TEMP_MULTI|DRIFT_FILL_COUNT|SESSION_DECODE|" +
	"PLAN|OFF_HOURS|KPI|KPI_EXIT|KPI_EXIT_EMPTY|KPI_EMPTY|KPI_STDERR|KPI_DECODE|KPI_SCHEMA|DRAG|TRIP|" +
	"DRAG_REPLAY|PLANNER_FAILED|PLAN_MISMATCH|PLANNER_MODIFIED_FIXTURES|MISSING_BUDGET_ACCEPTED|" +
	"UNEXPECTED_PREFLIGHT|UNEXPECTED_HEALTH|LOSS_MISMATCH|OWNER_FLOOR|UNITS|BALANCE|CONSERVATION|" +
	"PUBLISHED_BUDGET|CLAIM|PUBLICATION|SETTLEMENT_INPUTS|RELEASE|DRIFT_ID|LATCH|EARLY_LATCH|" +
	"SEQUENCE|ORDER_MARKERS|EVIDENCE|PROJECTION|DUPLICATE|CASH|FILL_LOG|INVALID_INPUT|" +
	"INVENTORY|EXC_VALUE_ERROR|EXC_KEY_ERROR|EXC_TYPE_ERROR|EXC_RUNTIME_ERROR|EXC_SUBPROCESS_ERROR|" +
	"EXC_ARITHMETIC_ERROR|EXC_LOOKUP_ERROR|EXC_HOLD|EXC_REFUSAL_OTHER|CHANGED_INPUT|CHANGED_EVIDENCE|CHECK_FAILED))\n$")

func TestAssemblyDiagnostic(t *testing.T) {
	const prefix = "Synthetic Stage 2 assembly refused\n"
	const valid = "stage=soak_adverse reason=CRASH\n"
	require(t, assemblyDiagnostic.MatchString(prefix+valid), "missing refusal code")
	for _, code := range []string{"KPI_EXIT_EMPTY", "KPI_EXIT", "KPI_EMPTY", "KPI_STDERR", "KPI_DECODE",
		"KPI_SCHEMA", "KPI", "PLAN", "OFF_HOURS", "DRAG", "TRIP", "PLANNER_FAILED", "PLAN_MISMATCH"} {
		require(t, assemblyDiagnostic.MatchString(prefix+"stage=soak_adverse reason="+code+"\n"), "missing code", code)
	}
	for _, track := range []string{"soak_adverse", "soak_healthy"} {
		for _, suffix := range []string{"", "_setup", "_sessions", "_reports", "_packet"} {
			for _, code := range []string{"INVENTORY", "EXC_VALUE_ERROR", "EXC_KEY_ERROR", "EXC_TYPE_ERROR",
				"EXC_RUNTIME_ERROR", "EXC_SUBPROCESS_ERROR", "EXC_ARITHMETIC_ERROR", "EXC_LOOKUP_ERROR",
				"EXC_HOLD", "EXC_REFUSAL_OTHER", "CHECK_FAILED",
				"CRASH_TEMP_NONE", "CRASH_TEMP_MULTI", "DRIFT_FILL_COUNT", "SESSION_DECODE"} {
				line := "stage=" + track + suffix + " reason=" + code
				match := assemblyDiagnostic.FindStringSubmatch(prefix + line + "\n")
				require(t, len(match) == 2 && match[1] == line, "missing fixed diagnostic", line)
			}
		}
	}
	for _, extra := range []string{valid + "extra\n", "stage=/tmp/example reason=CRASH\n",
		"stage=soak_adverse_sessions reason=CRASH_TEMP_NONE /tmp/private-canary\n",
		"stage=soak_adverse_sessions reason=CRASH_TEMP_UNKNOWN\n",
		"stage=soak_adverse_sessions reason=SESSION_DECODE\nchild stderr\n",
		"stage=soak_adverse_reports reason=EXC_VALUE_ERROR /tmp/example\n",
		"stage=soak_healthy_packet reason=EXC_HOLD\nchild stderr\n",
		"stage=soak_healthy_sessions reason=EXC_UNKNOWN\n",
		"stage=soak_adverse_unknown reason=INVENTORY\n",
		"stage=soak reason=UNRECOGNIZED\n", "stage=unknown reason=CRASH\n"} {
		require(t, !assemblyDiagnostic.MatchString(prefix+extra), "unexpected diagnostic accepted")
	}
}

func (r shadowReplay888) packet2(t *testing.T) {
	root := filepath.Join(r.dir, "packet")
	read := func(t *testing.T, name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(root, name)) // #nosec G304 -- fixed names in the disposable assembly
		check(t, err)
		return raw
	}
	const manifest = "packet2-manifest.json"
	// The assembler must create this fresh leaf itself. Never reuse a generation.
	raw := r.run(t, "", "stage2_assemble.py", "--diagnostic-reason", "--bin-dir", r.bin, "--out-dir", root)
	require(t, bytes.Equal(raw, read(t, manifest)), "published manifest differs")
	var seal struct {
		Revision string            `json:"git_rev"`
		Hashes   map[string]string `json:"sha256"`
		Packet   map[string]string `json:"packet2"`
	}
	check(t, json.Unmarshal(raw, &seal))
	require(t, len(seal.Revision) == 40 && seal.Packet["healthy"] == "PASS" && seal.Packet["adverse"] == "HOLD", "synthetic tracks")
	verify := func(t *testing.T, refusal string) []byte {
		t.Helper()
		return r.run(t, refusal, "verify_packet2_seal.py", "--bundle-dir", root)
	}
	digest := func(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
	first := verify(t, "")
	want := matrixJSON(t, map[string]any{
		"verified": true, "synthetic": true, "signoff": "UNSIGNED", "activation": false, "tier3_locked": true,
		"manifest_sha256": digest(raw), "git_rev": seal.Revision, "age_checked": false,
	})
	require(t, bytes.Equal(bytes.TrimSpace(first), want), "unsigned verification receipt")

	// Each control starts with the same clean generation. Keep changed lock
	// fields distinct from stale inventory pins by updating the outer digest.
	const markdown = "review/stage2-gate.md"
	const review = "review/stage2-gate.json"
	md, gate := read(t, markdown), read(t, review)
	require(t, seal.Hashes[markdown] == digest(md) && seal.Hashes[review] == digest(gate), "original inventory")
	refuse := func(name, file string, data, header []byte) {
		t.Run(name, func(t *testing.T) {
			if file != "" {
				original := read(t, file)
				require(t, !bytes.Equal(original, data), "unchanged evidence")
				matrixWrite(t, root, file, data)
				t.Cleanup(func() { matrixWrite(t, root, file, original) })
			} else {
				require(t, !bytes.Equal(raw, header), "unchanged manifest")
			}
			require(t, json.Valid(header), "invalid control syntax")
			matrixWrite(t, root, manifest, header)
			t.Cleanup(func() { matrixWrite(t, root, manifest, raw) })
			verify(t, "Unsigned Packet 2 verification refused")
		})
	}
	changed := bytes.Clone(md)
	changed[0] ^= 1
	refuse("byte", markdown, changed, raw)
	replace := func(data []byte, from, to string) []byte {
		t.Helper()
		require(t, bytes.Count(data, []byte(from)) == 1, "expected one fixture field")
		return bytes.Replace(data, []byte(from), []byte(to), 1)
	}
	refuse("digest", "", nil, replace(raw, digest(md), strings.Repeat("1", 64)))
	refuse("tier3", "", nil, replace(raw, `"tier3_locked":true`, `"tier3_locked":false`))
	refuse("activation", "", nil, replace(raw, `"activation":false`, `"activation":true`))
	refuse("sensitive-key", "", nil, replace(raw, `"confirmed_cycle":`, `"api_key":"","confirmed_cycle":`))
	var doc struct {
		Locks map[string]json.RawMessage `json:"locks"`
	}
	check(t, json.Unmarshal(gate, &doc))
	for _, field := range []string{"etf_cap", "crypto_cap", "reserve_cash", "breaker_usd", "owner_btc_floor", "drift_bps", "tier3_locked"} {
		key := `"` + field + `":`
		value := `"0.00"`
		switch field {
		case "drift_bps":
			value = "11"
		case "tier3_locked":
			value = "false"
		}
		modified := replace(gate, key+string(doc.Locks[field]), key+value)
		refuse(field, review, modified, replace(raw, digest(gate), digest(modified)))
	}
	require(t, bytes.Equal(first, verify(t, "")), "restored packet did not reproduce the clean receipt")
}
