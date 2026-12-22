package shadowfleet

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

type event struct {
	Bars      []Bar
	Fills     []fill
	StateHash string
}

func (b *book) record(bars []Bar) (State, []byte, error) {
	s, f, err := b.step(bars)
	if err != nil {
		return State{}, nil, err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return State{}, nil, err
	}
	raw, err := json.Marshal(event{bars, f, fmt.Sprintf("%x", sha256.Sum256(data))})
	return s, append(raw, '\n'), err
}

func atomic(dir *os.Root, name string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err = dir.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return err
	}
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = dir.Rename(tmp, name); err != nil {
		return err
	}
	return syncDir(dir)
}

func syncDir(dir *os.Root) error {
	f, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return f.Sync()
}

// The ledger is authoritative. Replaying from inception also restores EMA
// seed, lag queues and breakout state. Never trust a cached snapshot as input.
func (b *book) recover(dir *os.Root) error {
	path := b.ID + ".jsonl"
	_, err := dir.Stat(b.ID + ".json")
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	flags := os.O_RDWR
	if os.IsNotExist(err) {
		flags |= os.O_CREATE
	}
	f, err := dir.OpenFile(path, flags, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err = syncDir(dir); err != nil {
		return err
	}
	r := bufio.NewReader(f)
	var offset int64
	for {
		line, e := r.ReadBytes('\n')
		if e == io.EOF {
			// Only an unterminated final write can be discarded.
			if len(line) > 0 {
				if e = f.Truncate(offset); e != nil {
					return e
				}
			}
			return f.Sync()
		}
		if e != nil {
			return e
		}
		var ev event
		if json.Unmarshal(line, &ev) != nil {
			return errors.New("invalid ledger")
		}
		next, want, e := b.record(ev.Bars)
		if e != nil || !bytes.Equal(line, want) {
			return errors.New("ledger or configuration mismatch")
		}
		b.State = next
		offset += int64(len(line))
	}
}

func (b *book) commit(dir *os.Root, bars []Bar) error {
	next, line, err := b.record(bars)
	if err != nil {
		return err
	}
	return b.appendRecord(dir, next, line)
}

func (b *book) appendRecord(dir *os.Root, next State, line []byte) error {
	f, err := dir.OpenFile(b.ID+".jsonl", os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(line); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	b.State = next
	return nil
}
