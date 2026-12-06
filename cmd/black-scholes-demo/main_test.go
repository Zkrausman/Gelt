package main

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

// Reference values are independently calculated offline with Python decimal
// at precision 65, Gaussian integral power series (150 terms), and centered
// finite differences with h=1e-12 for the five sensitivities. See the spec.
func TestFictionalReferenceValues(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   modelInput
		want modelResult
	}{
		{"call", modelInput{"call", 100, 100, 1, .05, 0, .2}, modelResult{10.45058357218556678, .63683065117561907, .01876201734584689, 37.52403469169378784, -6.41402754643819580, 53.23248154537634034, true}},
		{"put with yield", modelInput{"put", 80, 95, .75, .03, .02, .25}, modelResult{16.46105672891539585, -.73137443205858781, .01835907227857300, 22.03088673428759461, -2.59288320820026698, -56.22825847020181558, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := evaluate(tc.in)
			if err != nil || !got.greeksAvailable {
				t.Fatalf("evaluate: %+v %v", got, err)
			}
			for i, pair := range [][2]float64{{got.price, tc.want.price}, {got.delta, tc.want.delta}, {got.gamma, tc.want.gamma}, {got.vega, tc.want.vega}, {got.theta, tc.want.theta}, {got.rho, tc.want.rho}} {
				if math.Abs(pair[0]-pair[1]) > 1e-10 {
					t.Errorf("field %d = %.17g; want %.17g", i, pair[0], pair[1])
				}
			}
			iv, err := invertFictionalPrice(tc.in, tc.want.price)
			if err != nil || math.Abs(iv-tc.in.volatility) > 1e-8 {
				t.Fatalf("fixed-reference IV %.17g, %v", iv, err)
			}
		})
	}
}

func TestEuropeanModelBoundary(t *testing.T) {
	for _, tc := range []struct {
		kind       string
		spot, want float64
	}{{"call", 110, 10}, {"call", 90, 0}, {"call", 100, 0}, {"put", 90, 10}, {"put", 110, 0}, {"put", 100, 0}} {
		in := modelInput{tc.kind, tc.spot, 100, 0, .05, .02, .2}
		got, err := evaluate(in)
		if err != nil || got != (modelResult{price: tc.want}) {
			t.Fatalf("expiry %s %g: %+v, %v", tc.kind, tc.spot, got, err)
		}
		if _, err := invertFictionalPrice(in, tc.want); err == nil {
			t.Fatal("IV at expiry accepted")
		}
	}
	near := modelInput{"call", 100, 100, 1e-6, .05, .02, .2}
	got, err := evaluate(near)
	if err != nil || !got.greeksAvailable || got.price <= 0 || !finite(got.gamma) {
		t.Fatalf("near-expiry: %+v %v", got, err)
	}
}

func TestFictionalInputAndIVRejection(t *testing.T) {
	base := modelInput{"call", 100, 100, 1, .05, 0, .2}
	for _, mutate := range []func(*modelInput){
		func(i *modelInput) { i.kind = "american" }, func(i *modelInput) { i.spot = 0 }, func(i *modelInput) { i.strike = -1 }, func(i *modelInput) { i.spot = math.NaN() }, func(i *modelInput) { i.rate = math.Inf(1) }, func(i *modelInput) { i.years = -1 }, func(i *modelInput) { i.years = 1e-9 }, func(i *modelInput) { i.years = 11 }, func(i *modelInput) { i.yield = -.01 }, func(i *modelInput) { i.yield = 1.1 }, func(i *modelInput) { i.volatility = 0 }, func(i *modelInput) { i.volatility = 1.1 }, func(i *modelInput) { i.strike = 1e7 },
	} {
		in := base
		mutate(&in)
		if result, err := evaluate(in); err == nil || result != (modelResult{}) {
			t.Fatalf("invalid input accepted: %+v", in)
		}
	}
	lo, hi := base, base
	lo.volatility = minDemoVol
	hi.volatility = maxDemoVol
	low, err := evaluate(lo)
	if err != nil {
		t.Fatal(err)
	}
	high, err := evaluate(hi)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []float64{0, -1, math.NaN(), math.Inf(1), low.price, high.price, high.price + 1} {
		if got, err := invertFictionalPrice(base, target); err == nil || got != 0 {
			t.Fatalf("unbracketed IV target accepted: %g", target)
		}
	}
	lowVega := modelInput{"call", 1, 1e6, 1e-6, 0, 0, .2}
	if _, err := invertFictionalPrice(lowVega, 1e-300); err == nil {
		t.Fatal("ill-conditioned synthetic target accepted")
	}
}

func TestDividendParityAndFiniteDifferences(t *testing.T) {
	call := modelInput{"call", 80, 95, .75, .03, .02, .25}
	put := call
	put.kind = "put"
	c, err := evaluate(call)
	if err != nil {
		t.Fatal(err)
	}
	p, err := evaluate(put)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(c.price-p.price-(call.spot*math.Exp(-call.yield*call.years)-call.strike*math.Exp(-call.rate*call.years))) > 1e-10 {
		t.Fatal("continuous-yield parity failed")
	}
	up, down := call, call
	const h = 1e-3
	up.spot += h
	down.spot -= h
	a, err := evaluate(up)
	if err != nil {
		t.Fatal(err)
	}
	b, err := evaluate(down)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs((a.price-b.price)/(2*h)-c.delta) > 1e-8 || math.Abs((a.price+b.price-2*c.price)/(h*h)-c.gamma) > 1e-7 {
		t.Fatal("finite-difference reference disagreement")
	}
}

func TestFixedDemoCLI(t *testing.T) {
	var out, diagnostic bytes.Buffer
	if code := run(nil, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	for _, want := range []string{"FIXED FICTIONAL INPUTS ONLY", "European vanilla model", "fictional-call-no-dividend", "theoretical value=10.450583572", "model-inverted IV=0.200000000", "fictional-put-continuous-yield", "theoretical value=16.461056729", "model-inverted IV=0.250000000", "fictional-expiry", "delta=N/A gamma=N/A vega=N/A theta=N/A rho=N/A IV=N/A", "not a volatility forecast"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	out.Reset()
	if code := run([]string{"100", "100", "private-canary"}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != help {
		t.Fatalf("unexpected operands accepted: %d", code)
	}
	diagnostic.Reset()
	if code := run([]string{"--help"}, &out, &diagnostic); code != 0 || out.String() != help || diagnostic.Len() != 0 {
		t.Fatal("static help failed")
	}
}
