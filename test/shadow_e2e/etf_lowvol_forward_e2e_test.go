//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

func lowVolFixture718(t *testing.T) []byte {
	t.Helper()
	asOf := time.Date(2025, 7, 8, 20, 0, 0, 0, time.UTC)
	dates, err := etfshadow.Sessions(asOf)
	check(t, err)
	require(t, len(dates) == 127, "synthetic schedule changed")
	v := etfshadow.Tape{Calendar: etfshadow.Calendar, AsOf: asOf, Tier3Locked: true, Route: etfshadow.Route, Bars: map[string][]etfshadow.Bar{}}
	for _, s := range etfshadow.Symbols() {
		for _, at := range dates {
			v.Bars[s] = append(v.Bars[s], etfshadow.Bar{At: at, Open: money.Int(103), Close: money.Int(100)})
		}
	}
	// QQQ wins legacy momentum, but GLD wins the variance-adjusted
	// comparison. A second GLD signal should leave those shares intact.
	v.Bars["GLD"][120].Close = money.Int(110)
	v.Bars["QQQ"][119].Close = money.Int(80)
	v.Bars["QQQ"][120].Close = money.Int(120)
	v.Bars["GLD"][125].Close = money.Int(112)
	v.Bars["GLD"][126].Close = money.Int(119)
	v.Bars["SPY"][120].Close = money.Int(900)
	return matrixJSON(t, v)
}

func TestETFLowVolForwardCLI(t *testing.T) {
	t.Setenv("GOTMPDIR", "/tmp")
	bin := benchBinary704(t)
	raw := lowVolFixture718(t)
	path := matrixWrite(t, matrixDir(t), "synthetic.json", raw)
	dir := matrixDir(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	op := matrixOperator{ctx: ctx, bin: bin}
	args := []string{"-op", "simulate-etf-shadow", "-tape", path, "-out", dir}
	// Recorded with the unmodified parent CLI on the synthetic tape above.
	const primary = "fd62ff07b4ebe0cdca057b800b00b07b075ee771cda8d4cda9e10c0b92e7539d"
	const companion = "8ae25e561773ef36e1774892d94574bb19b9094379269c5f467fe505e7cc6598"
	read := func(name, pin string) []byte {
		t.Helper()
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		check(t, err)
		require(t, info.Mode() == 0600, info.Mode())
		data, err := os.ReadFile(path) // #nosec G304 -- fixed names under private synthetic directory
		check(t, err)
		require(t, fmt.Sprintf("%x", sha256.Sum256(data)) == pin, "ledger digest", name)
		return data
	}
	count := func(n int) {
		t.Helper()
		files, err := os.ReadDir(dir)
		check(t, err)
		require(t, len(files) == n, "output directory", files)
	}
	legacy := op.run(t, args...)
	require(t, string(legacy) == fmt.Sprintf("{\"sha256\":%q}\n", primary), "default receipt")
	count(1)
	before := read("etf.forward.json", primary)
	paired := append(args, "-lowvol")
	receipt := op.run(t, paired...)
	require(t, string(receipt) == fmt.Sprintf("{\"sha256\":%q,\"lowvol_sha256\":%q}\n", primary, companion), "paired receipt")
	count(2)
	require(t, bytes.Equal(before, read("etf.forward.json", primary)), "legacy bytes")
	data := read("etf.lowvol.forward.json", companion)
	var doc struct {
		Schema, Strategy, Status, Calendar, Route string
		Locked                                    bool   `json:"tier3_locked"`
		Digest                                    string `json:"tape_sha256"`
		AsOf                                      string `json:"as_of"`
		Books                                     []struct {
			Sleeve, Equity money.Decimal
			BPS            int64
			Held, Target   string
			Latest         etfshadow.Decision `json:"latest_decision"`
		}
	}
	check(t, json.Unmarshal(data, &doc))
	require(t, doc.Schema == "gelt.etf.lowvol.forward.v1" && doc.Strategy == "macro6_lowvol_60" && doc.Status == "NOT_QUALIFIED" &&
		doc.Locked && doc.Route == "ROUTE_SHADOW_ONLY" && doc.Calendar == etfshadow.Calendar && doc.AsOf == "2025-07-08T20:00:00Z" &&
		doc.Digest == fmt.Sprintf("%x", sha256.Sum256(raw)) && len(doc.Books) == 6, "companion identity")
	for i, b := range doc.Books {
		cap, bps := money.Int(int64(225*(1+i/3))), int64(5*(1+i%3))
		shares := cap.Quo(money.Int(103).Mul(money.Int(1).Add(money.Int(bps).Quo(money.Int(10000)))))
		require(t, b.Sleeve == cap && b.BPS == bps && b.Held == "GLD" && b.Target == "GLD" && b.Latest.Shares == shares &&
			b.Latest.Fees.IsZero() && b.Equity == shares.Mul(money.Int(119)), "retained winner", i)
	}
	require(t, bytes.Equal(receipt, op.run(t, paired...)), "repeat receipt")
	require(t, bytes.Equal(legacy, op.run(t, args...)), "default after opt-in")
	count(2)
	require(t, bytes.Equal(data, read("etf.lowvol.forward.json", companion)) && bytes.Equal(before, read("etf.forward.json", primary)), "repeat changed outputs")
	check(t, ctx.Err())
}
