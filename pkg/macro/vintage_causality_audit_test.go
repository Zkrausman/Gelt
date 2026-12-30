package macro

import (
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVintageCausalityAudit(t *testing.T) {
	got, err := AuditVintageCausality()
	if err != nil {
		t.Fatal(err)
	}
	a := got.Decision
	if a.Known.Format(time.RFC3339Nano) != "2025-06-02T18:00:00Z" ||
		a.Published != "2025-06-02T17:59:59Z" || a.NetShare != "-1/3" ||
		a.Realtime != "2025-05-12" || a.CPI != "300.0000000000000001" {
		t.Fatalf("wrong decision: %+v", a)
	}
	if !slices.Equal(got.Controls, []string{"mixed_clocks", "cftc_prefix", "cpi_previous_day"}) ||
		!slices.Equal(got.Excluded, []string{"cftc_at_decision", "cftc_after_decision", "cpi_same_day", "cpi_next_day", "no_prior_releases"}) ||
		!slices.Equal(got.Refused, []string{
			"survey_at_cutoff", "survey_after_cutoff", "cftc_after_cutoff", "cpi_at_cutoff",
			"survey_holdout", "panel_holdout", "mixed_micro", "unknown_contract", "micro_size",
			"survey_negative_lag", "cftc_negative_lag", "cpi_negative_lag",
			"duplicate_survey_quarter", "duplicate_report", "duplicate_cpi_vintage", "cpi_revision",
		}) || got.Mutations != 21 || got.Rejected != 21 || got.RejectionPercent != 100 {
		t.Fatalf("incomplete catalog: %+v", got)
	}
}

func TestVintageCausalityDistinctInputs(t *testing.T) {
	seen := map[string]bool{}
	got, err := auditVintageCausality(func(r io.Reader) (CompositeVintage, error) {
		raw, err := io.ReadAll(r)
		if err != nil || !json.Valid(raw) || seen[string(raw)] {
			t.Fatalf("malformed or repeated input: %s (%v)", raw, err)
		}
		seen[string(raw)] = true
		return LoadCompositeVintage(strings.NewReader(string(raw)))
	})
	if err != nil || len(seen) != 24 || len(seen) != got.Mutations+len(got.Controls) {
		t.Fatalf("%d distinct inputs: %+v %v", len(seen), got, err)
	}
}

func TestVintageCausalityDetectsBrokenVerifier(t *testing.T) {
	// Exercise the same driver as the CLI with intentionally defective
	// loaders. An unrelated read failure cannot count as a valid refusal.
	for _, tc := range []struct {
		name string
		load auditLoader
	}{
		{"always rejects", func(io.Reader) (CompositeVintage, error) {
			return CompositeVintage{}, errComposite
		}},
		{"invented survey provenance", func(r io.Reader) (CompositeVintage, error) {
			got, err := LoadCompositeVintage(r)
			if err == nil {
				got.SLOOS.Evidence = "SOURCE_VERIFIED"
			}
			return got, err
		}},
		{"invented panel provenance", func(r io.Reader) (CompositeVintage, error) {
			got, err := LoadCompositeVintage(r)
			if err == nil {
				got.Vintage.Evidence = "SOURCE_VERIFIED"
			}
			return got, err
		}},
		{"partial result", func(r io.Reader) (CompositeVintage, error) {
			got, err := LoadCompositeVintage(r)
			if err != nil {
				got.Aligned = 1
			}
			return got, err
		}},
		{"read failure", func(r io.Reader) (CompositeVintage, error) {
			got, err := LoadCompositeVintage(r)
			if err != nil {
				err = io.ErrUnexpectedEOF
			}
			return got, err
		}},
		{"drops later rows", func(r io.Reader) (CompositeVintage, error) {
			got, err := LoadCompositeVintage(r)
			if err == nil {
				got.Vintage.Quarters = nil
			}
			return got, err
		}},
		{"same-day CPI leak", func(r io.Reader) (CompositeVintage, error) {
			got, err := LoadCompositeVintage(r)
			if err == nil {
				got.Alignment[0].Realtime, got.Alignment[0].CPI = "2025-06-02", "301.5"
			}
			return got, err
		}},
		{"wrong cutoff", func(r io.Reader) (CompositeVintage, error) {
			got, err := LoadCompositeVintage(r)
			if err == nil {
				got.Cutoff = "2025-09-12T00:00:00Z"
			}
			return got, err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := auditVintageCausality(tc.load)
			if err == nil || !reflect.DeepEqual(got, VintageCausalityAudit{}) {
				t.Fatalf("defective verifier produced receipt: %+v %v", got, err)
			}
		})
	}
}

func TestVintageCausalityEveryCaseCanFail(t *testing.T) {
	controls, exclusions, refusals := auditCatalog()
	for index, target := range slices.Concat(controls, exclusions, refusals) {
		t.Run(target.name, func(t *testing.T) {
			calls := 0
			got, err := auditVintageCausality(func(r io.Reader) (CompositeVintage, error) {
				calls++
				v, err := LoadCompositeVintage(r)
				if calls != index+1 {
					return v, err
				}
				if target.want == nil {
					if !errors.Is(err, errComposite) && !errors.Is(err, errVintage) {
						t.Fatal("mutation not rejected by real loader")
					}
					return v, nil
				}
				if err != nil {
					t.Fatal("valid document refused", err)
				}
				v.Alignment[0].Published = "2025-06-02T18:00:00Z"
				v.Alignment[0].NetShare = "0.5"
				return v, nil
			})
			if err == nil || !strings.HasSuffix(err.Error(), ": "+target.name) ||
				calls != index+1 || !reflect.DeepEqual(got, VintageCausalityAudit{}) {
				t.Fatalf("missed planted failure at call %d: %+v %v", calls, got, err)
			}
		})
	}
}
