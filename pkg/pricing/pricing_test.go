package pricing

import (
	"math"
	"strconv"
	"testing"
)

// These independent fixed references were calculated offline with Python's
// standard-library decimal at precision 65, a 150-term Gaussian integral
// power series, and centered differences for the five sensitivities. See the
// M15 specification for the reproducible reference method.
func TestReferenceValuesAndImpliedVolatility(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   Inputs
		want Result
	}{
		{"call", Inputs{Option: Call, Spot: 100, Strike: 100, Years: 1, Rate: .05, Volatility: .2}, Result{10.45058357218556678, .63683065117561907, .01876201734584689, 37.52403469169378784, -6.41402754643819580, 53.23248154537634034, true}},
		{"put with yield", Inputs{Option: Put, Spot: 80, Strike: 95, Years: .75, Rate: .03, DividendYield: .02, Volatility: .25}, Result{16.46105672891539585, -.73137443205858781, .01835907227857300, 22.03088673428759461, -2.59288320820026698, -56.22825847020181558, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Calculate(tc.in)
			if err != nil || !got.GreeksAvailable {
				t.Fatalf("Calculate: %+v %v", got, err)
			}
			for i, pair := range [][2]float64{{got.Price, tc.want.Price}, {got.Delta, tc.want.Delta}, {got.Gamma, tc.want.Gamma}, {got.Vega, tc.want.Vega}, {got.Theta, tc.want.Theta}, {got.Rho, tc.want.Rho}} {
				if math.Abs(pair[0]-pair[1]) > 1e-10 {
					t.Errorf("field %d = %.17g; want %.17g", i, pair[0], pair[1])
				}
			}
			iv, err := ImpliedVolatility(tc.in, tc.want.Price)
			if err != nil || math.Abs(iv-tc.in.Volatility) > 1e-8 {
				t.Fatalf("reference IV %.17g, %v", iv, err)
			}
		})
	}
}

func TestExpiryAndNearExpiry(t *testing.T) {
	for _, tc := range []struct {
		option OptionType
		spot   float64
		want   float64
	}{
		{Call, 110, 10}, {Call, 90, 0}, {Call, 100, 0},
		{Put, 90, 10}, {Put, 110, 0}, {Put, 100, 0},
	} {
		in := Inputs{Option: tc.option, Spot: tc.spot, Strike: 100, Rate: .05, DividendYield: .02, Volatility: .2}
		in.Years = 0
		got, err := Calculate(in)
		if err != nil || got != (Result{Price: tc.want}) {
			t.Fatalf("expiry %s %g: %+v, %v", tc.option, tc.spot, got, err)
		}
		if _, err := ImpliedVolatility(in, tc.want); err == nil {
			t.Fatal("IV at expiry accepted")
		}
	}
	near := Inputs{Option: Call, Spot: 100, Strike: 100, Years: 1e-6, Rate: .05, DividendYield: .02, Volatility: .2}
	got, err := Calculate(near)
	if err != nil || !got.GreeksAvailable || got.Price <= 0 || !finite(got.Gamma) {
		t.Fatalf("near-expiry: %+v %v", got, err)
	}
}

func TestInclusiveInputBoundaries(t *testing.T) {
	base := Inputs{Option: Call, Spot: 100, Strike: 100, Years: 1, Rate: .05, Volatility: .2}
	for name, mutate := range map[string]func(*Inputs){
		"minimum spot":       func(i *Inputs) { i.Spot = .01 },
		"maximum spot":       func(i *Inputs) { i.Spot = 1e6 },
		"minimum strike":     func(i *Inputs) { i.Strike = .01 },
		"maximum strike":     func(i *Inputs) { i.Strike = 1e6 },
		"minimum positive T": func(i *Inputs) { i.Years = 1e-6 },
		"maximum T":          func(i *Inputs) { i.Years = 10 },
		"minimum rate":       func(i *Inputs) { i.Rate = -1 },
		"maximum rate":       func(i *Inputs) { i.Rate = 1 },
		"minimum yield":      func(i *Inputs) { i.DividendYield = 0 },
		"maximum yield":      func(i *Inputs) { i.DividendYield = 1 },
		"minimum volatility": func(i *Inputs) { i.Volatility = .01 },
		"maximum volatility": func(i *Inputs) { i.Volatility = maxVolatility },
	} {
		t.Run(name, func(t *testing.T) {
			in := base
			mutate(&in)
			if got, err := Calculate(in); err != nil || !got.GreeksAvailable || !finite(got.Price) {
				t.Fatalf("inclusive boundary rejected: %+v %v", got, err)
			}
		})
	}
	for _, option := range []OptionType{Call, Put} {
		in := base
		in.Option = option
		in.Years = 0
		if _, err := Calculate(in); err != nil {
			t.Errorf("exact zero maturity rejected for %s: %v", option, err)
		}
	}
}

