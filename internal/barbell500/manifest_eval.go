package barbell500

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gelt/internal/money"
)

type candidateManifest struct {
	Schema         string  `json:"schema"`
	Candidate      string  `json:"candidate"`
	Split          string  `json:"split"`
	ETFVariant     string  `json:"etf_variant"`
	CryptoVariant  string  `json:"crypto_variant"`
	Allocator      string  `json:"allocator"`
	HardFloor      string  `json:"hard_floor_usd"`
	PeakDD         string  `json:"peak_dd_pct"`
	EnforceBreaker *bool   `json:"enforce_breaker"`
	Multipliers    []int   `json:"cost_multipliers"`
	ETFPin         *string `json:"etf_tape_sha256"`
	CryptoPin      *string `json:"crypto_tape_sha256"`
}

// ManifestReport retains the replay's exact decimals, including recurring
// quotients. Train+Val gates never confer qualification or routing authority.
type ManifestReport struct {
	Result
	Status         string              `json:"status"`
	Qualification  string              `json:"qualification"`
	Candidate      string              `json:"candidate"`
	Split          string              `json:"split"`
	EnforceBreaker bool                `json:"enforce_breaker"`
	CostProfile    string              `json:"cost_profile"`
	ManifestSHA256 string              `json:"manifest_sha256"`
	ETFSHA256      string              `json:"etf_tape_sha256"`
	CryptoSHA256   string              `json:"crypto_tape_sha256"`
	Gates          Gates               `json:"gates"`
	Monthly        []monthlyComparison `json:"monthly_comparisons,omitempty"`
}

type replayFunc func(Tape, Tape, Mode) (Result, error)

var manifestReplays = map[[3]string]replayFunc{
	{"macro6_120d", "donchian_55_20", "fixed"}:           ReplayWithMode,
	{"macro6_120d", "volcap_55_20", "fixed"}:             ReplayWithVolCap,
	{"macro6_lowvol_60", "volcap_55_20", "fixed"}:        ReplayWithLowVol,
	{"macro6_lowvol_60", "volcap_55_20", "invvol"}:       ReplayWithInvVol,
	{"macro6_lowvol_60", "volcap_55_20", "spyscale"}:     ReplayWithSPYScale,
	{"macro6_trend200", "volcap_55_20", "fixed"}:         ReplayWithTrend200Fixed,
	{"macro6_trend200", "volcap_55_20", "invvol"}:        ReplayWithTrend200InvVol,
	{"macro6_skew252_monthly", "volcap_55_20", "fixed"}:  ReplayWithSkew252Fixed,
	{"macro6_skew252_monthly", "volcap_55_20", "invvol"}: ReplayWithSkew252InvVol,
}

var (
	fieldName   = regexp.MustCompile(`^[a-z0-9_]+$`)
	decimalText = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	tapePin     = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	errManifest = errors.New("invalid barbell candidate manifest")
	errCutoff   = errors.New("session outside trainval")
)

// encoding/json accepts case aliases, repeated keys and null scalars.
// Check both object levels before decoding so no later sessions array,
// symbol or split can replace an earlier one.
func checkObject(raw []byte, symbols bool) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return errors.New("expected JSON object")
	}
	seen := make(map[string]bool)
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		if err != nil || !ok || seen[key] || (!symbols && !fieldName.MatchString(key)) {
			return errors.New("ambiguous JSON key")
		}
		seen[key] = true
		var value json.RawMessage
		if err := d.Decode(&value); err != nil || bytes.Equal(value, []byte("null")) {
			return errors.New("invalid JSON field")
		}
		if !symbols && key == "bars" {
			if err := checkObject(value, true); err != nil {
				return err
			}
		}
	}
	_, err := d.Token()
	return err
}

