package options

import (
	"math"
	"testing"
	"time"

	"gelt/internal/money"
)

func syntheticAssignment() AssignmentFixture {
	expiry := time.Date(2025, 2, 21, 0, 0, 0, 0, time.UTC)
	opened := expiry.AddDate(0, 0, -14).Add(15 * time.Hour)
	due := opened.Add(72 * time.Hour)
	short := AssignmentContract{"SPY", "C", expiry, money.Int(105)}
	return AssignmentFixture{
		Synthetic: true, Long: AssignmentContract{"SPY", "C", expiry, money.Int(100)},
		Short: short, Contracts: 2, DebitPerShare: money.MustParse("1.23"),
		ShareRoot: "SPY", DeltaShares: money.Int(-200),
		OpenedAt: opened, NoticeDue: due, AsOf: due.Add(time.Hour),
		Notices: []AssignmentNotice{{
			ID: "event-1", Status: "ASSIGNED", Contract: short, Contracts: 2,
			AssignedAt: due.Add(-time.Hour), ReceivedAt: due,
		}},
	}
}

func checkAssignmentLocks(t *testing.T, r AssignmentReport) {
	t.Helper()
	if !r.Synthetic || r.Status != "NOT_QUALIFIED" || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.LiveAllocated != "0.00" || r.Exposure != "UNRESOLVED" {
		t.Fatalf("unsafe report %+v", r)
	}
}

func TestAssignmentConservation(t *testing.T) {
	for _, tc := range []struct {
		right            string
		contracts        int64
		shares, residual string
	}{
		{"C", 2, "-200", "0"},
		{"P", 2, "200", "0"},
		{"P", 2, "-200", "-400"},
		{"C", 2, "200", "400"},
		{"C", 2, "0", "200"},
		{"P", 2, "199.99999999999999999999", "-0.00000000000000000001"},
		{"C", 2, "-199.99999999999999999999", "0.00000000000000000001"},
		{"C", math.MaxInt64, "-922337203685477580700", "0"},
		{"P", math.MaxInt64, "-100", "-922337203685477580800"},
	} {
		f := syntheticAssignment()
		if tc.right == "P" {
			f.Long.Right, f.Short.Right = "P", "P"
			f.Long.Strike, f.Short.Strike = f.Short.Strike, f.Long.Strike
			f.Notices[0].Contract = f.Short
		}
		f.Contracts, f.Notices[0].Contracts = tc.contracts, tc.contracts
		f.DeltaShares = money.MustParse(tc.shares)
		r := AuditAssignment(f)
		checkAssignmentLocks(t, r)
		want := "HOLD"
		if tc.residual == "0" {
			want = "DELIVERY_MATCHED"
		}
		if r.Verdict != want || r.Root != "SPY" || r.Residual != tc.residual || r.DeltaShares != tc.shares ||
			(tc.right == "C" && (r.AssignedCalls != tc.contracts || r.AssignedPuts != 0)) ||
			(tc.right == "P" && (r.AssignedPuts != tc.contracts || r.AssignedCalls != 0)) {
			t.Errorf("%+v yielded %+v", tc, r)
		}
	}
}

