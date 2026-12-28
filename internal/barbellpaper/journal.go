package barbellpaper

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"
)

const cycleFile = "cycle.json"

type tracked struct {
	Order           Order        `json:"order"`
	AckFill         string       `json:"ack_fill,omitempty"`
	Last            *observation `json:"last,omitempty"`
	CancelRequested bool         `json:"cancel_requested,omitempty"`
}

type cycle struct {
	Receipt   forward   `json:"receipt"`
	Before    snapshot  `json:"before"`
	Breaker   bool      `json:"breaker"`
	Flatten   bool      `json:"flatten,omitempty"`
	Orders    []tracked `json:"orders"`
	Confirmed time.Time `json:"confirmed_at,omitzero"`
	Pricing   *collars  `json:"pricing,omitempty"`
}

type envelope struct {
	Cycle  cycle  `json:"cycle"`
	Digest string `json:"sha256"`
}

// Pin the opened directory, including across atomic file replacement.
func lockDirectory(root *os.Root) (*os.File, error) {
	d, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(d.Fd()), syscall.LOCK_EX); err != nil {
		_ = d.Close()
		return nil, err
	}
	return d, nil
}

func syncDir(root *os.Root) error {
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}

const maxJournal = 4 << 20

func readLocal(root *os.Root, name string) ([]byte, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxJournal {
		return nil, errHold
	}
	raw, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
	if err != nil || int64(len(raw)) != info.Size() {
		return nil, errHold
	}
	return raw, nil
}

func replace(root *os.Root, name string, data []byte) error {
	if len(data) > maxJournal {
		return errHold
	}
	tmp := ".pending-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmp) }()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errHold
	}
	if err = root.Rename(tmp, name); err != nil {
		return err
	}
	return syncDir(root)
}

func (c cycle) digest() string {
	data, _ := json.Marshal(c)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (c cycle) save(root *os.Root) error {
	data, err := json.Marshal(envelope{c, c.digest()})
	if err != nil {
		return err
	}
	return replace(root, cycleFile, data)
}

func (c *cycle) record(root *os.Root, o Order) error {
	c.Orders = append(c.Orders, tracked{Order: o})
	return c.save(root)
}

// A missing legacy baseline, an orphan sleeve or a torn order cannot be
// repaired using the balances we are trying to verify.
func loadCycle(root *os.Root) (cycle, error) {
	var state envelope
	data, err := readLocal(root, cycleFile)
	if !errors.Is(err, os.ErrNotExist) {
		if err != nil || !canonical(data, &state) || state.Digest != state.Cycle.digest() || len(state.Cycle.Orders) == 0 {
			return cycle{}, errHold
		}
	}
	c := state.Cycle
	claims := map[string][]byte{}
	expected := map[string][]byte{}
	if len(c.Orders) > 0 {
		plan, err := planWith(c.Receipt, c.Before, c.Breaker, c.Pricing)
		if err != nil {
			return cycle{}, errHold
		}
		for _, intent := range plan.Intents {
			if intent.Order != nil {
				expected[intent.Order.ID], _ = json.Marshal(intent.Order)
			}
		}
	}
	for _, t := range c.Orders {
		if !c.Confirmed.IsZero() && (t.Last == nil || !t.Last.terminal()) {
			return cycle{}, errHold
		}
		raw, err := json.Marshal(t.Order)
		if err != nil || !bytes.Equal(raw, expected[t.Order.ID]) || t.Last != nil && !t.Last.valid(t.Order) {
			return cycle{}, errHold
		}
		delete(expected, t.Order.ID)
		marker, err := readLocal(root, t.Order.ID+".json")
		if err != nil || !bytes.Equal(marker, raw) {
			return cycle{}, errHold
		}
		if t.Order.Side == "buy" {
			claims[sleeveClaim(t.Order)] = raw
		}
	}
	for _, name := range []string{"etf-buy", "crypto-buy"} {
		raw, err := readLocal(root, name+".json")
		if errors.Is(err, os.ErrNotExist) && (claims[name] == nil || !c.Confirmed.IsZero()) {
			continue
		}
		if err != nil || !bytes.Equal(raw, claims[name]) {
			return cycle{}, errHold
		}
	}
	return c, nil
}

// A durable confirmation follows the fill journal and precedes every
// unlink. Restart can finish interrupted cleanup without another fill.
func (c cycle) release(root *os.Root) error {
	if c.Confirmed.IsZero() {
		return errHold
	}
	for _, t := range c.Orders {
		if t.Order.Side == "buy" {
			if err := root.Remove(sleeveClaim(t.Order) + ".json"); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return syncDir(root)
}

type fill struct {
	Key      string    `json:"idempotency_key"`
	Strategy string    `json:"strategy_id"`
	Symbol   string    `json:"symbol"`
	Bar      time.Time `json:"bar_utc"`
	Side     string    `json:"side"`
	Price    string    `json:"fill_price"`
	Fee      string    `json:"fee_bps"`
}

func appendFills(root *os.Root, fills []fill) error {
	if len(fills) == 0 {
		return nil
	}
	const name = "paper.jsonl"
	raw, err := readLocal(root, name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	seen := map[string]fill{}
	for line := range bytes.Lines(raw) {
		var f fill
		if !bytes.HasSuffix(line, []byte{'\n'}) || !canonical(line, &f) || !clientID.MatchString(f.Key) || seen[f.Key].Key != "" {
			return errHold
		}
		seen[f.Key] = f
	}
	for _, f := range fills {
		if prior, exists := seen[f.Key]; exists {
			if prior != f {
				return errHold
			}
			continue
		}
		data, err := json.Marshal(f)
		if err != nil {
			return err
		}
		raw = append(append(raw, data...), '\n')
		seen[f.Key] = f
	}
	return replace(root, name, raw)
}
