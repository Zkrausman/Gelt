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

	"gelt/internal/etfshadow"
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

// July 3 is an early close. July 4 is an exchange holiday but has a full
// crypto bucket. Use the very same later input for both closure cases.
func TestBarbellForwardHistory736(t *testing.T) {
	bin := benchBinary704(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	op := matrixOperator{ctx, bin}
	input := matrixDir(t)
	holiday := time.Date(2025, 7, 4, 0, 0, 0, 0, time.UTC)
	frames := forwardFrames734(holiday)[5:]
	require(t, len(frames) == 91 && frames[89].At.Equal(holiday), "unexpected crypto calendar")
	day90, day91 := matrixJSON(t, frames[:90]), matrixJSON(t, frames)
	macro := func(n int) []byte {
		t.Helper()
		tape := matrixForward(t)
		tape.AsOf = holiday
		for s, rows := range tape.Bars {
			rows = rows[:125]
			require(t, rows[124].At.Truncate(24*time.Hour).Equal(holiday.AddDate(0, 0, -1)), "expected July 3 close")
			if s == "GLD" {
				for i := range rows {
					p := money.Int(int64(100 + i))
					rows[i].Open, rows[i].Close = p, p
				}
			}
			tape.Bars[s] = rows[len(rows)-n:]
		}
		return matrixJSON(t, tape)
	}
	full, short, long := macro(90), macro(60), macro(125)
	args := func(t *testing.T, out string, etf, crypto []byte) []string {
		t.Helper()
		cp := matrixWrite(t, input, "daily.json", crypto)
		ep := matrixWrite(t, input, "macro.json", etf)
		return []string{"-op", "simulate-barbell-forward", "-crypto-tape", cp, "-etf-tape", ep, "-out", out, "-json"}
	}
	read := func(t *testing.T, dir string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "barbell.forward.json")))
		check(t, err)
		return data
	}
	publish := func(t *testing.T, dir string, etf, crypto []byte) []byte {
		t.Helper()
		raw := bytes.TrimSpace(op.run(t, args(t, dir, etf, crypto)...))
		require(t, bytes.Equal(raw, read(t, dir)), "stdout differs from receipt")
		checkMatrixLocks(t, raw)
		var receipt struct {
			State       string    `json:"state"`
			Status      string    `json:"status"`
			AsOf        time.Time `json:"as_of"`
			Bars        int       `json:"bars_processed"`
			ETF         int       `json:"etf_bars_processed"`
			CryptoStart time.Time `json:"crypto_first_date"`
			ETFStart    time.Time `json:"etf_first_date"`
		}
		check(t, json.Unmarshal(raw, &receipt))
		require(t, receipt.State == "active" && receipt.Status == "NOT_QUALIFIED", string(raw))
		var daily []shadowfleet.CoinbaseFrame
		check(t, json.Unmarshal(crypto, &daily))
		require(t, receipt.Bars == len(daily) && receipt.CryptoStart.Location() == time.UTC && receipt.CryptoStart.Equal(daily[0].Bars[0].T) &&
			receipt.AsOf.Equal(daily[len(daily)-1].At), "wrong crypto interval", string(raw))
		var macroTape etfshadow.Tape
		check(t, json.Unmarshal(etf, &macroTape))
		sessions := macroTape.Bars["SPY"]
		require(t, len(sessions) > 0 && receipt.ETF == len(sessions) &&
			receipt.ETFStart.Location() == time.UTC && receipt.ETFStart.Equal(sessions[0].At.Truncate(24*time.Hour)), "wrong ETF interval", string(raw))
		return raw
	}
	mutCrypto := bytes.Replace(day90, []byte(`"V":"1"`), []byte(`"V":"2"`), 1)
	mutETF := bytes.Replace(full, []byte(`"o":103`), []byte(`"o":104`), 1)
	for _, tc := range []struct {
		name                 string
		initial, etf, crypto []byte
	}{
		{"last 60 ETF sessions", full, short, day90},
		{"GLD and BTC to last 60", long, short, day90},
		{"holiday with last 60 ETF sessions", full, short, day91},
		{"holiday with rolling crypto window", full, full, matrixJSON(t, frames[1:])},
		{"same day crypto revision", full, full, mutCrypto},
		{"same day ETF revision", full, mutETF, day90},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := matrixDir(t)
			before := publish(t, out, tc.initial, day90)
			require(t, bytes.Contains(before, []byte(`"bars_processed":90`)) &&
				bytes.Contains(before, []byte(`"crypto_held":"BTC/USD"`)), string(before))
			if bytes.Equal(tc.initial, long) {
				require(t, bytes.Contains(before, []byte(`"etf_held":"GLD"`)), string(before))
			}
			// Prove the proposed replacement is a valid active receipt on its
			// own, so a parser or warmup rejection cannot satisfy the test.
			candidate := publish(t, matrixDir(t), tc.etf, tc.crypto)
			require(t, !bytes.Equal(candidate, before), "ineffective input change")
			cmd := exec.CommandContext(ctx, bin, args(t, out, tc.etf, tc.crypto)...) // #nosec G204 -- local binary with private synthetic inputs
			cmd.Env = []string{"TZ=UTC", "GOMAXPROCS=2"}
			stdout, err := cmd.Output()
			require(t, err != nil && ctx.Err() == nil && cmd.ProcessState != nil &&
				cmd.ProcessState.ExitCode() > 0 && len(stdout) == 0, "overwrite was not refused", err, string(stdout))
			require(t, bytes.Equal(before, read(t, out)), "refusal changed receipt")
			files, err := os.ReadDir(out)
			check(t, err)
			require(t, len(files) == 1, "staging residue", files)
		})
	}
	out := matrixDir(t)
	before := publish(t, out, full, day90)
	require(t, bytes.Equal(before, publish(t, out, full, day90)), "identical replay changed receipt")
	after := publish(t, out, full, day91)
	for _, field := range []string{
		`"bars_processed":91`, `"as_of":"2025-07-05T00:00:00Z"`,
		fmt.Sprintf(`"crypto_tape_sha256":"%x"`, sha256.Sum256(day91)),
		fmt.Sprintf(`"etf_tape_sha256":"%x"`, sha256.Sum256(full)),
	} {
		require(t, bytes.Contains(after, []byte(field)), field, string(after))
	}
}