func TestAssignmentRequiresCompleteEvidence(t *testing.T) {
	for name, change := range map[string]func(*AssignmentFixture){
		"non-OCC strike": func(f *AssignmentFixture) {
			f.Short.Strike = money.MustParse("105.0001")
			f.Notices[0].Contract = f.Short
		},
		"unmarked":       func(f *AssignmentFixture) { f.Synthetic = false },
		"missing":        func(f *AssignmentFixture) { f.Notices = nil },
		"unknown":        func(f *AssignmentFixture) { f.Notices[0].Status = "UNKNOWN" },
		"blank ID":       func(f *AssignmentFixture) { f.Notices[0].ID = " " },
		"partial status": func(f *AssignmentFixture) { f.Notices[0].Status = "PARTIAL" },
		"partial balanced": func(f *AssignmentFixture) {
			f.Notices[0].Contracts, f.DeltaShares = 1, money.Int(-100)
		},
		"overassigned": func(f *AssignmentFixture) { f.Notices[0].Contracts = 3 },
		"duplicate":    func(f *AssignmentFixture) { f.Notices = append(f.Notices, f.Notices[0]) },
		"two halves": func(f *AssignmentFixture) {
			f.Notices[0].Contracts = 1
			f.Notices = append(f.Notices, f.Notices[0])
			f.Notices[1].ID = "event-2"
		},
		"zero lot": func(f *AssignmentFixture) {
			f.Contracts, f.Notices[0].Contracts, f.DeltaShares = 0, 0, money.Int(0)
		},
		"wrong share root":  func(f *AssignmentFixture) { f.ShareRoot = "QQQ" },
		"wrong notice root": func(f *AssignmentFixture) { f.Notices[0].Contract.Root = "QQQ" },
		"wrong strike":      func(f *AssignmentFixture) { f.Notices[0].Contract.Strike = money.MustParse("105.001") },
		"wrong right":       func(f *AssignmentFixture) { f.Notices[0].Contract.Right = "P" },
		"wrong expiry":      func(f *AssignmentFixture) { f.Notices[0].Contract.Expiry = f.Short.Expiry.AddDate(0, 0, 1) },
		"long assigned":     func(f *AssignmentFixture) { f.Notices[0].Contract = f.Long },
		"mixed root":        func(f *AssignmentFixture) { f.Long.Root = "QQQ" },
		"mixed rights":      func(f *AssignmentFixture) { f.Long.Right = "P" },
		"calendar":          func(f *AssignmentFixture) { f.Long.Expiry = f.Short.Expiry.AddDate(0, 0, 1) },
		"credit":            func(f *AssignmentFixture) { f.Long.Strike = money.Int(106) },
		"empty debit":       func(f *AssignmentFixture) { f.DebitPerShare = money.Int(0) },
		"full width":        func(f *AssignmentFixture) { f.DebitPerShare = money.Int(5) },
		"late":              func(f *AssignmentFixture) { f.Notices[0].ReceivedAt = f.NoticeDue.Add(time.Nanosecond) },
		"future receipt":    func(f *AssignmentFixture) { f.AsOf = f.NoticeDue.Add(-time.Nanosecond) },
		"before assignment": func(f *AssignmentFixture) { f.Notices[0].ReceivedAt = f.OpenedAt },
		"before open":       func(f *AssignmentFixture) { f.Notices[0].AssignedAt = f.OpenedAt.Add(-time.Nanosecond) },
		"no receipt time":   func(f *AssignmentFixture) { f.Notices[0].ReceivedAt = time.Time{} },
		"expiry":            func(f *AssignmentFixture) { f.AsOf = f.Short.Expiry },
		"late entry":        func(f *AssignmentFixture) { f.OpenedAt = f.OpenedAt.AddDate(0, 0, 1) },
		"sealed boundary": func(f *AssignmentFixture) {
			exp := time.Date(2025, 9, 11, 0, 0, 0, 0, time.UTC)
			f.Long.Expiry, f.Short.Expiry, f.Notices[0].Contract.Expiry = exp, exp, exp
			f.OpenedAt, f.NoticeDue, f.AsOf = exp.AddDate(0, 0, -14), exp.AddDate(0, 0, -4), exp.AddDate(0, 0, -3)
			f.Notices[0].AssignedAt, f.Notices[0].ReceivedAt = f.NoticeDue, f.NoticeDue
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := syntheticAssignment()
			change(&f)
			r := AuditAssignment(f)
			checkAssignmentLocks(t, r)
			if r.Verdict != "HOLD" || r.Reason == "" || r.Residual != "" {
				t.Fatalf("trusted invalid evidence %+v", r)
			}
		})
	}
}