func decodeObject(raw []byte, dst any) error {
	if !utf8.Valid(raw) || checkObject(raw, false) != nil {
		return errors.New("invalid JSON object")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil || d.Decode(new(json.RawMessage)) != io.EOF {
		return errors.New("invalid JSON document")
	}
	return nil
}

func pinnedDecimal(text string, want money.Decimal) bool {
	if !decimalText.MatchString(text) {
		return false
	}
	got, err := money.Parse(text)
	return err == nil && got == want
}

func parseManifest(raw []byte) (candidateManifest, replayFunc, error) {
	m := candidateManifest{Split: "trainval"}
	if decodeObject(raw, &m) != nil || m.Schema != "gelt.barbell.candidate.v1" ||
		strings.TrimSpace(m.Candidate) == "" || m.Split != "trainval" || m.EnforceBreaker == nil ||
		!pinnedDecimal(m.HardFloor, money.Int(425)) || !pinnedDecimal(m.PeakDD, money.MustParse("0.15")) ||
		!slices.Equal(m.Multipliers, []int{1, 2, 3}) {
		return candidateManifest{}, nil, errManifest
	}
	for _, pin := range []*string{m.ETFPin, m.CryptoPin} {
		if pin != nil && !tapePin.MatchString(*pin) {
			return candidateManifest{}, nil, errManifest
		}
	}
	run := manifestReplays[[3]string{m.ETFVariant, m.CryptoVariant, m.Allocator}]
	if run == nil {
		return candidateManifest{}, nil, errors.New("unsupported manifest combination")
	}
	return m, run, nil
}

func digest(raw []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func trainvalTape(path string, pin *string) (Tape, string, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- explicit offline tape path supplied by the operator.
	if err != nil {
		return Tape{}, "", errors.New("cannot read tape")
	}
	sum := digest(raw)
	if pin != nil && !strings.EqualFold(*pin, sum) {
		return Tape{}, "", errors.New("tape SHA-256 mismatch")
	}
	var tape Tape
	if err := decodeObject(raw, &tape); err != nil {
		return Tape{}, "", err
	}
	for _, ts := range tape.Sessions {
		if ts >= end {
			return Tape{}, "", errCutoff
		}
	}
	return tape, sum, nil
}

// EvaluateManifest validates the complete candidate before opening either
// tape. Each raw file is hashed and decoded from the same bytes.
func EvaluateManifest(raw []byte, etfPath, cryptoPath string) (ManifestReport, error) {
	m, run, err := parseManifest(raw)
	if err != nil {
		return ManifestReport{}, err
	}
	etf, eHash, err := trainvalTape(etfPath, m.ETFPin)
	if err != nil {
		return ManifestReport{}, fmt.Errorf("ETF: %w", err)
	}
	crypto, cHash, err := trainvalTape(cryptoPath, m.CryptoPin)
	if err != nil {
		return ManifestReport{}, fmt.Errorf("crypto: %w", err)
	}
	mode := Audit
	if *m.EnforceBreaker {
		mode = EnforceBreaker
	}
	result, err := run(etf, crypto, mode)
	if err != nil {
		return ManifestReport{}, err
	}
	profile := "legacy_etf_5_5_crypto_15_25_bp"
	if m.Allocator == "invvol" {
		profile = "batch23_etf_5_5_crypto_25_25_bp"
	}
	var monthly []monthlyComparison
	if m.ETFVariant == "macro6_skew252_monthly" {
		monthly, err = skewComparisons(etf, crypto, mode, m.Allocator == "invvol")
		if err != nil {
			return ManifestReport{}, err
		}
	}
	var tiers [3]QualificationRun
	for i, r := range result.Runs {
		tiers[i] = QualificationRun{
			Net: r.Final.Quo(money.Int(500)).Sub(one), MaxDD: r.MaxDD,
			Hard: r.Hard, Peak: r.Peak, Halted: r.Halted, Dust: r.Dust,
		}
	}
	gates := strictGates(tiers)
	status := "EVALUATED"
	if !gates.Passed {
		status = "FAIL"
	}
	return ManifestReport{
		Result: result, Status: status, Qualification: "NOT_QUALIFIED",
		Candidate: m.Candidate, Split: m.Split, EnforceBreaker: *m.EnforceBreaker,
		CostProfile: profile, ManifestSHA256: digest(raw), ETFSHA256: eHash, CryptoSHA256: cHash,
		Gates: gates, Monthly: monthly,
	}, nil
}
