package backtest

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"gelt/pkg/rules"
)

// SealedPlan is an independently committed, single-candidate selection from
// a frozen factory family. The protocol fixes costs, stress and controls.
type SealedPlan struct {
	Schema, ConfigSHA256, DatasetSHA256, SourceSHA256, FamilySHA256, HoldoutSHA256 string
	Candidates, Missing                                                            []string
	FrozenAt                                                                       time.Time
	Window                                                                         QualificationWindow
	InitialCash                                                                    string
	MinSamples                                                                     int
	MinNetReturnBps, MaxDrawdownBps                                                *int64
}

type sealedRule struct {
	digest, frame string
	symbols       []string
	step          time.Duration
	hourly        rules.V5
	allocation    rules.V51
	v52           *rules.V52
	warm          int
}

// Factory identities cover sorted compact JSON including the terminal LF.
func factoryDigest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return qualificationDigest(append(b, '\n'))
}

func compileSealed(packet []byte) (sealedRule, bool) {
	var h struct {
		Schema, Symbol, Timeframe, Cash string
		Window                          int
		ATR                             int `json:"atr_period"`
	}
	var r sealedRule
	if len(packet) > 16384 || json.Unmarshal(packet, &h) != nil || h.Cash != "zero" {
		return r, false
	}
	switch h.Schema {
	case "crypto-rules/v5":
		v, err := rules.CompileV5(packet)
		if err != nil || h.Timeframe != "1h" {
			return r, false
		}
		var fields map[string]any
		dec := json.NewDecoder(bytes.NewReader(packet))
		dec.UseNumber()
		if dec.Decode(&fields) != nil {
			return r, false
		}
		signals := fields["signals"].([]any) // required nonempty array by CompileV5
		slices.SortFunc(signals, func(a, b any) int {
			x, _ := json.Marshal(a)
			y, _ := json.Marshal(b)
			return bytes.Compare(x, y)
		})
		r.hourly, r.symbols, r.step, r.digest = v, []string{h.Symbol}, time.Hour, factoryDigest(fields)
	case "crypto-rules/v5.1":
		v, err := rules.CompileV51(packet)
		if err != nil {
			return r, false
		}
		r.allocation, r.symbols, r.step, r.digest = v, v.Symbols(), v.Interval(), factoryDigest(v)
		// Exactly enough observations for the first scored decision. A longer
		// prefix in StateV51 would introduce positions before the holdout.
		r.warm = max(20, h.Window, h.ATR) + 1
	case "crypto-rules/v5.2":
		v, err := rules.CompileV52(packet)
		if err != nil {
			return r, false
		}
		r.v52, r.symbols, r.step, r.digest = &v, v.Symbols(), v.Interval(), factoryDigest(v)
		r.warm = max(21, h.Window+1, h.ATR)
	default:
		return r, false
	}
	r.frame = h.Timeframe
	return r, true
}

// FLEET-635 snapshot.manifest in docs/research/batch3-cross-asset-campaign.json.
// Only these audited whole objects are trusted, never a caller's native label.
const factorySource = "84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761"

var factoryObjects = map[string]string{
	"AVAX/USD:1d": "102458194f977f28827e94d2bc36e2e503cfbeecce1e328bf7420f1ea79d9278",
	"AVAX/USD:1h": "7421ef07ade01ad19f8ade3f909769abec9e3b0fb5d4f041c71ffce325c38993",
	"BTC/USD:1d":  "16fc0aad7c2c631203838861b903ab9373bc298105fe99fda56e35835fe77c14",
	"BTC/USD:1h":  "83f1a162647a1b7858468a5072e7b8619ca0d28b71f54bf3d7b0fbf5c6aee548",
	"ETH/USD:1d":  "89d32c3b2f705e8492331c473b77f62cb69577b9c8311a8b84452fd633342282",
	"ETH/USD:1h":  "177bbc0c33a32f4e6954697021b23c8329fa64923df83147de6d49070d4778c5",
	"LINK/USD:1d": "29b141df49ba6f086e35915092ed5b000c0e1f61ab7ced391ef4b921849520d7",
	"LINK/USD:1h": "bf11665bd31f29d3dec5dfee163cd305f239c320684313d2822344cedfb80c11",
	"LTC/USD:1d":  "365065e472fd652c2cd6355d55bad1f18126ef1a885f957c969ab82d517356b4",
	"LTC/USD:1h":  "aa1992e8c9544b1e8da7e97c9c69e7564e4cdf87e3bae539c605989b89bec936",
	"SOL/USD:1d":  "7ac1f62bc82ceb8432aff48a9f8dfc4fbbff2aacd2e1402075d64f2be1b42ed1",
	"SOL/USD:1h":  "1947300fd494b7a7233dad258994d880825b4603b979360069ad52f79cc01aac",
}

func (r sealedRule) bounds() (time.Time, QualificationWindow) {
	start, days := time.Date(2021, 9, 30, 0, 0, 0, 0, time.UTC), 1909
	if r.frame == "1h" {
		start, days = time.Date(2023, 3, 5, 0, 0, 0, 0, time.UTC), 965
	}
	return start, QualificationWindow{start.AddDate(0, 0, days*4/5), start.AddDate(0, 0, days)}
}

var sealedPin = regexp.MustCompile("^[a-f0-9]{64}$")

