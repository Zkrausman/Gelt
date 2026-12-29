package barbellpaper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"gelt/internal/money"
)

// RecoveryReport is synthetic evidence only. No journal path or order
// source can be supplied by a caller. A failed run returns no partial proof.
type RecoveryReport struct {
	Schema        string          `json:"schema"`
	Locked        bool            `json:"tier3_locked"`
	Route         string          `json:"route"`
	Qualification string          `json:"qualification"`
	Floor         string          `json:"owner_btc_floor"`
	Drift         string          `json:"accounting_drift_usd"`
	Cycles        []recoveryClose `json:"cycles"`
	Refused       []string        `json:"refused"`
	DustDeferred  int             `json:"dust_deferred"`
}

type recoveryClose struct {
	Name      string `json:"name"`
	Orders    int    `json:"orders"`
	Fills     int    `json:"fills"`
	Cash      string `json:"virtual_cash"`
	Equity    string `json:"virtual_equity"`
	Fees      string `json:"fees_paid_usd"`
	BTC       string `json:"total_btc"`
	Available string `json:"available_btc"`
}

type matrixOrder struct {
	symbol, side, status, qty, price, fee string
}

// The account cash, remaining basis, net units and fees are independent
// expectations, never copied from the publisher or its settlement helpers.
type matrixCase struct {
	name                     string
	gld, btc                 bool
	orders                   []matrixOrder
	cash, units, basis, fees string
}

func matrixTracks() [][]matrixCase {
	zero := func(side, status string) matrixOrder {
		return matrixOrder{"BTC/USD", side, status, "0", "0", "0"}
	}
	return [][]matrixCase{
		{
			{"mixed", true, true, []matrixOrder{{"GLD", "buy", "filled", "1", "225", "0"}, zero("buy", "rejected")}, "99755.00", "0", "0.00", "0.00"},
			{"expired_buy", true, true, []matrixOrder{zero("buy", "expired")}, "99755.00", "0", "0.00", "0.00"},
			{"rejected_buy", true, true, []matrixOrder{zero("buy", "rejected")}, "99755.00", "0", "0.00", "0.00"},
			{"canceled_buy", true, true, []matrixOrder{{"BTC/USD", "buy", "canceled", "0.00009", "100000", "25"}}, "99746.00", "0.000089775", "8.9775", "0.0225"},
		},
		{
			{"fund_btc", false, true, []matrixOrder{{"BTC/USD", "buy", "filled", "0.00225", "100000", "0"}}, "99755.00", "0.00225", "225.00", "0.00"},
			{"expired_sell", false, false, []matrixOrder{zero("sell", "expired")}, "99755.00", "0.00225", "225.00", "0.00"},
			{"rejected_sell", false, false, []matrixOrder{zero("sell", "rejected")}, "99755.00", "0.00225", "225.00", "0.00"},
			{"canceled_sell", false, false, []matrixOrder{{"BTC/USD", "sell", "canceled", "0.00216", "100000", "25"}}, "99970.46", "0.00009", "9.00", "0.54"},
		},
	}
}

var errMatrix = errors.New("synthetic recovery invariant failed")

// VerifyRecoveryMatrix uses the simulator's private script RoundTripper.
// Only GET fixtures for existing synthetic IDs are provided. An attempted
// submit, cancellation, unexpected lookup or unused reply fails the run.
func VerifyRecoveryMatrix(ctx context.Context, raw []byte) (RecoveryReport, error) {
	var selector struct {
		Schema string `json:"schema"`
		Locked bool   `json:"tier3_locked"`
		Lookup string `json:"mock_lookup_prefix"`
	}
	if len(raw) > 4096 || !canonical(raw, &selector) || selector.Schema != "gelt.synthetic.recovery_matrix.v1" ||
		!selector.Locked || !strings.HasPrefix(selector.Lookup, origin+"/") {
		return RecoveryReport{}, errMatrix
	}
	report := RecoveryReport{Schema: "gelt.synthetic.recovery.v1", Locked: true, Route: "ROUTE_SHADOW_ONLY",
		Qualification: "NOT_QUALIFIED", Floor: OwnerBTCFloor}
	if OwnerBTCFloor != "0.000207247" || origin != "https://paper-api.alpaca.markets" {
		return RecoveryReport{}, errMatrix
	}
	for _, track := range matrixTracks() {
		if err := report.track(ctx, selector.Lookup, track); err != nil {
			return RecoveryReport{}, err
		}
	}
	if ctx.Err() != nil {
		return RecoveryReport{}, errMatrix
	}
	return report, nil
}

