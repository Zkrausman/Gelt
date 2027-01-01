package alerts

import (
	"errors"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// AuditFixture is a single synthetic batch. No routing state survives a call.
type AuditFixture struct {
	Synthetic, Tier3Locked bool
	CooldownSeconds        int64
	Alerts                 []Observation
}

type Observation struct {
	Timestamp time.Time
	Code      string
	Message   string
}

// Emission is a diagnostic record. It is never dispatched to a Sink.
type Emission struct {
	Timestamp time.Time `json:"timestamp"`
	Code      string    `json:"code"`
	Message   string    `json:"message"`
	Critical  bool      `json:"critical"`
}

type AuditReport struct {
	Synthetic       bool       `json:"synthetic"`
	Tier3Locked     bool       `json:"tier3_locked"`
	CooldownSeconds int64      `json:"cooldown_seconds"`
	Emitted         []Emission `json:"emitted"`
	Suppressed      int        `json:"suppressed"`
}

var (
	errFixture = errors.New("invalid synthetic alert fixture")
	alertCode  = regexp.MustCompile("^[A-Z][A-Z0-9_]{0,63}$")
	// Mask the whole field, including quoted, multiline and adjacent values.
	sensitive = regexp.MustCompile(`(?i)bearer|secret|key|token|password|authorization|credential|github_pat_|\b(sk-|ghp_|xox[baprs]-)`)
)

func criticalCode(code string) bool {
	switch code {
	case "BREAKER_LATCHED", "OWNER_BTC_FLOOR_SHORTFALL", "SETTLED_CASH_NEGATIVE", "CORP_ACTION_UNRECONCILED":
		return true
	}
	return false
}

func emission(a Observation, critical bool) Emission {
	const mask = "[REDACTED]"
	if sensitive.MatchString(a.Code) {
		// A label can carry the marker while the message holds the value.
		a.Code, a.Message = mask, mask
	} else if sensitive.MatchString(a.Message) {
		a.Message = mask
	}
	return Emission{Timestamp: a.Timestamp, Code: a.Code, Message: a.Message, Critical: critical}
}

// AuditAlerts simulates suppression from the last emission of each exact
// (code, message) pair. Compare before masking so different inputs that
// redact to the same text do not suppress one another.
func AuditAlerts(f AuditFixture) (AuditReport, error) {
	if !f.Synthetic || !f.Tier3Locked || len(f.Alerts) == 0 ||
		f.CooldownSeconds < 0 || f.CooldownSeconds > math.MaxInt64/int64(time.Second) {
		return AuditReport{}, errFixture
	}
	window := time.Duration(f.CooldownSeconds) * time.Second
	report := AuditReport{Synthetic: true, Tier3Locked: true, CooldownSeconds: f.CooldownSeconds}
	type identity struct{ code, message string }
	last := make(map[identity]time.Time)
	var previous time.Time
	for _, a := range f.Alerts {
		a.Timestamp = a.Timestamp.UTC()
		if a.Timestamp.IsZero() || a.Timestamp.Year() < 1 || a.Timestamp.Year() > 9999 ||
			a.Timestamp.Before(previous) || !alertCode.MatchString(a.Code) ||
			!utf8.ValidString(a.Message) || strings.TrimSpace(a.Message) == "" {
			return AuditReport{}, errFixture
		}
		previous = a.Timestamp
		critical := criticalCode(a.Code)
		if !critical {
			id := identity{a.Code, a.Message}
			if at, ok := last[id]; ok && a.Timestamp.Sub(at) < window {
				report.Suppressed++
				continue
			}
			last[id] = a.Timestamp
		}
		report.Emitted = append(report.Emitted, emission(a, critical))
	}
	return report, nil
}
