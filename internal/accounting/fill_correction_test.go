package accounting

import (
	"errors"
	"reflect"
	"testing"

	"gelt/internal/money"
)

func correctionFixture(events ...FillEvent) FillCorrectionFixture {
	return FillCorrectionFixture{Synthetic: true, Tier3Locked: true, Events: events}
}

func TestFillCorrectionReplacement(t *testing.T) {
	a := FillEvent{Kind: "fill", ID: "A", Qty: money.Int(1), Price: money.Int(100)}
	b := FillEvent{Kind: "fill", ID: "B", Qty: money.MustParse("1.25"), Price: money.Int(100)}
	c := FillEvent{Kind: "correction", ID: "C", Replaces: "B", Qty: money.Int(1), Price: money.Int(101)}
	for _, f := range []FillCorrectionFixture{correctionFixture(a, b, c), correctionFixture(a, b, c, c)} {
		got, err := ReconcileFillCorrections(f)
		if err != nil || got.Status != "PASS" || !got.Synthetic || !got.Tier3Locked ||
			got.TotalQty != money.Int(2) || got.TotalUSD != money.Int(201) || len(got.Fills) != 2 ||
			got.Fills[0].ID != "A" || got.Fills[1].ID != "C" || got.Fills[1].OriginalID != "B" {
			t.Fatal(got, err)
		}
	}
}

func TestFillCorrectionPreservesPostingAcrossChain(t *testing.T) {
	d := money.MustParse
	a := FillEvent{Kind: "fill", ID: "A", Qty: d("1.25"), Price: d("100"), SettledQty: d("0.5")}
	b := FillEvent{Kind: "fill", ID: "B", Qty: d("0.1"), Price: d("0.000000000000000001")}
	c := FillEvent{Kind: "correction", ID: "C", Replaces: "A", Qty: d("1"), Price: d("101")}
	next := FillEvent{Kind: "correction", ID: "D", Replaces: "C", Qty: d("0.75"), Price: d("102.12")}
	got, err := ReconcileFillCorrections(correctionFixture(a, c, b, next, c, next))
	want := CorrectedFill{
		OriginalID: "A", ID: "D", Qty: d("0.75"), Price: d("102.12"),
		SettledQty: d("0.5"), SettledUSD: d("50"), PendingQty: d("0.25"), PendingUSD: d("26.59"),
	}
	if err != nil || len(got.Fills) != 2 || got.Fills[0] != want || got.Fills[1].ID != "B" ||
		got.TotalQty != d("0.85") || got.TotalUSD != d("76.5900000000000000001") {
		t.Fatal(got, err)
	}
}

func TestFillCorrectionHoldDiscardsPrefix(t *testing.T) {
	d := money.MustParse
	a := FillEvent{Kind: "fill", ID: "A", Qty: d("1.25"), Price: d("100"), SettledQty: d("0.5")}
	b := FillEvent{Kind: "fill", ID: "B", Qty: d("1"), Price: d("100")}
	c := FillEvent{Kind: "correction", ID: "C", Replaces: "A", Qty: d("1"), Price: d("101")}
	conflict, reused, retargeted, missing, unknown := c, c, c, c, c
	conflict.ID, conflict.Price = "D", d("102")
	reused.Qty, retargeted.Replaces = d("2"), "B"
	missing.Replaces, unknown.Replaces = "", "other"
	underQty, underCash, repost := c, c, c
	underQty.Qty, underQty.Price = d("0.49"), d("200")
	underCash.Price, repost.SettledQty = d("49.99"), d("0.5")
	huge := FillEvent{Kind: "fill", ID: "big", Qty: d("1e308"), Price: d("1")}
	otherHuge, overflow := huge, huge
	otherHuge.ID, overflow.Price = "bigger", d("2")
	for name, f := range map[string]FillCorrectionFixture{
		"empty":                   correctionFixture(),
		"unlocked":                {Synthetic: true, Events: []FillEvent{a}},
		"not synthetic":           {Tier3Locked: true, Events: []FillEvent{a}},
		"duplicate fill":          correctionFixture(a, c, a),
		"conflicting replacement": correctionFixture(a, c, conflict),
		"changed qty same ID":     correctionFixture(a, c, reused),
		"changed target same ID":  correctionFixture(a, b, c, retargeted),
		"missing":                 correctionFixture(a, missing),
		"unknown":                 correctionFixture(a, unknown),
		"forward reference":       correctionFixture(b, c, a),
		"reverse settled shares":  correctionFixture(a, underQty),
		"reverse settled cash":    correctionFixture(a, underCash),
		"repost":                  correctionFixture(a, repost),
		"gross overflow":          correctionFixture(overflow, c),
		"total overflow":          correctionFixture(huge, otherHuge),
	} {
		got, err := ReconcileFillCorrections(f)
		if !errors.Is(err, ErrFillCorrectionHold) || !reflect.DeepEqual(got, FillCorrectionReport{}) {
			t.Fatal(name, got, err)
		}
	}
}
