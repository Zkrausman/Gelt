package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strconv"
	"time"

	"gelt/internal/books"
	"gelt/internal/brk150/inventory"
	"gelt/internal/money"
	"gelt/pkg/backtest"
)

type smokeReceipt struct {
	SyntheticContractOnly                                 bool
	Qualification                                         backtest.QualificationReceipt
	DynamicEvidence                                       books.Evidence
	Comparator                                            books.Evidence
	BeforeVirtualExit, BeforePaperExit, AfterPause, Final books.LifecycleView
	Tier3                                                 string
	StopWhileEligible                                     books.LifecycleView
	Transitions                                           []books.Transition
	JournalSHA256                                         string
	CapUSD, CommittedUSD, OwnerFloorBTC                   money.Decimal
}

func smoke(packet []byte, out, diagnostics io.Writer) error {
	first, err := replay(packet)
	if err != nil {
		return err
	}
	second, err := replay(packet)
	if err != nil {
		return err
	}
	if !bytes.Equal(first, second) {
		return fmt.Errorf("replay drift: %w", books.ErrHold)
	}
	// Report accepted annotations once, without echoing caller-controlled text.
	var envelope map[string]json.RawMessage
	if err = json.Unmarshal(packet, &envelope); err != nil {
		return err
	}
	delete(envelope, "packet")
	if _, err = fmt.Fprintf(diagnostics, "synthetic fixture: accepted plan metadata, tape comment and packet envelope annotations (count=%d)\n", len(envelope)); err != nil {
		return err
	}
	_, err = out.Write(append(first, '\n'))
	return err
}

func replay(packet []byte) ([]byte, error) {
	r, err := qualifySmoke(packet)
	if err != nil {
		return nil, err
	}
	p, err := smokePlan(packet, r)
	if err != nil {
		return nil, err
	}
	result := smokeReceipt{SyntheticContractOnly: true, Qualification: r, DynamicEvidence: p.Approvals[0].Proof, Comparator: p.Approvals[1].Proof}
	for _, scenario := range []string{"stop", "floor", "paused grant", "lifecycle"} {
		dir, err := os.MkdirTemp("", "synthetic-smoke-*")
		if err != nil {
			return nil, err
		}
		j := books.Journal{Dir: dir, Account: "fixture"}
		runErr := exercise(j, p, scenario, &result)
		if err = os.RemoveAll(dir); err != nil {
			return nil, err
		}
		if runErr != nil {
			return nil, fmt.Errorf("%s: %w", scenario, runErr)
		}
	}
	return json.Marshal(result)
}

// Compare durable snapshots across each read-only M36 projection.
func project(j books.Journal) (books.LifecycleView, error) {
	s, err := j.Read()
	if err != nil {
		return books.LifecycleView{}, err
	}
	v, err := j.Lifecycle(s.Clock)
	if err != nil {
		return v, err
	}
	after, err := j.Read()
	if err != nil || !reflect.DeepEqual(s, after) || v.Schema != "gelt.synthetic.lifecycle.v1" || len(v.Rows) != 2 ||
		v.Rows[0].Strategy != books.Fixed || v.Rows[1].Strategy != momentum || v.Stopped != s.Stopped {
		return v, books.ErrHold
	}
	for _, row := range v.Rows {
		b := s.Books[row.Strategy]
		if row.Hosted != nil || row.Manual != b.Paused || row.Stage != b.Allocation.Stage || row.Generation != b.Allocation.Generation {
			return v, books.ErrHold
		}
	}
	return v, nil
}

func advance(j books.Journal, p books.Plan, generation int, source, target string, at time.Time) error {
	for _, a := range p.Approvals {
		e := books.Evaluation{Strategy: a.Strategy, ConfigSHA256: a.ConfigSHA256, Generation: generation, Source: source, At: at, Position: position(0)}
		t, _, err := j.Evaluate(e)
		if err != nil || t.To != target || t.Generation != generation+1 || t.Strategy != a.Strategy {
			return fmt.Errorf("advance %s to %s: %w", a.Strategy, target, books.ErrHold)
		}
	}
	return nil
}

