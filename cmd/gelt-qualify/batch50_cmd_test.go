//go:build legacy_batches

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"gelt/internal/barbell500"
)

func TestBatch50CLI(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("/tmp", "gelt-trainval-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	args := []string{"-batch50-washout", "-etf-tape", "", "-coinbase-crypto-tape", "", "-alpaca-crypto-tape", ""}
	for k, name := range []string{"macro", "coinbase", "alpaca"} {
		tape := weeklyFixture(k != 0)
		raw, err := json.Marshal(tape)
		if err != nil {
			t.Fatal(err)
		}
		path := fmt.Sprintf("%s/%s-%x.json", dir, name, sha256.Sum256(raw))
		writeFixture(t, path, tape)
		args[2*k+2] = path
	}
	out := runManifest(t, 0, args...)
	var r barbell500.WashoutPlateauReport
	if err := json.Unmarshal(out, &r); err != nil || r.Schema != "gelt.batch50.washout-plateau.v1" || !r.Synthetic ||
		r.Status != "NOT_QUALIFIED" || r.Route != "ROUTE_SHADOW_ONLY" || !r.Locked || r.Holdout ||
		r.Crypto2022 != "UNAVAILABLE" || r.First != "2023-03-05" || r.Last != "2025-09-10" || r.Bars != 921 ||
		r.Width != 6 || len(r.Grid) != 7 || len(r.Rows) != 42 || r.CumulativeDSR != nil || r.Plateau || len(r.Pins) != 3 {
		t.Fatal("incomplete or unlocked report", err)
	}
	for i, row := range r.Rows {
		if row.Rule != r.Grid[i%7].ID || row.Stress != int64(i/7%3+1) || row.Venue != []string{"coinbase", "alpaca"}[i/21] ||
			!row.Agree || !row.DeltaAgree || row.Trades != 0 || row.DSR != nil || row.Underwater.Pearson != nil ||
			row.Underwater.Pass || row.Full.Pass || row.Full.Days != 921 || !row.Net.IsZero() {
			t.Fatal("unexpected synthetic score", i, row)
		}
	}
	var want bytes.Buffer
	if writeBatch50(&want, r, false) != nil || !bytes.Equal(want.Bytes(), out) {
		t.Fatal("unstable JSON")
	}
	md := runManifest(t, 0, append(slices.Clone(args), "-markdown")...)
	want.Reset()
	if writeBatch50(&want, r, true) != nil || !bytes.Equal(want.Bytes(), md) ||
		!bytes.Contains(md, []byte("Synthetic fixtures only")) || !bytes.Contains(md, []byte("Cumulative DSR is unknown")) ||
		!bytes.Contains(md, []byte("| alpaca | 3× | low25_drop_8_hold_5 |")) {
		t.Fatal("incomplete markdown")
	}
	for _, bad := range [][]string{
		args[:5], {"--batch50-washout=true"}, {"bad", batch50Flag, "bad", "bad"},
		append(slices.Clone(args), "-top", "4"), append(slices.Clone(args[:5]), "-etf-tape", args[6]),
		append(slices.Clone(args[:6]), args[4]), append(slices.Clone(args[:6]), "/tmp/HOLDOUT.json"),
		append(slices.Clone(args), "-batch49-crypto-deadband"),
	} {
		if !batch50Requested(bad) {
			t.Fatal("missed invocation", bad)
		}
		runManifest(t, 2, bad...)
	}
	for _, i := range []int{2, 4, 6} {
		tape := weeklyFixture(i != 2)
		for _, ts := range []int64{1757548800, 1757635200} {
			tape.Sessions[len(tape.Sessions)-1] = ts
			writeFixture(t, args[i], tape)
			runManifest(t, 2, args...)
		}
		tape = weeklyFixture(i != 2)
		for _, series := range tape.Bars {
			series[0][0] = "101"
			break
		}
		writeFixture(t, args[i], tape)
		runManifest(t, 2, args...)
		writeFixture(t, args[i], weeklyFixture(i != 2))
	}
}

func TestBatch50OmissionRendering(t *testing.T) {
	t.Parallel()
	const data = `{"cells":[{"rule":"btc_5","venue":"coinbase","stress":2,"trades":1,"net_pct":"1/3","worst_replay_net_pct":0,
	"leave_one_trade_out":[{"entry_utc":"2023-04-30","exit_utc":"2023-05-05","net_pnl_usd":"5/3","fixed_other_trades_net_pct":0,"replayed_net_pct":0}]}]}`
	var r barbell500.WashoutPlateauReport
	if err := json.Unmarshal([]byte(data), &r); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := writeBatch50(&out, r, true); err != nil || !bytes.Contains(out.Bytes(), []byte("| coinbase | 2× | 1 | 0.333333 | 0.000000 | 1 |")) ||
		!bytes.Contains(out.Bytes(), []byte("| 2023-04-30 | 2023-05-05 | 1.666667 | 0.000000 | 0.000000 |")) {
		t.Fatal(err, out.String())
	}
}