func TestInvalidInputsAndIVTargets(t *testing.T) {
	base := Inputs{Option: Call, Spot: 100, Strike: 100, Years: 1, Rate: .05, Volatility: .2}
	for _, mutate := range []func(*Inputs){
		func(i *Inputs) { i.Option = "american" },
		func(i *Inputs) { i.Spot = 0 }, func(i *Inputs) { i.Spot = 1e6 + 1 },
		func(i *Inputs) { i.Strike = 0 }, func(i *Inputs) { i.Strike = 1e6 + 1 },
		func(i *Inputs) { i.Years = -1 }, func(i *Inputs) { i.Years = 1e-9 }, func(i *Inputs) { i.Years = 11 },
		func(i *Inputs) { i.Rate = -1.01 }, func(i *Inputs) { i.Rate = 1.01 },
		func(i *Inputs) { i.DividendYield = -.01 }, func(i *Inputs) { i.DividendYield = 1.01 },
		func(i *Inputs) { i.Volatility = 0 }, func(i *Inputs) { i.Volatility = maxVolatility + .01 },
		func(i *Inputs) { i.Spot = math.NaN() }, func(i *Inputs) { i.Strike = math.Inf(1) },
		func(i *Inputs) { i.Years = math.NaN() }, func(i *Inputs) { i.Rate = math.Inf(-1) },
		func(i *Inputs) { i.DividendYield = math.NaN() }, func(i *Inputs) { i.Volatility = math.Inf(1) },
	} {
		in := base
		mutate(&in)
		if result, err := Calculate(in); err == nil || result != (Result{}) {
			t.Fatalf("invalid input accepted: %+v", in)
		}
	}

	lowInput, highInput := base, base
	lowInput.Volatility, highInput.Volatility = minVolatility, maxVolatility
	low, err := Calculate(lowInput)
	if err != nil {
		t.Fatal(err)
	}
	high, err := Calculate(highInput)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []float64{0, -1, math.NaN(), math.Inf(1), low.Price, high.Price, high.Price + 1} {
		if got, err := ImpliedVolatility(base, target); err == nil || got != 0 {
			t.Fatalf("unbracketed IV target accepted: %g -> %g", target, got)
		}
	}
	lowVega := Inputs{Option: Call, Spot: .01, Strike: .01, Years: .01, Rate: -1, DividendYield: 1, Volatility: .05}
	lowVegaResult, err := Calculate(lowVega)
	if err != nil || lowVegaResult.Vega >= 1e-6 {
		t.Fatalf("test case should be low-vega: %+v %v", lowVegaResult, err)
	}
	if _, err := ImpliedVolatility(lowVega, lowVegaResult.Price); err == nil {
		t.Fatal("low-vega IV accepted")
	}
}

func TestExtendedVolatilityDomainAndModelDomainError(t *testing.T) {
	if got := ErrModelDomain.Error(); got != "outside model domain" {
		t.Fatalf("ErrModelDomain text = %q", got)
	}

	base := Inputs{Option: Call, Spot: 100, Strike: 100, Years: 1, Rate: .05}
	for _, volatility := range []float64{1.5, 3.0, 5.0} {
		t.Run(strconv.FormatFloat(volatility, 'f', 1, 64), func(t *testing.T) {
			in := base
			in.Volatility = volatility
			result, err := Calculate(in)
			if err != nil || !result.GreeksAvailable || !finite(result.Price) || !finite(result.Vega) {
				t.Fatalf("Calculate at %.1f volatility = %+v, %v", volatility, result, err)
			}
			if result.Price <= 0 || result.Vega <= 0 {
				t.Fatalf("high-volatility model outputs are not positive: %+v", result)
			}
			if volatility < maxVolatility {
				implied, ivErr := ImpliedVolatility(in, result.Price)
				if ivErr != nil || math.Abs(implied-volatility) > 1e-8 {
					t.Fatalf("ImpliedVolatility at %.1f = %.12g, %v", volatility, implied, ivErr)
				}
			}
		})
	}

	tooHigh := base
	tooHigh.Volatility = 5.01
	if result, err := Calculate(tooHigh); err != ErrModelDomain || result != (Result{}) {
		t.Fatalf("volatility above 5.0 accepted: %+v, %v", result, err)
	}
}

func TestCalculateAcceptsDeepOutOfTheMoneyCallWithinSupportedDomain(t *testing.T) {
	for _, spot := range []float64{99.95, 100, 100.05} {
		result, err := Calculate(Inputs{
			Option: Call, Spot: spot, Strike: 250, Years: 1,
			Rate: -0.5, DividendYield: 0.5, Volatility: 0.05,
		})
		if err != nil {
			t.Fatalf("Calculate at spot %.2f rejected valid deep OTM call: %v", spot, err)
		}
		if !result.GreeksAvailable || result.Price < 0 || result.Price > 1e-12 || !finite(result.Price) {
			t.Fatalf("Calculate at spot %.2f returned invalid price: %+v", spot, result)
		}
	}
}