type matrixJournal struct {
	root         *os.Root
	lookup       string
	account      snapshot
	budget       publishedBudget
	evidence     safetyEvidence
	paper        []byte
	firstHistory []byte
	report       *RecoveryReport
}

func (report *RecoveryReport) track(ctx context.Context, lookup string, cases []matrixCase) (err error) {
	dir, err := os.MkdirTemp("", "gelt-recovery-")
	if err != nil {
		return errMatrix
	}
	defer func() {
		if os.RemoveAll(dir) != nil {
			err = errMatrix
		}
	}()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return errMatrix
	}
	defer func() {
		if root.Close() != nil {
			err = errMatrix
		}
	}()
	if info, err := root.Stat("."); err != nil || info.Mode() != os.ModeDir|0700 {
		return errMatrix
	}
	j := matrixJournal{root: root, lookup: lookup, report: report, evidence: safetyEvidence{Locked: true},
		account: snapshot{At: time.Date(2025, 7, 7, 14, 0, 0, 0, time.UTC), Cash: "99980.00", Equity: "100000.00",
			Positions: []position{{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "100000.000000000"}}},
		budget: publishedBudget{SleeveBudget: SleeveBudget{InitialUSD: "500.00", RealizedPnLUSD: "0.00",
			FeesPaidUSD: "0.00", Positions: []SleevePosition{}}}}
	if root.WriteFile(budgetFile, publicationJSON(j.budget), 0600) != nil {
		return errMatrix
	}
	for _, tc := range cases {
		if err := j.step(ctx, tc); err != nil {
			return fmt.Errorf("%s: %w", tc.name, err)
		}
	}
	return j.dust(ctx, cases[len(cases)-1].gld)
}

// Each cycle consumes the previous durable budget through the planner's
// projection. The opening snapshot includes the owner's separate units.
func (j *matrixJournal) inputs(gld, btc bool) (forward, accountFixture, error) {
	bar := j.account.At.Truncate(24 * time.Hour)
	dates, err := sessions(bar)
	if err != nil || len(dates) < 60 || !nyseOpen(j.account.At) {
		return forward{}, accountFixture{}, errMatrix
	}
	f := forward{Schema: "gelt.barbell.forward.v1", CryptoSHA: strings.Repeat("1", 64), ETFSHA: strings.Repeat("2", 64),
		Strategy: cappedCore, Mode: "invvol", State: "active", AsOf: bar, Locked: true,
		Route: "ROUTE_SHADOW_ONLY", Status: "NOT_QUALIFIED", Equity: "500.00", Reserve: "50.00",
		ETF: "225.00", Crypto: "225.00", MaxDD: "0.000000", Bars: 90, ETFBars: 60,
		CryptoFirst: bar.AddDate(0, 0, -90), ETFFirst: dates[len(dates)-60].Truncate(24 * time.Hour)}
	if gld {
		f.ETFHeld = "GLD"
	}
	if btc {
		f.CryptoHeld = "BTC/USD"
	}
	raw, err := publicationFile(j.root, budgetFile)
	if err != nil || !bytes.Equal(raw, publicationJSON(j.budget)) {
		return f, accountFixture{}, errMatrix
	}
	data, err := PlanningBudget(raw)
	var b SleeveBudget
	if err != nil || !canonical(data, &b) {
		return f, accountFixture{}, errMatrix
	}
	return f, accountFixture{j.account, &b}, nil
}

