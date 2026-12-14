// Package offlinefixture checks constructed option fixtures, not trading
// requests. It performs no I/O, uses no wall clock or account state, and
// confers no admission, eligibility, sizing, execution or promotion authority.
package offlinefixture

import (
	"math"
	"regexp"
	"time"
)

// ValidationError is a fixed local diagnostic, not a provider error code.
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

const (
	ErrLimits     ValidationError = "fixture-limits"
	ErrSymbol     ValidationError = "fixture-symbol"
	ErrDate       ValidationError = "fixture-date"
	ErrQuote      ValidationError = "fixture-quote"
	ErrQuantity   ValidationError = "fixture-quantity"
	ErrLegCount   ValidationError = "fixture-leg-count"
	ErrLegKind    ValidationError = "fixture-leg-kind"
	ErrUnderlying ValidationError = "fixture-underlying"
	ErrDuplicate  ValidationError = "fixture-duplicate"
)

// Limits are explicit fictional bounds for this validation exercise. There
// are no defaults, account values or actual trading limits.
type Limits struct {
	MaxQuoteCents int64
	MaxQuantity   uint32
}

// Input holds one constructed observation. Quantity is a float only so that
// malformed fractional, nonfinite and out-of-bound fixtures can be detected.
// Quotes are integral synthetic cents and are not modeled execution prices.
type Input struct {
	Symbol   string
	AsOfDate string
	BidCents int64
	AskCents int64
	Quantity float64
}

var (
	rootPattern   = regexp.MustCompile(`^[A-Z]{1,6}$`)
	symbolPattern = regexp.MustCompile(`^([A-Z]{1,6})([0-9]{6})[CP]([0-9]{8})$`)
	datePattern   = regexp.MustCompile(`^20[0-9]{2}-[0-9]{2}-[0-9]{2}$`)
)

func validLimits(limits Limits) bool {
	return limits.MaxQuoteCents > 0 && limits.MaxQuantity > 0
}

func parseFixtureDate(raw string) (time.Time, error) {
	if len(raw) != 10 || !datePattern.MatchString(raw) {
		return time.Time{}, ErrDate
	}
	date, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, ErrDate
	}
	return date, nil
}

func validateIdentity(symbol, asOfDate string) (string, error) {
	// The unpadded ASCII symbol example is a local subset only; it does not
	// identify an actual listed contract or define complete OCC symbology.
	if len(symbol) < 16 || len(symbol) > 21 {
		return "", ErrSymbol
	}
	match := symbolPattern.FindStringSubmatch(symbol)
	if match == nil || match[3] == "00000000" {
		return "", ErrSymbol
	}
	expiry, expiryErr := time.Parse("20060102", "20"+match[2])
	asOf, asOfErr := parseFixtureDate(asOfDate)
	if expiryErr != nil || asOfErr != nil || !expiry.After(asOf) {
		return "", ErrDate
	}
	return match[1], nil
}

func validateInput(input Input, limits Limits) (string, error) {
	if !validLimits(limits) {
		return "", ErrLimits
	}
	root, err := validateIdentity(input.Symbol, input.AsOfDate)
	if err != nil {
		return "", err
	}
	if input.BidCents < 0 || input.AskCents <= 0 ||
		input.BidCents > input.AskCents || input.AskCents > limits.MaxQuoteCents {
		return "", ErrQuote
	}
	// uint32 bounds are exactly representable as float64. Do not convert an
	// invalid floating-point value to an integer or silently truncate it.
	if math.IsNaN(input.Quantity) || math.IsInf(input.Quantity, 0) ||
		input.Quantity < 1 || input.Quantity > float64(limits.MaxQuantity) ||
		math.Trunc(input.Quantity) != input.Quantity {
		return "", ErrQuantity
	}
	return root, nil
}

// ValidateInput checks one synthetic fixture against caller-supplied limits.
func ValidateInput(input Input, limits Limits) error {
	_, err := validateInput(input, limits)
	return err
}

// GroupLimits adds a caller-selected count bound, at most four members. It
// has no notional, margin, payoff, side or allocation semantics.
type GroupLimits struct {
	PerMember  Limits
	MaxMembers int
}

// Member is a fictional group item, not an order leg or a provider DTO.
type Member struct {
	Kind     string
	Symbol   string
	BidCents int64
	AskCents int64
	Quantity float64
}

// Group declares one local root and date for a collection of constructed
// members. Common root is only the narrow fixture identity convention.
type Group struct {
	Underlying string
	AsOfDate   string
	Members    []Member
}

// ValidateGroup checks a collection's shape and each member independently.
// At least two distinct option fixtures must have the declared common root;
// non-option members and mixed roots are rejected. It never evaluates the
// financial consequences or eligibility of any combination.
func ValidateGroup(group Group, limits GroupLimits) error {
	if !validLimits(limits.PerMember) || limits.MaxMembers < 2 || limits.MaxMembers > 4 {
		return ErrLimits
	}
	if len(group.Members) < 2 || len(group.Members) > limits.MaxMembers {
		return ErrLegCount
	}
	if len(group.Underlying) < 1 || len(group.Underlying) > 6 || !rootPattern.MatchString(group.Underlying) {
		return ErrUnderlying
	}
	if _, err := parseFixtureDate(group.AsOfDate); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(group.Members))
	for _, member := range group.Members {
		if member.Kind != "option" {
			return ErrLegKind
		}
		root, err := validateInput(Input{
			Symbol: member.Symbol, AsOfDate: group.AsOfDate,
			BidCents: member.BidCents, AskCents: member.AskCents,
			Quantity: member.Quantity,
		}, limits.PerMember)
		if err != nil {
			return err
		}
		if root != group.Underlying {
			return ErrUnderlying
		}
		if _, exists := seen[member.Symbol]; exists {
			return ErrDuplicate
		}
		seen[member.Symbol] = struct{}{}
	}
	return nil
}