func promote(j books.Journal, p books.Plan, r *smokeReceipt) error {
	if err := j.Init(p); err != nil {
		return err
	}
	for gen, to := range []string{books.Gated, books.Shadow} {
		if err := advance(j, p, gen, "backtest", to, start); err != nil {
			return err
		}
	}
	var at time.Time
	for _, day := range []int{0, 2} {
		x := allocationSample(day, 0)
		x.Allocate = ""
		if i, err := j.Tick(x); err != nil || i.ClientID != "" {
			return books.ErrHold
		}
		at = x.At.Add(time.Second)
		for n, a := range p.Approvals {
			run := p.Windows[day].Run
			v := books.VirtualFill{Strategy: a.Strategy, Run: run, Slot: x.At.Truncate(time.Hour), Side: "buy", Fee: 1000,
				Execution: books.Execution{ID: a.Strategy + run, At: at, Qty: 200000 + int64(n)*1000, USD: books.Ticket}}
			if day == 2 {
				v.Side = "sell"
				v.USD = 10_200_000 + int64(n)*51000
			}
			if err := j.Simulate(v); err != nil {
				return err
			}
		}
		if day == 0 {
			view, err := project(j)
			if err != nil {
				return err
			}
			for _, row := range view.Rows {
				if row.Paper != nil || row.Virtual != nil {
					return books.ErrHold
				}
			}
			r.BeforeVirtualExit = view
		}
	}
	return advance(j, p, 2, books.Virtual, books.Allocated, at)
}

func exercise(j books.Journal, p books.Plan, scenario string, r *smokeReceipt) error {
	if err := promote(j, p, r); err != nil {
		return fmt.Errorf("promotion: %w", err)
	}
	s, err := j.Read()
	if err != nil || len(s.Transitions) != 6 || s.Committed != 0 || s.Conflict || s.Stopped || len(s.Books) != 2 {
		return books.ErrHold
	}
	for n, a := range p.Approvals {
		b := s.Books[a.Strategy]
		if b.Paused || b.Allocation.Stage != books.Allocated || b.Allocation.Reserved != 2*books.Ticket || b.Approval.Proof != a.Proof ||
			b.Virtual.Realized != 198000+int64(n)*51000 || b.Virtual.Qty != 0 || b.Virtual.Cash != a.Initial+b.Virtual.Realized ||
			b.Paper != (books.Balance{Initial: a.Initial, Cash: a.Initial}) {
			return books.ErrHold
		}
	}
	switch scenario {
	case "stop":
		if err = j.Stop(); err != nil {
			return err
		}
		s.Stopped = true
		for _, a := range p.Approvals {
			x := allocationSample(4, 0)
			x.Allocate = a.Strategy
			if i, e := j.Tick(x); e != books.ErrHold || i.ClientID != "" {
				return books.ErrHold
			}
		}
		after, e := j.Read()
		if e != nil || !reflect.DeepEqual(s, after) {
			return books.ErrHold
		}
		r.StopWhileEligible, err = project(j)
		return err
	case "floor":
		x := allocationSample(4, -1)
		i, e := j.Tick(x)
		after, readErr := j.Read()
		if e != books.ErrHold || i.ClientID != "" || readErr != nil || !after.Conflict || after.Committed != 0 || len(after.Orders) != 0 {
			return books.ErrHold
		}
		return nil
	}
	pause := books.PauseCommand{Strategy: books.Fixed, ConfigSHA256: books.FixedDigest, Generation: 3, At: s.Clock}
	t, err := j.PauseStrategy(pause)
	if err != nil || t.Source != books.ManualPause {
		return books.ErrHold
	}
	paused, err := j.Read()
	if err != nil || !paused.Books[books.Fixed].Paused || !reflect.DeepEqual(s.Books[momentum], paused.Books[momentum]) {
		return books.ErrHold
	}
	if scenario == "paused grant" {
		x := allocationSample(4, 0)
		x.Allocate = books.Fixed
		i, e := j.Tick(x)
		after, readErr := j.Read()
		if e != nil || i.ClientID != "" || readErr != nil || len(after.Orders) != 0 || after.Committed != 0 || !reflect.DeepEqual(after.Books, paused.Books) {
			return books.ErrHold
		}
		return nil
	}
	r.AfterPause, err = project(j)
	if err != nil {
		return err
	}
	return paperTrips(j, paused, r)
}

// Books persist integer micro-USD and billionths of BTC. Convert at the
// boundary without rounding an unrepresentable fixture value into range.
func units(value money.Decimal, scale int64) (int64, error) {
	n, err := strconv.ParseInt(value.Mul(money.Int(scale)).String(), 10, 64)
	return n, err
}