func (j *matrixJournal) stage(ctx context.Context, tc matrixCase) ([]observation, error) {
	f, a, err := j.inputs(tc.gld, tc.btc)
	if err != nil {
		return nil, err
	}
	receipt, account := publicationJSON(f), publicationJSON(a)
	p, err := Reconcile(receipt, account)
	if err != nil || !p.Locked || p.Origin != origin || p.Breaker || p.Sleeve == nil || len(p.Intents) != len(tc.orders) {
		return nil, errors.New("unexpected opening plan")
	}
	var existing, terminal script
	var observations []observation
	for i, want := range tc.orders {
		o := p.Intents[i].Order
		if o == nil || o.Side != want.side || o.Symbol != want.symbol || !clientID.MatchString(o.ID) ||
			o.Side == "buy" && (o.Notional == nil || o.Notional.String() != "225.00") ||
			o.Side == "sell" && (o.Qty == nil || o.Qty.String() != "0.002250000" || !p.Intents[i].Priority) {
			return nil, errors.New("unexpected synthetic order")
		}
		// script.next checks the full operation and client ID before RoundTrip.
		url := j.lookup + o.ID
		obs := observation{acknowledgement{o.ID, o.Symbol, o.Side, "new"},
			fmt.Sprintf("11111111-2222-3333-4444-%012d", len(j.evidence.Orders)+i+1), "0", "0", "0", false}
		existing = append(existing, reply{URL: url, Code: 200, Body: publicationJSON(obs)})
		obs.Status, obs.Qty, obs.Price, obs.Fee = want.status, want.qty, want.price, want.fee
		terminal = append(terminal, reply{URL: url, Code: 200, Body: publicationJSON(obs)})
		observations = append(observations, obs)
	}
	var out bytes.Buffer
	var result struct {
		Plan Plan              `json:"plan"`
		Mock map[string]string `json:"mock_results"`
	}
	if Simulate(ctx, receipt, account, publicationJSON(existing), j.root.Name(), &out) != nil ||
		!canonical(out.Bytes(), &result) || !bytes.Equal(publicationJSON(result.Plan), publicationJSON(p)) ||
		len(result.Mock) != len(observations) {
		return nil, errors.New("mock lookup failed")
	}
	c, err := loadCycle(j.root)
	if err != nil || !c.Confirmed.IsZero() || len(c.Orders) != len(observations) {
		return nil, errors.New("missing pending cycle")
	}
	for i, obs := range observations {
		t := c.Orders[i]
		if result.Mock[obs.ID] != "existing" || t.Order.ID != obs.ID || t.Last == nil ||
			t.Last.Broker != obs.Broker || t.Last.Status != "new" {
			return nil, errors.New("unbound pending identity")
		}
		if obs.Side == "buy" {
			raw, err := publicationFile(j.root, sleeveClaim(t.Order)+".json")
			if err != nil || !bytes.Equal(raw, publicationJSON(t.Order)) {
				return nil, errors.New("missing buy claim")
			}
		}
	}
	if replace(j.root, "terminal.json", publicationJSON(terminal)) != nil {
		return nil, errMatrix
	}
	return observations, nil
}

// The synthetic account starts with 99980 free, of which 500 belongs
// to the sleeve. The other 99480 must never fund this strategy.
func (j *matrixJournal) expected(tc matrixCase) (snapshot, publishedBudget) {
	after := j.account
	after.At, after.Cash = after.At.Add(time.Minute), tc.cash
	units := money.MustParse(tc.units)
	total := money.MustParse("0.000207247").Add(units).Fixed(9)
	after.Positions = []position{{"BTC/USD", total, total, "100000.000000000"}}
	b := SleeveBudget{InitialUSD: "500.00", RealizedPnLUSD: "0.00", FeesPaidUSD: tc.fees, Positions: []SleevePosition{}}
	if tc.gld {
		after.Positions = append(after.Positions, position{"GLD", "1.000000000", "1.000000000", "225.000000000"})
		b.Positions = append(b.Positions, SleevePosition{"GLD", "1", "225.00"})
	}
	if !units.IsZero() {
		b.Positions = append(b.Positions, SleevePosition{"BTC/USD", tc.units, tc.basis})
	}
	fees := money.MustParse(tc.fees)
	after.Equity = money.Int(100000).Sub(fees).Fixed(2)
	cash := money.MustParse(tc.cash).Sub(money.Int(99480))
	return after, publishedBudget{b, dollars(cash), dollars(money.Int(500).Sub(fees))}
}

