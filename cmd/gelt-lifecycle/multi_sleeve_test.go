package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"gelt/internal/router"
)

func TestMultiSleeveCommand(t *testing.T) {
	var first, again bytes.Buffer
	for _, out := range []*bytes.Buffer{&first, &again} {
		if n, err := execute([]string{"-verify-multi-sleeve"}, out); err != nil || n != 0 {
			t.Fatal(n, err)
		}
	}
	var r router.IsolationReport
	if !bytes.Equal(first.Bytes(), again.Bytes()) || json.Unmarshal(first.Bytes(), &r) != nil ||
		r.Schema != "gelt.synthetic.isolation.v1" || !r.Tier3Locked || r.OwnerBTCFloor.String() != "0.000207247" ||
		r.ReserveUSD.String() != "50" || r.HaltUSD.String() != "425" || r.Sequences < 100 || r.Isolated < 100 ||
		r.BreakerTrips == 0 || r.AttributionOnly != 4 || r.LiveRefusals != 2 || strings.Contains(first.String(), "live_allocated") {
		t.Fatal(first.String(), again.String())
	}
}

func TestMultiSleeveStandalone(t *testing.T) {
	const verify = "-verify-multi-sleeve"
	for _, args := range [][]string{
		{verify, "-digest"}, {"-route-plan", verify}, {verify, "-policy", "unused"},
		{verify, "-state", "unused"}, {verify, "extra"}, {verify, verify + "=false"}, {verify + "=private-value"},
	} {
		var out bytes.Buffer
		if _, err := execute(args, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatal(args, err, out.String())
		}
	}
	reader, writer := io.Pipe()
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := execute([]string{verify}, writer); err == nil {
		t.Fatal("ignored output failure")
	}
}
