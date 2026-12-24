//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

func forwardFrames734(last time.Time) []shadowfleet.CoinbaseFrame {
	var frames []shadowfleet.CoinbaseFrame
	for i := range 96 {
		at := last.Truncate(24*time.Hour).AddDate(0, 0, i-95)
		f := shadowfleet.CoinbaseFrame{At: at.AddDate(0, 0, 1)}
		for _, s := range []string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LINK/USD", "LTC/USD"} {
			v := 100
			if s == "BTC/USD" {
				v += i
			}
			p := fmt.Sprint(v)
			f.Bars = append(f.Bars, shadowfleet.CoinbaseBar{
				Bar:       shadowfleet.Bar{Symbol: s, T: at, O: p, H: p, L: p, C: p, V: "1"},
				Timeframe: "1d", Closed: true, Provenance: "coinbase-exchange received_at=" + f.At.Add(time.Minute).Format(time.RFC3339),
			})
		}
		frames = append(frames, f)
	}
	return frames
}

func TestBarbellForward734(t *testing.T) {
	bin := benchBinary704(t)
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	op := matrixOperator{ctx, bin}
	input, out := matrixDir(t), matrixDir(t)
	etf := matrixForward(t)
	for i := range etf.Bars["GLD"] {
		p := money.Int(int64(100 + i))
		etf.Bars["GLD"][i].Open, etf.Bars["GLD"][i].Close = p, p
	}
	frames := forwardFrames734(etf.AsOf)
	prefix := matrixForward(t)
	for s, rows := range etf.Bars {
		prefix.Bars[s] = rows[:124]
	}
	prefix.AsOf = frames[90].At
	etfData := matrixJSON(t, prefix)
	ep := matrixWrite(t, input, "macro.json", etfData)
	cp := matrixWrite(t, input, "daily.json", matrixJSON(t, frames[:4]))
	args := []string{"-op", "simulate-barbell-forward", "-crypto-tape", cp, "-etf-tape", ep, "-out", out, "-json"}
	fixed := filepath.Join(out, "barbell.forward.json")
	inv := filepath.Join(out, "barbell.invvol.forward.json")
	run := func(path string, extra ...string) []byte {
		t.Helper()
		stdout := op.run(t, append(args, extra...)...)
		data, err := os.ReadFile(filepath.Clean(path))
		check(t, err)
		info, err := os.Lstat(path)
		check(t, err)
		require(t, info.Mode() == 0600 && bytes.Equal(bytes.TrimSpace(stdout), data), "publication mismatch")
		checkMatrixLocks(t, data)
		return data
	}
	warm := run(fixed)
	require(t, bytes.Contains(warm, []byte(`"state":"warmup"`)) && bytes.Contains(warm, []byte(`"equity":"500.00"`)), string(warm))
	before, err := os.Lstat(fixed)
	check(t, err)
	cryptoData := matrixJSON(t, frames[:91])
	matrixWrite(t, input, "daily.json", cryptoData)
	active := run(fixed)
	after, err := os.Lstat(fixed)
	check(t, err)
	require(t, !os.SameFile(before, after), "updated receipt in place")
	for _, field := range []string{
		`"state":"active"`, `"mode":"fixed"`, `"strategy":"barbell500-volcap-lowvol"`,
		`"etf_cap":"225.00"`, `"crypto_cap":"225.00"`, `"etf_held":"GLD"`, `"crypto_held":"BTC/USD"`,
		fmt.Sprintf(`"crypto_tape_sha256":"%x"`, sha256.Sum256(cryptoData)),
		fmt.Sprintf(`"etf_tape_sha256":"%x"`, sha256.Sum256(etfData)),
	} {
		require(t, bytes.Contains(active, []byte(field)), field, string(active))
	}
	scaled := run(inv, "-invvol")
	require(t, bytes.Equal(scaled, run(inv, "-invvol")), "unstable invvol receipt")
	raw, err := os.ReadFile("../../testdata/wire_contracts.json")
	check(t, err)
	var vectors struct {
		Forward json.RawMessage `json:"barbell_forward"`
	}
	check(t, json.Unmarshal(raw, &vectors))
	require(t, bytes.Equal(scaled, vectors.Forward), "invvol wire drift", string(scaled))

	for _, bad := range [][]byte{[]byte("{"), matrixJSON(t, append(frames[:50:50], frames[51:91]...))} {
		matrixWrite(t, input, "daily.json", bad)
		cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- local binary with private test fixtures
		cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2"}
		err := cmd.Run()
		require(t, err != nil && ctx.Err() == nil, "invalid tape accepted")
		got, err := os.ReadFile(filepath.Clean(fixed))
		check(t, err)
		require(t, bytes.Equal(got, active), "bad input changed prior receipt")
	}
	// Both sleeves gap down 40% from the previous open, then flatten
	// on their next executable open. Neither recovers on a longer prefix.
	for i := 91; i < 96; i++ {
		b := &frames[i].Bars[0]
		b.O, b.H, b.L, b.C = "114", "114", "114", "114"
	}
	for i := 124; i < 126; i++ {
		etf.Bars["GLD"][i].Open = money.MustParse("133.8")
	}
	matrixWrite(t, input, "macro.json", matrixJSON(t, etf))
	matrixWrite(t, input, "daily.json", matrixJSON(t, frames))
	halted := run(fixed)
	for _, data := range [][]byte{halted, run(inv, "-invvol")} {
		for _, field := range []string{`"state":"breaker_halted"`, `"breaker_trips":1`, `"etf_held":""`, `"crypto_held":""`, `"reserve_cash":"50.00"`, `"bars_processed":96`} {
			require(t, bytes.Contains(data, []byte(field)), field, string(data))
		}
	}
	// Replaying the shorter pre-crash prefix must not clear a recorded trip.
	matrixWrite(t, input, "daily.json", cryptoData)
	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- local binary with private synthetic inputs
	cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2"}
	require(t, cmd.Run() != nil && ctx.Err() == nil, "accepted rollback")
	got, err := os.ReadFile(filepath.Clean(fixed))
	check(t, err)
	require(t, bytes.Equal(got, halted), "overwrote halted receipt")
	files, err := os.ReadDir(out)
	check(t, err)
	require(t, len(files) == 2 && time.Since(start) < 5*time.Second, "residue or timeout", files, time.Since(start))
	// A deeper gap leaves BTC below the sale minimum. Start each mode
	// from a separate active publication and require a visible halted mark.
	dustDir := matrixDir(t)
	dustArgs := []string{"-op", "simulate-barbell-forward", "-crypto-tape", cp, "-etf-tape", ep, "-out", dustDir, "-json"}
	for _, mode := range [][]string{nil, {"-invvol"}} {
		data := op.run(t, append(dustArgs, mode...)...)
		require(t, bytes.Contains(data, []byte(`"state":"active"`)), string(data))
	}
	for i := 91; i < 96; i++ {
		b := &frames[i].Bars[0]
		b.O, b.H, b.L, b.C = "1", "1", "1", "1"
	}
	matrixWrite(t, input, "daily.json", matrixJSON(t, frames))
	for name, mode := range map[string][]string{"barbell.forward.json": nil, "barbell.invvol.forward.json": {"-invvol"}} {
		data := op.run(t, append(dustArgs, mode...)...)
		saved, err := os.ReadFile(filepath.Clean(filepath.Join(dustDir, name)))
		check(t, err)
		require(t, bytes.Equal(bytes.TrimSpace(data), saved) && bytes.Contains(saved, []byte(`"state":"breaker_halted"`)) &&
			bytes.Contains(saved, []byte(`"crypto_held":"BTC/USD"`)) && bytes.Contains(saved, []byte(`"etf_held":""`)), string(saved))
	}
	require(t, time.Since(start) < 5*time.Second, "compiled fixture timeout")
	t.Logf("compiled forward fixtures %s", time.Since(start))
}