// Compare every byte including pending claims, permanent ID markers and
// evidence projections. A refused publish cannot leave a new artifact.
func matrixFiles(root *os.Root) (map[string]string, error) {
	dir, err := root.Open(".")
	if err != nil {
		return nil, errMatrix
	}
	names, err := dir.Readdirnames(-1)
	if closeErr := dir.Close(); err != nil || closeErr != nil {
		return nil, errMatrix
	}
	files := map[string]string{}
	for _, name := range names {
		data, err := publicationFile(root, name)
		if err != nil || data == nil {
			return nil, errMatrix
		}
		files[name] = string(data)
	}
	return files, nil
}

func (j *matrixJournal) refuse(ctx context.Context, reason, name string, bad []byte) error {
	good, err := publicationFile(j.root, name)
	if err != nil || len(good) == 0 || bytes.Equal(good, bad) || replace(j.root, name, bad) != nil {
		return errMatrix
	}
	old, err := j.root.Stat(budgetFile)
	if err != nil {
		return errMatrix
	}
	before, err := matrixFiles(j.root)
	if err != nil || before["crypto-buy.json"] == "" || before[budgetFile] != string(publicationJSON(j.budget)) {
		return errMatrix
	}
	pub, err := PublishFills(ctx, j.root)
	if !errors.Is(err, errHold) || pub != (Publication{}) || ctx.Err() != nil {
		return fmt.Errorf("%s: expected refusal", reason)
	}
	after, err := matrixFiles(j.root)
	if err != nil || !maps.Equal(before, after) {
		return fmt.Errorf("%s: refusal changed journal", reason)
	}
	current, err := j.root.Stat(budgetFile)
	if err != nil || !os.SameFile(old, current) {
		return fmt.Errorf("%s: refusal replaced budget", reason)
	}
	if replace(j.root, name, good) != nil {
		return errMatrix
	}
	j.report.Refused = append(j.report.Refused, reason)
	return nil
}

func (j *matrixJournal) faults(ctx context.Context, post snapshot) error {
	history, err := publicationFile(j.root, historyFile)
	var log publicationLog
	if err != nil || !canonical(history, &log) || len(log.Entries) != 3 || log.Digest != fingerprint(log.Entries) ||
		!bytes.Equal(j.firstHistory, publicationJSON(publicationLog{log.Entries[:1], fingerprint(log.Entries[:1])})) {
		return errMatrix
	}
	// Roll back to an actual earlier commit. Its digest and ledger are
	// valid, but two subsequent zero-fill receipts would disappear.
	log.Digest = strings.Repeat("0", 64)
	if len(j.paper) < 2 || j.paper[len(j.paper)-1] != '\n' {
		return errMatrix
	}
	raw, err := publicationFile(j.root, "terminal.json")
	var replies script
	var changed observation
	if err != nil || !canonical(raw, &replies) || len(replies) != 1 || !canonical(replies[0].Body, &changed) {
		return errMatrix
	}
	changed.Broker = "99999999-2222-3333-4444-555555555555"
	replies[0].Body = publicationJSON(changed)
	short := post
	short.Positions = slices.Clone(post.Positions)
	short.Positions[0].Available = "0.000207246"
	below := post
	below.Positions = slices.Clone(short.Positions)
	below.Positions[0].Qty = below.Positions[0].Available
	wrongCash := post
	wrongCash.Cash = "99746.000000000000000001"
	for _, fault := range []struct {
		reason, file string
		data         []byte
	}{
		{"stale_history", historyFile, j.firstHistory},
		{"corrupt_digest", historyFile, publicationJSON(log)},
		{"truncated_history", historyFile, history[:len(history)-1]},
		{"torn_fill", driftFile, j.paper[:len(j.paper)-2]},
		{"wrong_broker", "terminal.json", publicationJSON(replies)},
		{"short_total", "post.json", publicationJSON(below)},
		{"short_available", "post.json", publicationJSON(short)},
		{"cash_mismatch", "post.json", publicationJSON(wrongCash)},
	} {
		if err := j.refuse(ctx, fault.reason, fault.file, fault.data); err != nil {
			return err
		}
	}
	return nil
}