func (r sealedRule) valid(p SealedPlan, tapePin string) bool {
	_, w := r.bounds()
	sealed := map[string]any{"source_sha256": factorySource, "timeframe": r.frame, "end": w.Start.Unix(), "holdout_end": w.End.Unix()}
	family := slices.Concat(p.Candidates, p.Missing)
	if p.Schema != "gelt.sealed.v1" || p.SourceSHA256 != factorySource || p.ConfigSHA256 != r.digest ||
		p.DatasetSHA256 != tapePin || !sealedPin.MatchString(tapePin) || p.HoldoutSHA256 != factoryDigest(sealed) ||
		len(family) < 3 || len(family) > 8 || !slices.IsSorted(p.Candidates) || !slices.IsSorted(p.Missing) ||
		!slices.Contains(p.Candidates, r.digest) || p.FamilySHA256 != factoryDigest(family) ||
		p.Window != w || p.FrozenAt.IsZero() || !zeroOffset(p.FrozenAt) || !p.FrozenAt.Before(w.Start) ||
		p.MinSamples < 1 || p.MinSamples > int(w.End.Sub(w.Start)/r.step) || p.MinNetReturnBps == nil ||
		p.MaxDrawdownBps == nil || *p.MaxDrawdownBps < 0 || *p.MaxDrawdownBps > 10000 {
		return false
	}
	for i, pin := range family {
		if !sealedPin.MatchString(pin) || slices.Contains(family[:i], pin) {
			return false
		}
	}
	return true
}

// QualifyOnce reserves the sealed window within a single operator-owned
// ledger root before reading stdin. A crash consumes the local reservation.
// Legacy qualification is stateless. Qualify itself remains pure for replay.
func QualifyOnce(root *os.Root, packet, plan []byte, planPin, tapePin string, tape io.Reader) QualificationReceipt {
	return qualify(packet, plan, planPin, tapePin, tape, func(id string) bool {
		if root == nil {
			return false
		}
		f, err := root.OpenFile("consumed-"+id, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return false
		}
		_, err = f.WriteString(planPin + "\n")
		syncErr := f.Sync()
		closeErr := f.Close()
		dir, e := root.Open(".")
		if e != nil {
			return false
		}
		ds := dir.Sync()
		return dir.Close() == nil && ds == nil && err == nil && syncErr == nil && closeErr == nil
	})
}

// Independent build-time commitments, never obtained from packet, tape,
// manifest, argv or environment. The custodian releases one exact plan
// (including the digest of availability evidence) for a first attempt, or
// the same plan plus a prior receipt for a replay-only verifier. No grants
// ship with the repository.
var sealedReleaseSHA256, sealedReceiptSHA256 string

const sealedLimit = 32 << 20

func (r sealedRule) qualify(plan []byte, planPin, tapePin string, tape io.Reader, reserve func(string) bool) QualificationReceipt {
	q := QualificationReceipt{Status: "NOT_PROVED", Reason: "native_config_required", ConfigSHA256: r.digest, PlanSHA256: qualificationDigest(plan)}
	var p SealedPlan
	if len(plan) > 65536 || !rules.UnambiguousJSON(plan) || !strictDossierJSON(plan, &p) {
		return q
	}
	q.Reason = "invalid_or_changed_plan"
	initial, ok := fundedParseCash(p.InitialCash)
	if !ok || initial < fundedEntryUnits || planPin != q.PlanSHA256 || !r.valid(p, tapePin) || tape == nil {
		return q
	}
	q.Reason = "independent_release_required"
	if planPin != sealedReleaseSHA256 {
		return q
	}
	// A replay build cannot originate a new attempt. The pure library
	// entry point can verify a prior result, never spend a CLI grant.
	if sealedReceiptSHA256 != "" || reserve == nil {
		if !sealedPin.MatchString(sealedReceiptSHA256) {
			q.Reason = "prior_receipt_required"
			return q
		}
	} else if !reserve(p.HoldoutSHA256) {
		q.Reason = "unavailable_or_consumed_holdout"
		return q
	}
	raw, err := io.ReadAll(io.LimitReader(tape, sealedLimit+1))
	q.DatasetSHA256 = qualificationDigest(raw)
	q.Reason = "changed_dataset"
	if err != nil || len(raw) > sealedLimit || q.DatasetSHA256 != tapePin {
		return q
	}
	q.Reason = "invalid_native_tape"
	var t sealedTape
	if !rules.UnambiguousJSON(raw) || !strictDossierJSON(raw, &t) || t.SourceSHA256 != factorySource ||
		t.Origin != "native" || t.Synthetic == nil || *t.Synthetic || len(t.Objects) != len(r.symbols) || len(t.KnownAt) != len(r.symbols) {
		return q
	}
	start, w := r.bounds()
	count := int(w.End.Sub(start) / r.step)
	frames := make([][]rules.HourV5, count)
	for _, s := range r.symbols {
		obj := t.Objects[s]
		if !matchesObject(obj, factoryObjects[s+":"+r.frame]) || !appendSeries(frames, s, obj, t.KnownAt[s], start, r.step) {
			return q
		}
	}
	q.Source = "COINBASE_EXCHANGE"
	q.Pair = strings.Join(r.symbols, ",")
	q.Alias = strings.ReplaceAll(q.Pair, "/", "")
	result := r.score(q, p, frames, int(w.Start.Sub(start)/r.step), initial)
	if sealedReceiptSHA256 != "" && factoryDigest(result) != sealedReceiptSHA256 {
		q.Reason = "prior_receipt_mismatch"
		return q
	}
	return result
}

type sealedTape struct {
	SourceSHA256, Origin string
	Synthetic            *bool
	Objects              map[string]json.RawMessage
	KnownAt              map[string][]time.Time
}

func matchesObject(raw []byte, pin string) bool {
	// Preserve array bytes. Lake objects have exactly one terminal LF,
	// stripped when embedded as a JSON value.
	return len(raw) > 0 && qualificationDigest(append(bytes.Clone(raw), '\n')) == pin
}
