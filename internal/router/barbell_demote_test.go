package router

import (
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

func TestBarbellDecisionTable(t *testing.T) {
	start := time.Date(2025, 4, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, state, action string
		valid               bool
		path                []int64
	}{
		{"missing", "DEMOTED", "DEMOTED_TO_SHADOW", false, nil},
		{"unverified", "DEMOTED", "DEMOTED_TO_SHADOW", false, []int64{500}},
		{"unlocked", "DEMOTED", "DEMOTED_TO_SHADOW", false, []int64{500}},
		{"stale", "DEMOTED", "DEMOTED_TO_SHADOW", false, []int64{500}},
		{"healthy", "SHADOW", "OBSERVE", true, []int64{500, 501}},
		{"hard", "DEMOTED", "DEMOTED_TO_SHADOW", true, []int64{500, 425}},
		{"decay", "DEMOTED", "DEMOTED_TO_SHADOW", true, []int64{500, 490, 490, 490, 490, 490}},
		{"cooling", "COOLDOWN", "COOLDOWN", true, []int64{500, 490, 490, 490, 490, 490, 500}},
		{"recovered", "SHADOW", "OBSERVE", true, []int64{500, 490, 490, 490, 490, 490, 500, 501}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := lifecycle.BarbellEvidence{Mode: "fixed", Verified: tc.name != "unverified", Tier3Locked: tc.name != "unlocked",
				AsOf: start.AddDate(0, 0, len(tc.path))}
			for i, mark := range tc.path {
				e.Sessions = append(e.Sessions, start.AddDate(0, 0, i).Unix())
				e.Marks = append(e.Marks, money.Int(mark))
			}
			if len(tc.path) > 0 {
				var err error
				e.Episodes, err = barbell500.ComputeDrawdownEpisodes(e.Sessions, e.Marks)
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "hard" {
				e.BreakerTrips = 1
			}
			now := e.AsOf
			if tc.name == "stale" {
				now = now.AddDate(0, 0, 1)
			}
			d, err := RouteBarbell(e, now)
			if (err == nil) != tc.valid || d.Verified != tc.valid || d.State != tc.state || d.Action != tc.action ||
				d.Route != "ROUTE_SHADOW_ONLY" || !d.Tier3Locked || d.Qualification != "NOT_QUALIFIED" {
				t.Fatal(d, err)
			}
			if tc.name == "recovered" && (len(d.Transitions) != 3 || d.Transitions[0].To != "DEMOTED" ||
				d.Transitions[1].To != "COOLDOWN" || d.Transitions[2].To != "SHADOW") {
				t.Fatal(d.Transitions)
			}
		})
	}
}
