//go:build linux

package shadowfleet_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"

	"gelt/internal/execsim"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
	"gelt/pkg/risk"
)

func edgeBars() []shadowfleet.Bar {
	var bars []shadowfleet.Bar
	for i, price := range []int{100, 101, 102, 103, 104, 103, 102, 101} {
		for _, symbol := range []string{"BTC/USD", "ETH/USD"} {
			p := strconv.Itoa(price)
			if symbol == "BTC/USD" {
				p = strconv.Itoa(price * 100)
			}
			bars = append(bars, shadowfleet.Bar{Symbol: symbol, T: time.Date(2025, 1, i+1, 0, 0, 0, 0, time.UTC), O: p, H: p, L: p, C: p, V: "500"})
		}
	}
	return bars
}

func edgeReplay(t *testing.T, bars []shadowfleet.Bar) shadowfleet.Options {
	t.Helper()
	o := shadowfleet.Options{Mode: "replay", Manifests: "../../test/shadow_e2e/testdata/manifests", Dir: t.TempDir(), Tape: filepath.Join(t.TempDir(), "bars.json")}
	data, err := json.Marshal(bars)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(o.Tape, data, 0600); err != nil {
		t.Fatal(err)
	}
	return o
}

func edgeRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestEdgeFleetLock(t *testing.T) {
	o := edgeReplay(t, edgeBars()[:2])
	holder, err := os.Open(filepath.Clean(o.Dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	if err = syscall.Flock(int(holder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := shadowfleet.Run(t.Context(), o)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			t.Fatalf("expected contention, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("replay blocked waiting for the lease")
	}
	if files, err := os.ReadDir(o.Dir); err != nil || len(files) != 0 {
		t.Fatal("contending replay wrote state")
	}
	if err = holder.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = shadowfleet.Run(t.Context(), o); err != nil {
		t.Fatal(err)
	}
}

func TestEdgeReplayOrdering(t *testing.T) {
	bars := edgeBars()[:6]
	ordered := edgeReplay(t, bars)
	if _, err := shadowfleet.Run(t.Context(), ordered); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(bars)
	shuffled := edgeReplay(t, append(bars, bars[0]))
	states, err := shadowfleet.Run(t.Context(), shuffled)
	if err != nil || len(states) != 2 {
		t.Fatalf("replay: %v", err)
	}
	for _, s := range states {
		name := s.ID + ".jsonl"
		got := edgeRead(t, filepath.Join(shuffled.Dir, name))
		if s.Bars != 3 || s.Freshness != "current" || !bytes.Equal(got, edgeRead(t, filepath.Join(ordered.Dir, name))) {
			t.Fatal("reordered tape or duplicate changed journal")
		}
	}
	conflict := bars[0]
	conflict.V = "501"
	bad := edgeReplay(t, append(bars, conflict))
	if _, err := shadowfleet.Run(t.Context(), bad); err == nil || err.Error() != "conflicting duplicate" {
		t.Fatalf("expected duplicate refusal: %v", err)
	}
	if files, err := os.ReadDir(bad.Dir); err != nil || len(files) != 0 {
		t.Fatal("conflicting tape wrote state")
	}
}

func TestEdgeCorruptCommittedRecord(t *testing.T) {
	o := edgeReplay(t, edgeBars()[:6])
	if _, err := shadowfleet.Run(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(o.Dir, "btc-short-window.jsonl")
	lines := bytes.Split(edgeRead(t, path), []byte("\n"))
	if len(lines) != 4 {
		t.Fatal("expected three records")
	}
	// A complete damaged line must not be discarded as an interrupted tail.
	lines[1] = []byte("invalid fixture record")
	damaged := bytes.Join(lines, []byte("\n"))
	if err := os.WriteFile(path, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	states, err := shadowfleet.Run(t.Context(), o)
	if err != nil || len(states) != 2 {
		t.Fatalf("expected isolated halt: %v", err)
	}
	for _, s := range states {
		if s.ID == "btc-short-window" {
			if s.Freshness != "halted" || s.Bars != 1 {
				t.Fatal("trusted snapshot beyond damaged journal")
			}
		} else if s.Freshness != "current" || s.Bars != 3 {
			t.Fatal("healthy peer did not recover")
		}
	}
	if !bytes.Equal(edgeRead(t, path), damaged) {
		t.Fatal("rewrote damaged journal")
	}
}

func TestEdgeOwnerFloorAfterExit(t *testing.T) {
	// Only wiring adds the separate owner lot to the governor's marks.
	o := edgeReplay(t, edgeBars())
	result, err := wiring.Replay(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.States) != 2 {
		t.Fatal("expected two books")
	}
	var cash money.Decimal
	for _, s := range result.States {
		p := s.Legs[0]
		if p.Qty.Sign() != 0 || p.Turnover.Sign() <= 0 || p.Basis.Sign() != 0 || p.Cash.Cmp(new(big.Rat).Add(p.Initial, p.Realized)) != 0 {
			t.Fatalf("%s did not complete a conserved round trip", s.ID)
		}
		balance, err := execsim.Parse(p.Cash.RatString())
		if err != nil {
			t.Fatal(err)
		}
		cash = cash.Add(balance)
	}
	raw := edgeRead(t, filepath.Join(o.Dir, "spine", "diagnostics.jsonl"))
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	var last struct {
		At     time.Time
		Stress []risk.GovernorStress
	}
	// Fill reports precede the closing stress report on trading days.
	if err := json.Unmarshal(lines[len(lines)-1], &last); err != nil {
		t.Fatal(err)
	}
	if !last.At.Equal(result.States[0].Last.Add(24*time.Hour-time.Nanosecond)) || len(last.Stress) != 3 {
		t.Fatal("missing closing stress marks")
	}
	// Both virtual books are flat. Only the protected BTC lot remains
	// exposed to each shock at the final BTC close of $10,100.
	ownerValue := money.MustParse("0.000207247").Mul(money.Int(10100))
	for i, stress := range last.Stress {
		shock := money.Int(-2000 * int64(i+1))
		want := ownerValue.Mul(money.Int(10000).Add(shock)).Quo(money.Int(10000))
		if stress.ShockBPS != shock || stress.StressedEquity.Sub(cash) != want {
			t.Fatalf("owner BTC floor changed after exit at %s bps", shock)
		}
	}
}