// Interrupt after durable confirmation, immediately before release. In
// particular a confirmed sell has a permanent ID marker, no buy claim.
func (j *matrixJournal) recover(ctx context.Context, obs []observation, after snapshot) (Publication, error) {
	reached := false
	_, err := publishFills(ctx, j.root, func(step string) error {
		if step == "before-release" {
			reached = true
			return errHold
		}
		return nil
	})
	if !errors.Is(err, errHold) || !reached {
		return Publication{}, errors.New("did not reach durable confirmation")
	}
	c, err := loadCycle(j.root)
	if err != nil || c.Confirmed != after.At || len(c.Orders) != len(obs) {
		return Publication{}, errors.New("missing confirmation")
	}
	for i, terminal := range obs {
		t := c.Orders[i]
		if t.Last == nil || *t.Last != terminal || t.Order.ID != terminal.ID {
			return Publication{}, errors.New("terminal identity mismatch")
		}
		if terminal.Side == "buy" {
			raw, err := publicationFile(j.root, sleeveClaim(t.Order)+".json")
			if err != nil || !bytes.Equal(raw, publicationJSON(t.Order)) {
				return Publication{}, errors.New("premature claim release")
			}
		}
	}
	pub, err := PublishFills(ctx, j.root)
	if err != nil {
		return Publication{}, errors.New("confirmed restart failed")
	}
	for _, name := range []string{"etf-buy.json", "crypto-buy.json"} {
		if _, err := j.root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			return Publication{}, errors.New("unreleased confirmed claim")
		}
	}
	files, err := matrixFiles(j.root)
	if err != nil {
		return Publication{}, err
	}
	again, err := PublishFills(ctx, j.root)
	if err != nil || !bytes.Equal(publicationJSON(pub), publicationJSON(again)) {
		return Publication{}, errors.New("replay changed summary")
	}
	replayed, err := matrixFiles(j.root)
	if err != nil || !maps.Equal(files, replayed) {
		return Publication{}, errors.New("replay changed journal")
	}
	return pub, nil
}

