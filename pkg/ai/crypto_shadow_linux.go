package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"runtime/debug"
	"time"

	"gelt/pkg/broker"
	"gelt/pkg/shadow"
)

const (
	shadowStateRoot     = "/var/lib/gelt-crypto-shadow"
	shadowApprovalPath  = "/etc/gelt-crypto-shadow/approval.json"
	shadowCredentialDir = "/run/credentials/gelt-crypto-shadow.service/"
	shadowReadDeadline  = 80 * time.Second
	shadowMaxAge        = 2 * time.Minute
)

var errShadowApproval = errors.New("missing or invalid paper shadow approval")

// All dependency substitution is package-private. In particular, the binary
// accepts no endpoint, state path, credential, clock or transport flags.
type cryptoShadowCommand struct {
	root, approvalPath, revision string
	checkRelease                 func(string) bool
	checkWatch                   func(observerApproval) bool
	request                      func() (bool, bool)
	observing                    bool
	now                          func() time.Time
	account                      func(context.Context, string, broker.CryptoShadowGuard) (broker.PaperAccountSnapshot, error)
	bars                         func(broker.CryptoShadowGuard) cryptoBarReader
}

// CryptoShadowMain runs the Linux observer and its campaign guard. It never reads .env,
// inherits an API client, initializes an order adapter or dispatches a model.
func CryptoShadowMain(args []string, out io.Writer) int {
	cmd := cryptoShadowCommand{
		root: shadowStateRoot, approvalPath: shadowApprovalPath, revision: shadowRevision(),
		checkRelease: observerRelease, checkWatch: liveCampaign, request: ownerRequest, now: time.Now, account: readShadowAccount,
		bars: func(g broker.CryptoShadowGuard) cryptoBarReader { return g.ReadCryptoBars },
	}
	return cmd.execute(args, out)
}

func shadowRevision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	var rev string
	var clean bool
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			rev = setting.Value
		case "vcs.modified":
			clean = setting.Value == "false"
		}
	}
	if !clean {
		return ""
	}
	return rev
}

func readShadowAccount(ctx context.Context, base string, guard broker.CryptoShadowGuard) (broker.PaperAccountSnapshot, error) {
	reader, err := broker.NewPaperAccountReader(base)
	if err != nil {
		return broker.PaperAccountSnapshot{}, errCryptoMode
	}
	key, err := shadowPrivateInput(shadowCredentialDir+"paper-key", 256)
	if err != nil {
		return broker.PaperAccountSnapshot{}, errCryptoInput
	}
	secret, err := shadowPrivateInput(shadowCredentialDir+"paper-secret", 256)
	if err != nil {
		return broker.PaperAccountSnapshot{}, errCryptoInput
	}
	return reader.ReadFlatCryptoAccount(ctx, string(key), string(secret), guard)
}

func (c cryptoShadowCommand) execute(args []string, out io.Writer) int {
	logger := slog.New(slog.NewJSONHandler(out, nil))
	if len(args) != 1 {
		logger.Error("usage", "arguments", "--prepare | --paper-observe | --kill-switch | --campaign-watch")
		return 2
	}
	r := cryptoRunner{paper: shadow.NewStore(filepath.Join(c.root, "paper"), ""), now: c.now}
	ctx, cancel := context.WithTimeout(context.Background(), shadowReadDeadline)
	defer cancel()
	var err error
	var receipt shadowReceipt
	var result string
	switch args[0] {
	case "--prepare":
		result = "prepared"
		err = c.prepare(ctx, r)
	case "--kill-switch":
		result = "halt_latched"
		err = c.manualHalt(r)
	case "--campaign-watch":
		result = "halt_latched"
		err = c.watchCampaign(ctx, r, c.request, notifyManager)
	case "--paper-observe":
		c.observing = true
		result = "observed"
		receipt, err = c.observe(ctx, r)
	default:
		logger.Error("usage", "arguments", "--prepare | --paper-observe | --kill-switch | --campaign-watch")
		return 2
	}
	if err != nil {
		reason := "state_unavailable"
		switch {
		case errors.Is(err, errCryptoRepeat):
			logger.Info("already_recorded", "revision", c.revision)
			return 0
		case errors.Is(err, errShadowApproval):
			reason = "approval_unavailable"
		case errors.Is(err, errCryptoBudget):
			reason = "budget_unavailable"
		case errors.Is(err, errCryptoInput):
			reason = "observation_unavailable"
		case errors.Is(err, errCryptoControl):
			reason = "state_unavailable_or_halted"
		}
		logger.Error("blocked", "reason", reason, "revision", c.revision)
		return 1
	}
	if result == "observed" {
		logger.Info(result, "revision", c.revision, "slot_end_utc", receipt.SlotEnd, "pairs", 2,
			"account", "flat_paper", "source", "alpaca_us_5min", "rights", "unverified",
			"btc_received_utc", receipt.BTCReceived, "eth_received_utc", receipt.ETHReceived)
	} else {
		logger.Info(result, "revision", c.revision)
	}
	return 0
}

