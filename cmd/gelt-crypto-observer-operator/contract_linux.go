// Command gelt-crypto-observer-operator supervises one already prepared #292
// observer. It cannot prepare a ledger, enable units or restart a campaign.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	authority    = "FLEET-467/supervised-read-only"
	revision     = "5e96c67dc76974c9d6561a004f62462a6df6eef7"
	service      = "gelt-crypto-shadow.service"
	timer        = "gelt-crypto-shadow.timer"
	watch        = "gelt-crypto-shadow-watch.service"
	serviceSHA   = "ab76d9f688de7a260524ad913673f3ff60947098851c3a8287814334458175ee"
	timerSHA     = "d8c12cf9b817529925b0991f1d406bbe57432189e9fa28e27ae0d3ba92876322"
	watchSHA     = "7c11ebfc3e1ca924ba163d1642e80cc256fa8b0be277f46f0b38491e0fe7e9b5"
	unitDir      = "/etc/systemd/system/"
	operatorPath = "/opt/gelt/bin/linux/gelt-crypto-observer-operator"
	binaryPath   = "/opt/gelt/bin/linux/gelt-crypto-shadow"
	privateDir   = "/etc/gelt-crypto-shadow"
	ledgerDir    = "/var/lib/gelt-crypto-shadow"
	inboxDir     = "/var/lib/gelt-crypto-observer-ui"
	outputDir    = "/var/lib/gelt-crypto-observer-operator"
	stopDir      = "/run/gelt-crypto-shadow-stop"
	prepared     = "prepared"
	active       = "active"
	terminal     = "terminal"
	expiry       = "expiry"
	emergency    = "emergency"
)

var (
	errVeto       = errors.New("owner stop requested")
	errPublishing = errors.New("stop publication in progress")
	errInFlight   = errors.New("scheduled observer transaction in progress")
	errDetached   = errors.New("supervisor terminal unavailable")
	errEvidence   = errors.New("observer evidence unavailable")
	opaque        = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	accountID     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	decimal       = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)
)

func canonical(raw []byte, dst any) bool {
	if json.Unmarshal(raw, dst) != nil {
		return false
	}
	b, err := json.Marshal(dst)
	return err == nil && bytes.Equal(raw, b)
}

func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func validSHA(h string) bool {
	_, err := hex.DecodeString(h)
	return len(h) == 64 && err == nil && strings.ToLower(h) == h && h != strings.Repeat("0", 64)
}

// Exact #292 wire order. The fallback record never grants model or order
// authority. Only independently approved private bytes are eligible.
type approval struct {
	Version     string    `json:"version"`
	Authority   string    `json:"authority"`
	Revision    string    `json:"revision"`
	Binary      string    `json:"binary_sha256"`
	Service     string    `json:"service_sha256"`
	Timer       string    `json:"timer_sha256"`
	Mode        string    `json:"mode"`
	Base        string    `json:"paper_base"`
	Account     string    `json:"paper_account"`
	Equity      string    `json:"flat_equity_usd"`
	From        time.Time `json:"from_utc"`
	Until       time.Time `json:"until_utc"`
	Month       string    `json:"utc_month"`
	Evidence    string    `json:"evidence_sha256"`
	Supervised  bool      `json:"supervised"`
	Free        bool      `json:"feed_approved_no_extra_charge"`
	Exclusive   bool      `json:"exclusive_writers"`
	Clear       bool      `json:"local_no_hold_overrun_or_pause"`
	Prior       int64     `json:"known_local_microusd"`
	Incremental int64     `json:"incremental_spend_microusd"`
	External    string    `json:"external_exposure"`
}

func (a approval) valid() bool {
	equity, err := strconv.ParseFloat(a.Equity, 64)
	base := strings.TrimSuffix(a.Base, "/")
	return a.Version == "gelt-crypto-observer/v1" && a.Authority == authority && a.Revision == revision &&
		validSHA(a.Binary) && a.Service == serviceSHA && a.Timer == timerSHA && a.Mode == "paper" &&
		(base == "https://paper-api.alpaca.markets" || base == "https://paper-api.alpaca.markets/v2") &&
		accountID.MatchString(a.Account) && a.Account != "00000000-0000-0000-0000-000000000000" &&
		err == nil && len(a.Equity) <= 48 && decimal.MatchString(a.Equity) && equity > 0 &&
		a.From.Location() == time.UTC && a.Until.Location() == time.UTC && a.From.Nanosecond() == 0 &&
		a.From.Add(2*time.Minute).Unix()%300 == 0 && a.Until.Equal(a.From.Add(24*time.Hour)) &&
		a.From.Format("2006-01") == a.Month && a.Until.Add(-time.Nanosecond).Format("2006-01") == a.Month &&
		validSHA(a.Evidence) && a.Supervised && a.Free && a.Exclusive && a.Clear &&
		a.Prior >= 0 && (a.Month != "2026-12" || a.Prior >= 3135) && a.Prior < 90_000_000 &&
		a.Incremental == 0 && a.External == "unknown"
}

type window struct {
	Run   string `json:"run"`
	From  int64  `json:"from"`
	Until int64  `json:"until"`
}
type armedCampaign struct {
	window
	Signer string `json:"start_public_key"`
}