func (j *matrixJournal) step(ctx context.Context, tc matrixCase) error {
	obs, err := j.stage(ctx, tc)
	if err != nil {
		return err
	}
	after, next := j.expected(tc)
	if replace(j.root, "post.json", publicationJSON(after)) != nil {
		return errMatrix
	}
	if tc.name == "canceled_buy" {
		if err := j.faults(ctx, after); err != nil {
			return err
		}
	}
	prior, err := matrixFiles(j.root)
	if err != nil || prior[budgetFile] != string(publicationJSON(j.budget)) {
		return errMatrix
	}
	old, err := j.root.Stat(budgetFile)
	if err != nil {
		return errMatrix
	}
	pub, err := j.recover(ctx, obs, after)
	if err != nil {
		return err
	}
	files, err := matrixFiles(j.root)
	if err != nil || files[budgetFile] != string(publicationJSON(next)) {
		return errors.New("wrong committed budget")
	}
	for name, raw := range prior {
		if strings.HasPrefix(name, "bb-") && files[name] != raw {
			return errors.New("permanent marker changed")
		}
	}
	fills := 0
	for _, o := range obs {
		j.evidence.Orders = append(j.evidence.Orders, outcome{o.ID, o.Status, o.Qty})
		if o.Qty != "0" {
			fills++
			row := fill{o.ID, cappedCore, o.Symbol, j.account.At.Truncate(24 * time.Hour), o.Side, o.Price, o.Fee}
			j.paper = append(append(j.paper, publicationJSON(row)...), '\n')
		}
	}
	if fills == 0 {
		current, err := j.root.Stat(budgetFile)
		if err != nil || !os.SameFile(old, current) || prior[budgetFile] != files[budgetFile] || prior[driftFile] != files[driftFile] {
			return errors.New("zero fill replaced budget or changed fills")
		}
	}
	btc := after.Positions[0]
	total, okTotal := positionAmount(btc.Qty)
	free, okFree := positionAmount(btc.Available)
	net := money.MustParse(tc.units)
	if !okTotal || !okFree || total.Sub(net) != owner || free.Sub(net) != owner {
		return errors.New("owner inventory mismatch")
	}
	j.evidence.BTC = append(j.evidence.BTC, btcSample{after.At, btc.Qty, btc.Available})
	if files[driftFile] != string(j.paper) || files[safetyFile] != string(publicationJSON(j.evidence)) {
		return errors.New("incorrect outcomes, units or fill projection")
	}
	var history publicationLog
	if !canonical([]byte(files[historyFile]), &history) || history.Digest != fingerprint(history.Entries) ||
		len(history.Entries) != len(j.evidence.BTC) {
		return errors.New("invalid history")
	}
	last := history.Entries[len(history.Entries)-1]
	if last.BTC != j.evidence.BTC[len(j.evidence.BTC)-1] || !slices.Equal(last.Terminal, obs) || last.Opening != fingerprint(j.budget.SleeveBudget) ||
		last.Closing != fingerprint(next.SleeveBudget) || last.Account != fingerprint(after) ||
		!bytes.Equal(publicationJSON(last.Summary), publicationJSON(pub)) {
		return errors.New("unbound publication")
	}
	if j.firstHistory == nil {
		j.firstHistory = []byte(files[historyFile])
	}
	if !pub.Locked || pub.Breaker || pub.At != after.At || pub.Orders != len(obs) || pub.Fills != fills ||
		pub.SleeveBalances == nil || pub.InitialUSD != "500.00" || pub.RealizedPnLUSD != "0.00" ||
		pub.FeesPaidUSD != tc.fees || pub.VirtualCash != next.Cash || pub.VirtualEquity != next.Equity {
		return errors.New("incorrect settlement")
	}
	// Flat marks make remaining basis equal to market value. Compare exact
	// numbers before rendering cents. Never offset opposite per-cycle errors.
	value := money.MustParse(tc.units).Mul(money.Int(100000))
	if tc.gld {
		value = value.Add(money.Int(225))
	}
	cash, ok := cashBalance(pub.VirtualCash)
	equity, okEq := cashBalance(pub.VirtualEquity)
	fees, okFee := cashBalance(pub.FeesPaidUSD)
	if !ok || !okEq || !okFee || cash.Cmp(money.Int(50)) < 0 || pub.CostBasisUSD != dollars(value) ||
		pub.MarketValueUSD != dollars(value) || cash.Add(value) != equity {
		return errors.New("cash, basis or mark mismatch")
	}
	drift := equity.Add(fees).Sub(money.Int(500))
	if !drift.IsZero() {
		return errors.New("nonzero accounting drift")
	}
	j.report.Drift = drift.Fixed(2)
	j.report.Cycles = append(j.report.Cycles, recoveryClose{tc.name, pub.Orders, pub.Fills, pub.VirtualCash, pub.VirtualEquity,
		pub.FeesPaidUSD, btc.Qty, btc.Available})
	j.budget, j.account = next, after
	j.account.At = j.account.At.Add(24*time.Hour - time.Minute)
	return nil
}

func (j *matrixJournal) dust(ctx context.Context, gld bool) error {
	f, a, err := j.inputs(gld, false)
	if err != nil {
		return err
	}
	btc := a.Positions[0]
	total, ok := positionAmount(btc.Qty)
	free, okFree := positionAmount(btc.Available)
	units := total.Sub(owner)
	if !ok || !okFree || free.Sub(owner) != units || units.Sign() <= 0 || units.Mul(money.Int(100000)).Cmp(money.Int(10)) >= 0 {
		return errors.New("expected subminimum residual above owner floor")
	}
	before, err := matrixFiles(j.root)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	var result struct {
		Plan Plan              `json:"plan"`
		Mock map[string]string `json:"mock_results"`
	}
	if Simulate(ctx, publicationJSON(f), publicationJSON(a), publicationJSON(script{}), j.root.Name(), &out) != nil ||
		!canonical(out.Bytes(), &result) || !result.Plan.Locked || result.Plan.Origin != origin || len(result.Mock) != 0 ||
		len(result.Plan.Intents) != 1 || result.Plan.Sleeve == nil || result.Plan.Sleeve.VirtualEquity != j.budget.Equity {
		return errors.New("unexpected dust plan")
	}
	i := result.Plan.Intents[0]
	after, err := matrixFiles(j.root)
	if err != nil || !maps.Equal(before, after) || i.Symbol != "BTC/USD" || !i.Priority ||
		i.Deferred != "CRYPTO_MINIMUM" || i.Order != nil || i.Target.String() != "0.00" {
		return errors.New("dust exit not safely deferred")
	}
	j.report.DustDeferred++
	return nil
}