func TestCalculateClampsNegativeCallOnlyWithinCDFRoundoffEnvelope(t *testing.T) {
	in := Inputs{
		Option: Call, Spot: 100.05, Strike: 250, Years: 1,
		Rate: -0.5, DividendYield: 0.5, Volatility: 0.05,
	}
	rawPrice, operandScale := rawCallPriceAndScale(in)
	envelope := 32*(math.Nextafter(1, 2)-1)*operandScale + 128*math.SmallestNonzeroFloat64
	if !(rawPrice < 0 && rawPrice >= -envelope) {
		t.Fatalf("fixture no longer exercises an in-envelope negative call: raw=%g envelope=%g", rawPrice, envelope)
	}

	result, err := Calculate(in)
	if err != nil || result.Price != 0 {
		t.Fatalf("in-envelope negative call price was not clamped to zero: %+v, %v", result, err)
	}
}

func rawCallPriceAndScale(in Inputs) (float64, float64) {
	rootT := math.Sqrt(in.Years)
	d1 := (math.Log(in.Spot/in.Strike) + (in.Rate-in.DividendYield+in.Volatility*in.Volatility/2)*in.Years) / (in.Volatility * rootT)
	d2 := d1 - in.Volatility*rootT
	discountSpot := math.Exp(-in.DividendYield * in.Years)
	discountStrike := math.Exp(-in.Rate * in.Years)
	spotTerm := in.Spot * discountSpot * (0.5 * math.Erfc(-d1/math.Sqrt2))
	strikeTerm := in.Strike * discountStrike * (0.5 * math.Erfc(-d2/math.Sqrt2))
	return spotTerm - strikeTerm, math.Abs(spotTerm) + math.Abs(strikeTerm)
}

func TestPutCallParityGreeksAndFiniteDifferences(t *testing.T) {
	call := Inputs{Option: Call, Spot: 80, Strike: 95, Years: .75, Rate: .03, DividendYield: .02, Volatility: .25}
	put := call
	put.Option = Put
	c, err := Calculate(call)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Calculate(put)
	if err != nil {
		t.Fatal(err)
	}
	parity := call.Spot*math.Exp(-call.DividendYield*call.Years) - call.Strike*math.Exp(-call.Rate*call.Years)
	if math.Abs(c.Price-p.Price-parity) > 1e-10 {
		t.Fatal("continuous-yield put-call parity failed")
	}
	if c.Delta <= 0 || c.Delta > 1 || p.Delta >= 0 || p.Delta < -1 || c.Gamma <= 0 || p.Gamma <= 0 || c.Vega <= 0 || p.Vega <= 0 {
		t.Fatal("call/put Greek sign or range invariant failed")
	}

	const h = 1e-3
	spotUp, spotDown := call, call
	spotUp.Spot += h
	spotDown.Spot -= h
	a, err := Calculate(spotUp)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Calculate(spotDown)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs((a.Price-b.Price)/(2*h)-c.Delta) > 1e-8 || math.Abs((a.Price+b.Price-2*c.Price)/(h*h)-c.Gamma) > 1e-7 {
		t.Fatal("spot finite-difference sensitivities disagree")
	}

	const bump = 1e-5
	volUp, volDown := call, call
	volUp.Volatility += bump
	volDown.Volatility -= bump
	volA, err := Calculate(volUp)
	if err != nil {
		t.Fatal(err)
	}
	volB, err := Calculate(volDown)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs((volA.Price-volB.Price)/(2*bump)-c.Vega) > 1e-7 {
		t.Fatal("vega finite-difference sensitivity disagrees")
	}
	timeUp, timeDown := call, call
	timeUp.Years += bump
	timeDown.Years -= bump
	timeA, err := Calculate(timeUp)
	if err != nil {
		t.Fatal(err)
	}
	timeB, err := Calculate(timeDown)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(-(timeA.Price-timeB.Price)/(2*bump)-c.Theta) > 1e-7 {
		t.Fatal("theta finite-difference sensitivity disagrees")
	}
	rateUp, rateDown := call, call
	rateUp.Rate += bump
	rateDown.Rate -= bump
	rateA, err := Calculate(rateUp)
	if err != nil {
		t.Fatal(err)
	}
	rateB, err := Calculate(rateDown)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs((rateA.Price-rateB.Price)/(2*bump)-c.Rho) > 1e-7 {
		t.Fatal("rho finite-difference sensitivity disagrees")
	}
}