type intent struct {
	window
	Issued int64 `json:"issued"`
}

// Only the root-held mandate supplies the verification key. The service
// secret used for loopback transport cannot authorize a timer start.
const startContext = "gelt-observer-start/v1\n"
const startCutoff = int64(125000)

type grant struct {
	intent
	Expires int64 `json:"expires"`
}
type signedStart struct {
	grant
	Signature string `json:"sig"`
}

func (i signedStart) authenticated(m mandate) bool {
	key, err := hex.DecodeString(m.Signer)
	if err != nil || len(key) != ed25519.PublicKeySize || !validSHA(m.Signer) || i.window != m.window ||
		i.Issued < m.Checked || i.Issued >= m.From+startCutoff || i.Expires <= i.Issued ||
		i.Expires > i.Issued+5000 || i.Expires > m.From+startCutoff {
		return false
	}
	raw, err := json.Marshal(i.grant)
	if err != nil {
		return false
	}
	sig, err := base64.RawURLEncoding.Strict().DecodeString(i.Signature)
	return err == nil && base64.RawURLEncoding.EncodeToString(sig) == i.Signature &&
		ed25519.Verify(key, append([]byte(startContext), raw...), sig)
}

type gates struct {
	Release     bool `json:"release"`
	Approval    bool `json:"ownerApproval"`
	Supervision bool `json:"supervision"`
	Rollback    bool `json:"rollback"`
	Clock       bool `json:"clock"`
	Flat        bool `json:"flatExclusivePaper"`
	Free        bool `json:"freeFeed"`
	Clear       bool `json:"noLocalIncident"`
	Connected   bool `json:"operatorConnected"`
}
type usage struct {
	Calls   int64 `json:"calls"`
	Settled int64 `json:"settledMicros"`
	Holds   int64 `json:"holdsMicros"`
}

// Supplied during the approved window by the authenticated operator, never
// generated by the UI. Local is an independent, as-of reconciliation receipt.
type mandate struct {
	Version string `json:"version"`
	window
	Owner        uint32 `json:"owner_uid"`
	Group        uint32 `json:"private_gid"`
	Service      uint32 `json:"service_uid"`
	ServiceGroup uint32 `json:"service_gid"`
	Operator     string `json:"operator_sha256"`
	Signer       string `json:"start_public_key"`
	Observer     string `json:"observer_sha256"`
	Approval     string `json:"approval_sha256"`
	Evidence     string `json:"evidence_sha256"`
	Checked      int64  `json:"checked_utc_ms"`
	Local        usage  `json:"local"`
	Gates        gates  `json:"gates"`
}

func (m mandate) matches(a approval, hash string) bool {
	return m.Version == "gelt-observer-operator/v1" && opaque.MatchString(m.Run) &&
		m.From == a.From.UnixMilli() && m.Until == a.Until.UnixMilli() &&
		m.Owner > 0 && m.Owner < 1<<31 && m.Group > 0 && m.Group < 1<<31 &&
		m.Service > 0 && m.Service < 1<<31 && m.ServiceGroup > 0 && m.ServiceGroup < 1<<31 &&
		m.Owner != m.Service && m.Group != m.ServiceGroup &&
		validSHA(m.Operator) && validSHA(m.Signer) && m.Observer == a.Binary && m.Approval == hash && m.Evidence == a.Evidence &&
		m.Checked >= m.From && m.Checked < m.From+startCutoff &&
		m.Local.Settled == a.Prior && m.Local.Holds == 0 &&
		m.Local.Calls >= 0 && m.Local.Calls < 1<<53 && (m.Local.Settled == 0 || m.Local.Calls > 0) &&
		m.Gates == (gates{true, true, true, true, true, true, true, true, true})
}

type projection struct {
	Count   int     `json:"observations"`
	Slots   []int64 `json:"slots"`
	Last    int64   `json:"lastSlot"`
	Hash    *string `json:"lastHash"`
	Receipt *string `json:"receipt"`
}

type budget struct {
	LocalAsOf int64  `json:"localAsOf"`
	Month     string `json:"month"`
	Local     usage  `json:"local"`
	Run       usage  `json:"run"`
}

type proof struct {
	Reason        string `json:"reason"`
	Triggered     int64  `json:"triggeredAt"`
	Verified      int64  `json:"verifiedAt"`
	Inactive      bool   `json:"threeInactive"`
	Empty         bool   `json:"noJobsOrProcesses"`
	Same          bool   `json:"unchangedInvocation"`
	Exits         bool   `json:"successfulExits"`
	Consumed      bool   `json:"consumed"`
	Attempted     bool   `json:"attempted"`
	Journal       bool   `json:"journalMatched"`
	Locked        bool   `json:"lockoutLatched"`
	Killed        bool   `json:"operatorKillLatched"`
	VerifiedState bool   `json:"stateVerified"`
}

type snapshot struct {
	Authority string `json:"authority"`
	Revision  string `json:"revision"`
	window
	Source   string      `json:"source"`
	AsOf     int64       `json:"asOf"`
	State    string      `json:"state"`
	Gates    gates       `json:"gates"`
	Evidence *projection `json:"evidence"`
	Budget   *budget     `json:"budget"`
	Stop     *proof      `json:"stop"`
}
