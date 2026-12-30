package options

import (
	"regexp"
	"time"

	"gelt/internal/money"
)

// AssignmentContract identifies a standard, unadjusted 100-share leg.
// Right is C or P and Expiry is UTC midnight on the expiry date.
type AssignmentContract struct {
	Root, Right string
	Expiry      time.Time
	Strike      money.Decimal
}

type AssignmentNotice struct {
	ID, Status             string
	Contract               AssignmentContract
	Contracts              int64
	AssignedAt, ReceivedAt time.Time
}

// AssignmentFixture describes one open debit vertical and an independently
// observed share change. Multiple roots may never offset one another.
type AssignmentFixture struct {
	Synthetic                 bool
	Long, Short               AssignmentContract
	Contracts                 int64
	DebitPerShare             money.Decimal
	ShareRoot                 string
	DeltaShares               money.Decimal
	OpenedAt, NoticeDue, AsOf time.Time
	Notices                   []AssignmentNotice
}

type AssignmentReport struct {
	Schema               string `json:"schema"`
	Synthetic            bool   `json:"synthetic"`
	Status               string `json:"status"`
	Route                string `json:"route"`
	Tier3Locked          bool   `json:"tier3_locked"`
	OptionsLiveUnlockUSD string `json:"options_live_unlock_usd"`
	LiveAllocated        string `json:"live_allocated"`
	Verdict              string `json:"verdict"`
	Reason               string `json:"reason"`
	Exposure             string `json:"exposure"`
	Root                 string `json:"root,omitempty"`
	AssignedCalls        int64  `json:"assigned_calls,omitempty"`
	AssignedPuts         int64  `json:"assigned_puts,omitempty"`
	DeltaShares          string `json:"delta_shares,omitempty"`
	Residual             string `json:"residual_shares,omitempty"`
}

var assignmentID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// Compact OCC strikes have eight digits in thousandths of a dollar.
var assignmentStrike = regexp.MustCompile(`^[0-9]{1,5}(\.[0-9]{1,3})?$`)

func (f AssignmentFixture) validVertical() bool {
	l, s := f.Long, f.Short
	if !f.Synthetic || f.Contracts <= 0 || (s.Root != "SPY" && s.Root != "QQQ" && s.Root != "IBIT") ||
		l.Root != s.Root || f.ShareRoot != s.Root || l.Expiry != s.Expiry || l.Right != s.Right ||
		(s.Right != "C" && s.Right != "P") || !assignmentStrike.MatchString(l.Strike.String()) || !assignmentStrike.MatchString(s.Strike.String()) ||
		l.Strike.Sign() <= 0 || s.Strike.Sign() <= 0 || !f.DebitPerShare.Valid() || !f.DeltaShares.Valid() {
		return false
	}
	width := s.Strike.Sub(l.Strike)
	if s.Right == "P" {
		width = l.Strike.Sub(s.Strike)
	}
	return f.DebitPerShare.Sign() > 0 && f.DebitPerShare.Cmp(width) < 0
}

func (f AssignmentFixture) timely(n AssignmentNotice) bool {
	for _, t := range []time.Time{f.OpenedAt, n.AssignedAt, n.ReceivedAt, f.NoticeDue, f.AsOf, f.Short.Expiry} {
		if t.IsZero() || t.Location() != time.UTC {
			return false
		}
	}
	expiry := f.Short.Expiry
	dte := expiry.Sub(f.OpenedAt.Truncate(24 * time.Hour))
	return expiry.Year() >= 2000 && expiry.Equal(expiry.Truncate(24*time.Hour)) &&
		expiry.Before(time.Date(2025, 9, 11, 0, 0, 0, 0, time.UTC)) &&
		dte >= 14*24*time.Hour && dte <= 45*24*time.Hour &&
		f.OpenedAt.Before(n.AssignedAt) && !n.AssignedAt.After(n.ReceivedAt) &&
		!n.ReceivedAt.After(f.NoticeDue) && !f.NoticeDue.After(f.AsOf) && f.AsOf.Before(expiry)
}

// AuditAssignment checks delivery only. Neither a zero residual nor a
// synthetic notice establishes a real assignment or a flat position.
func AuditAssignment(f AssignmentFixture) AssignmentReport {
	r := AssignmentReport{
		Schema: "gelt.options.assignment.v1", Synthetic: true, Status: "NOT_QUALIFIED",
		Route: "ROUTE_SHADOW_ONLY", Tier3Locked: true, OptionsLiveUnlockUSD: "2500.00", LiveAllocated: "0.00",
		Verdict: "HOLD", Reason: "invalid_fixture", Exposure: "UNRESOLVED",
	}
	if !f.validVertical() {
		return r
	}
	r.Root = f.ShareRoot
	if len(f.Notices) != 1 {
		r.Reason = "expected_one_notice"
		return r
	}
	n := f.Notices[0]
	if !assignmentID.MatchString(n.ID) || n.Status != "ASSIGNED" || n.Contract != f.Short || n.Contracts != f.Contracts {
		r.Reason = "unmatched_notice"
		return r
	}
	if !f.timely(n) {
		r.Reason = "invalid_timing"
		return r
	}
	if n.Contract.Right == "C" {
		r.AssignedCalls = n.Contracts
	} else {
		r.AssignedPuts = n.Contracts
	}
	// Multiply after conversion so even an int64-sized lot cannot wrap.
	net := money.Int(r.AssignedCalls).Sub(money.Int(r.AssignedPuts))
	residual := f.DeltaShares.Add(money.Int(100).Mul(net))
	r.DeltaShares, r.Residual = f.DeltaShares.String(), residual.String()
	if !residual.IsZero() {
		r.Reason = "share_residual"
		return r
	}
	r.Verdict, r.Reason = "DELIVERY_MATCHED", "zero_share_residual"
	return r
}
