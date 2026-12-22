package rules

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"
)

func TestAdversarialRuleSignals(t *testing.T) {
	for _, tc := range []struct {
		version, packet string
		compile         func([]byte) error
	}{
		// Disable the v4 stop so its RSI-only restriction cannot mask a bad vote.
		{"v4", strings.Replace(rsiPacket, `"stop_bp":3500`, `"stop_bp":0`, 1), func(raw []byte) error { _, err := CompileV4(raw); return err }},
		{"v5", hourlyV5, func(raw []byte) error { _, err := CompileV5(raw); return err }},
	} {
		t.Run(tc.version, func(t *testing.T) {
			prefix, _, ok := strings.Cut(tc.packet, `"signals":`)
			if !ok {
				t.Fatal("missing fixture signals")
			}
			packet := func(signals string) []byte { return []byte(prefix + `"signals":` + signals + "}") }
			const vote = `{"kind":"sma_cross","n":3,"m":8}`
			if err := tc.compile(packet("[" + vote + "]")); err != nil {
				t.Fatal(err)
			}
			for _, bad := range []struct{ name, signals string }{
				{"object", vote}, {"empty", "[]"}, {"nested", "[[" + vote + "]]"},
				{"missing_kind", `[{"n":3,"m":8}]`},
				{"unknown_kind", `[{"kind":"unknown","n":3,"m":8}]`},
				{"missing_operand", `[{"kind":"sma_cross","n":3}]`},
				{"duplicate_vote", "[" + vote + "," + vote + "]"},
				{"invalid_second", "[" + vote + `,{"kind":"unknown","n":4,"m":9}]`},
				{"nan", `[{"kind":"sma_cross","n":NaN,"m":8}]`},
				{"positive_infinity", `[{"kind":"sma_cross","n":Infinity,"m":8}]`},
				{"negative_infinity", `[{"kind":"sma_cross","n":-Infinity,"m":8}]`},
				{"overflow", `[{"kind":"sma_cross","n":1e999,"m":8}]`},
			} {
				t.Run(bad.name, func(t *testing.T) {
					if tc.compile(packet(bad.signals)) == nil {
						t.Fatal("accepted invalid signal tree")
					}
				})
			}
		})
	}
}

// The compiled rules have private state. Hash their observable steps instead
// of marshaling the opaque compiled values, which would both encode as {}.
func TestAdversarialRuleRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		version, packet string
		replay          func(*testing.T, []byte) any
	}{
		{"v4", rsiPacket, func(t *testing.T, raw []byte) any {
			r, err := CompileV4(raw)
			if err != nil {
				t.Fatal(err)
			}
			steps, err := r.Replay(testTape(19), 16, 5, nil)
			if err != nil || len(steps) != 3 || steps[0].Weight.Sign() <= 0 {
				t.Fatal(steps, err)
			}
			return steps
		}},
		{"v5", hourlyV5, func(t *testing.T, raw []byte) any {
			r, err := CompileV5(raw)
			if err != nil {
				t.Fatal(err)
			}
			bars, now := hourTapeV5()
			steps, err := r.Replay(bars, 16, 5, nil, now)
			if err != nil || len(steps) != len(bars)-16 {
				t.Fatal(len(steps), err)
			}
			return steps
		}},
	} {
		t.Run(tc.version, func(t *testing.T) {
			raw := []byte(tc.packet)
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			round, err := json.Marshal(fields)
			if err != nil || bytes.Equal(raw, round) {
				t.Fatal("expected reordered packet", err)
			}
			digest := func(packet []byte) [32]byte {
				data, err := json.Marshal(tc.replay(t, packet))
				if err != nil {
					t.Fatal(err)
				}
				return sha256.Sum256(data)
			}
			a, b := digest(raw), digest(round)
			if a != b {
				t.Fatalf("replay changed: %x vs %x", a, b)
			}
			t.Logf("steps SHA-256 %x", a)
		})
	}
}