func paperTrips(j books.Journal, paused books.State, r *smokeReceipt) error {
	floor := money.MustParse("0.000207247")
	if money.Int(inventory.Floor).Quo(money.Int(1e9)) != floor {
		return books.ErrHold
	}
	r.OwnerFloorBTC = floor
	r.CapUSD = money.Int(paused.Cap).Quo(money.Int(1e6))
	if r.CapUSD != money.Int(40) {
		return books.ErrHold
	}
	qty := money.MustParse("0.000166667")
	q, err := units(qty, 1e9)
	if err != nil {
		return err
	}
	var managed int64
	var net money.Decimal
	for n, proceeds := range []string{"10", "20", "10", "8"} {
		day := 4 + n
		x := allocationSample(day, managed)
		for k, bar := range x.Feed.Bars {
			if bar.End.Equal(start.AddDate(0, 0, 6)) {
				x.Feed.Bars[k].Close = 60000
			}
			if bar.End.Equal(start.AddDate(0, 0, 7)) {
				x.Feed.Bars[k].Close = 50000
			}
		}
		i, err := j.Tick(x)
		if err != nil || i.ClientID == "" || i.Strategy != momentum || i.ConfigSHA256 != pin {
			return fmt.Errorf("day %d grant: %w", day, books.ErrHold)
		}
		usd := money.MustParse(proceeds)
		gross, err := units(usd, 1e6)
		if err != nil {
			return err
		}
		var fee int64
		if n%2 == 0 {
			if i.Side != "buy" || i.Notional != "10.00" {
				return books.ErrHold
			}
			managed = q
			r.CommittedUSD = r.CommittedUSD.Add(usd)
		} else {
			sell, err := money.Parse(i.Qty)
			if err != nil || i.Side != "sell" || sell != qty || money.Int(x.Before.Available).Quo(money.Int(1e9)).Sub(sell) != floor {
				return books.ErrHold
			}
			managed = 0
			fee = 1001
			net = net.Add(usd.Sub(money.Int(10)).Sub(money.MustParse("0.001001")))
		}
		scan := settlement(i, q, gross, managed, fee)
		if err = j.Reconcile(scan); err != nil {
			return fmt.Errorf("day %d settle: %w", day, err)
		}
		s, err := j.Read()
		if err != nil {
			return err
		}
		b := s.Books[momentum]
		if s.Conflict || s.Stopped || len(s.Orders) != n+1 || !reflect.DeepEqual(s.Books[books.Fixed], paused.Books[books.Fixed]) ||
			s.Cap != paused.Cap || b.Paper.Cash != b.Paper.Initial+b.Paper.Realized-b.Paper.Basis ||
			b.Virtual != paused.Books[momentum].Virtual || b.Paper.Qty != managed || money.Int(b.Paper.Realized).Quo(money.Int(1e6)) != net ||
			money.Int(s.Committed).Quo(money.Int(1e6)) != r.CommittedUSD || s.Committed+b.Allocation.Reserved+paused.Books[books.Fixed].Allocation.Reserved != paused.Cap {
			return fmt.Errorf("day %d isolation: %w", day, books.ErrHold)
		}
		if n == 0 {
			r.BeforePaperExit, err = project(j)
			if err != nil || r.BeforePaperExit.Rows[1].Paper != nil {
				return books.ErrHold
			}
		}
		if n == 1 {
			e := books.Evaluation{Strategy: momentum, ConfigSHA256: pin, At: s.Clock, Generation: 3, Position: position(0), Source: books.SyntheticPaper}
			_, reason, held := j.Evaluate(e)
			after, readErr := j.Read()
			if held != books.ErrHold || reason != "no advancement beyond Paper" || readErr != nil || !reflect.DeepEqual(s, after) || b.Allocation.Paper.ClosedNet != 9_998_999 {
				return books.ErrHold
			}
			r.Tier3 = reason
		}
	}
	demoted, err := j.Read()
	if err != nil || demoted.Books[momentum].Allocation.Stage != books.Paused || demoted.Stopped {
		return books.ErrHold
	}
	if err = j.Stop(); err != nil {
		return err
	}
	demoted.Stopped = true
	s, err := j.Read()
	if err != nil || !reflect.DeepEqual(s, demoted) || len(s.Transitions) != 8 || s.Transitions[7].Breach != "drawdown" || s.Transitions[7].Strategy != momentum || s.Transitions[7].To != books.Paused {
		return books.ErrHold
	}
	r.Transitions = s.Transitions
	r.Final, err = project(j)
	if err != nil {
		return err
	}
	a, b := r.Final.Rows[0], r.Final.Rows[1]
	if !r.Final.Stopped || !a.Manual || b.Manual || a.Paper != nil || a.Virtual == nil || a.Virtual.Net != 249000 || b.Virtual == nil || b.Virtual.Net != 198000 || b.Paper == nil || b.Paper.Net != 7_997_998 || b.Paper.Drawdown != 2_001_001 || b.Reason != "drawdown" {
		return books.ErrHold
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	r.JournalSHA256 = fmt.Sprintf("%x", sha256.Sum256(raw))
	return nil
}