// Retain a private receipt in the same commit as the monotone decision.
// A crash after commit may lose stdout. A later invocation never republishes.
type shadowReceipt struct {
	KnownLocal  int64       `json:"known_local_microusd"`
	Incremental int64       `json:"incremental_spend_microusd"`
	External    string      `json:"external_exposure"`
	Revision    string      `json:"revision"`
	SlotEnd     time.Time   `json:"slot_end_utc"`
	Started     time.Time   `json:"started_utc"`
	FlatAt      time.Time   `json:"paper_flat_utc"`
	BTCReceived time.Time   `json:"btc_received_utc"`
	ETHReceived time.Time   `json:"eth_received_utc"`
	Collected   time.Time   `json:"collected_utc"`
	Admitted    time.Time   `json:"admitted_utc"`
	BTC         json.Number `json:"btc_usd"`
	ETH         json.Number `json:"eth_usd"`
}

func (c cryptoShadowCommand) observe(ctx context.Context, r cryptoRunner) (shadowReceipt, error) {
	var zero shadowReceipt
	// The guard and admission use the same invocation-local UTC clock.
	// A reversal even within the slot invalidates all subsequent reads
	// and writes. Keep the independent stop path usable.
	ctx, invalidate := context.WithCancel(ctx)
	defer invalidate()
	var latest time.Time
	clock := c.now
	c.now = func() time.Time {
		at := clock().UTC()
		if at.Before(latest) {
			invalidate()
		}
		latest = at
		return at
	}
	start := c.now()
	a, err := c.approval(start)
	if err != nil {
		return zero, err
	}
	receipt := shadowReceipt{Revision: c.revision, Started: start, SlotEnd: start.Truncate(cryptoStep)}
	// Never recover AI receipts. Even a fully recorded liability or a
	// duplicate must pass the zero-activity check before credential access.
	if err := c.admit(ctx, r, a, &receipt, false); err != nil {
		return zero, err
	}
	// Bound in-flight reads as well as rejecting any new request after
	// expiry or revocation, even inside the three-GET account sequence.
	readCtx, cancel := context.WithTimeout(ctx, a.Until.Sub(c.now().UTC()))
	defer cancel()
	var checked time.Time
	guard := broker.CryptoShadowGuard{
		Now: c.now,
		Check: func() error {
			var err error
			checked, err = c.checkRead(readCtx, r, a, start, receipt.SlotEnd)
			return err
		},
		AccountID: a.Account, Equity: a.Equity,
	}
	if err := guard.Check(); err != nil {
		return zero, err
	}
	account, err := c.account(readCtx, a.PaperBase, guard)
	// A confirmed contradiction of the reviewed flat baseline requires
	// operator reconciliation. A later healthy read cannot clear the halt.
	if errors.Is(err, broker.ErrPaperAccountNotFlat) || (err == nil &&
		(!validCryptoAccount(account) || account.ID != a.Account || account.Equity != a.Equity)) {
		if !c.checkJournal(a) {
			return zero, errCryptoControl
		}
		return zero, errors.Join(errCryptoControl, r.latch("reconciliation_unhealthy"))
	}
	if clearErr := c.finishAccountCheck(ctx, r, a); clearErr != nil {
		return zero, clearErr
	}
	if err != nil {
		return zero, errCryptoInput
	}
	receipt.FlatAt = c.now().UTC()
	if receipt.FlatAt.Before(start) {
		return zero, errCryptoInput
	}
	if err := guard.Check(); err != nil {
		return zero, err
	}
	read := c.bars(guard)
	btcStart := latest
	btc, err := readCryptoBar(readCtx, read, "BTC/USD", receipt.SlotEnd, shadowMaxAge)
	if err != nil || btc.Started.Before(btcStart) || btc.Started.After(checked) || btc.Receipts[0].Before(checked) {
		return zero, errCryptoInput
	}
	latest = btc.AsOf
	if err := guard.Check(); err != nil {
		return zero, err
	}
	ethStart := latest
	eth, err := readCryptoBar(readCtx, read, "ETH/USD", receipt.SlotEnd, shadowMaxAge)
	if err != nil || eth.Started.Before(ethStart) || eth.Started.After(checked) || eth.Receipts[0].Before(checked) {
		return zero, errCryptoInput
	}
	latest = eth.AsOf
	receipt.Collected = c.now()
	receipt.BTC, receipt.ETH = btc.Bars[0].Close, eth.Bars[0].Close
	receipt.BTCReceived, receipt.ETHReceived = btc.Receipts[0], eth.Receipts[0]
	// A stop can complete during any read. Recheck every durable gate under
	// both locks before atomically publishing the paired slot.
	if err := c.admit(ctx, r, a, &receipt, true); err != nil {
		return zero, err
	}
	return receipt, nil
}
