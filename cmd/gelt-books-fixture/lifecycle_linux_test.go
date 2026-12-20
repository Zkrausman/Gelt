package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"gelt/internal/books"
)

func TestScopedPause(t *testing.T) {
	j := journal(t)
	requests := twoBooks(t, j, 4*books.Ticket)
	for _, e := range requests {
		_, _, err := j.Evaluate(e)
		check(t, err)
	}
	before := read(t, j)
	x := books.PauseCommand{Strategy: books.Fixed, ConfigSHA256: books.FixedDigest, Generation: 3, At: before.Clock}
	for _, bad := range []books.PauseCommand{
		{Strategy: momentum, ConfigSHA256: x.ConfigSHA256, Generation: 3, At: start.AddDate(1, 0, 0)},
		{Strategy: x.Strategy, ConfigSHA256: x.ConfigSHA256, Generation: 2, At: start.AddDate(1, 0, 0)},
		{Strategy: x.Strategy, ConfigSHA256: x.ConfigSHA256, Generation: 3, At: start},
	} {
		_, err := j.PauseStrategy(bad)
		held(t, err)
	}
	wrong := books.Journal{Dir: j.Dir, Account: "wrong"}
	_, err := wrong.PauseStrategy(x)
	held(t, err)
	alias := books.Journal{Dir: filepath.Join(t.TempDir(), "alias"), Account: j.Account}
	check(t, os.Symlink(j.Dir, alias.Dir))
	_, err = alias.PauseStrategy(x)
	held(t, err)
	if !reflect.DeepEqual(before, read(t, j)) {
		t.Fatal("rejected pause changed journal")
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			r, err := j.PauseStrategy(x)
			if err != nil || r.Generation != 4 || r.From != books.Allocated || r.To != r.From || r.Source != books.ManualPause {
				t.Error(r, err)
			}
		})
	}
	wg.Wait()
	j = books.Journal{Dir: j.Dir, Account: j.Account}
	after := read(t, j)
	if len(after.Transitions) != 7 || !after.Books[books.Fixed].Paused || !reflect.DeepEqual(before.Books[momentum], after.Books[momentum]) || after.Clock != before.Clock || after.Conflict {
		t.Fatal("scope or replay failure")
	}
	held(t, j.Pause(books.Fixed, false))
	stale := x
	stale.At = stale.At.AddDate(1, 0, 0)
	_, err = j.PauseStrategy(stale)
	held(t, err)
	if !reflect.DeepEqual(after, read(t, j)) {
		t.Fatal("stale command changed account")
	}
	if grant(t, j, allocationSample(4, 0)).Strategy != momentum {
		t.Fatal("sibling blocked")
	}
	check(t, j.Stop())
	r, err := j.PauseStrategy(x)
	check(t, err)
	if !reflect.DeepEqual(r, after.Transitions[6]) {
		t.Fatal("lost original receipt")
	}
	_, err = j.Tick(allocationSample(5, 0))
	held(t, err)
	view, err := j.Lifecycle(start.AddDate(0, 0, 5))
	check(t, err)
	if !view.Stopped || !view.Rows[0].Manual || view.Rows[1].Manual || view.Rows[0].Stage != books.Allocated {
		t.Fatal(view)
	}
}

func TestPauseMissingJournal(t *testing.T) {
	j := journal(t)
	e := qualify(t, j)
	x := books.PauseCommand{Strategy: e.Strategy, ConfigSHA256: e.ConfigSHA256, Generation: e.Generation, At: e.At}
	path := filepath.Join(j.Dir, "synthetic-books.json")
	check(t, os.Rename(path, path+".held"))
	receipt, err := j.PauseStrategy(x)
	held(t, err)
	if !reflect.DeepEqual(receipt, books.Transition{}) {
		t.Fatal("receipt without persistence")
	}
	check(t, os.Rename(path+".held", path))
	check(t, j.Stop())
	_, err = j.PauseStrategy(x)
	held(t, err)
	s := read(t, j)
	if !s.Stopped || s.Books[momentum].Paused || len(s.Transitions) != 2 {
		t.Fatal("pause bypassed Stop")
	}
}

func TestLifecycleSample(t *testing.T) {
	j := journal(t)
	twoBooks(t, j, 4*books.Ticket)
	before := read(t, j)
	_, err := j.PauseStrategy(books.PauseCommand{Strategy: books.Fixed, ConfigSHA256: books.FixedDigest, Generation: 2, At: before.Clock})
	check(t, err)
	noon := start.Add(60 * time.Hour)
	x := allocationSample(2, 0)
	x.Allocate = ""
	x.At = noon.Add(time.Minute)
	for i := range x.Feed.Bars {
		b := &x.Feed.Bars[i]
		b.End = b.End.Add(12 * time.Hour)
		b.KnownAt = b.End
	}
	_, err = j.Tick(x)
	check(t, err)
	x.At = x.At.Add(time.Hour)
	x.Feed = books.Feed{}
	_, err = j.Tick(x)
	check(t, err)
	for _, age := range []time.Duration{0, 73 * time.Hour} {
		v, err := j.Lifecycle(x.At.Add(age))
		check(t, err)
		a, b := v.Rows[1], v.Rows[0]
		if a.Sample == nil || !a.Sample.Equal(noon) || b.Sample == nil || !b.Sample.Equal(start.Add(48*time.Hour)) ||
			age == 0 && a.Freshness != "gap" || age > 0 && a.Freshness != "stale" {
			t.Fatal(a, b)
		}
	}
}

func TestLifecycleExport(t *testing.T) {
	j := journal(t)
	view, err := lifecycleRun(j, packet(t))
	check(t, err)
	raw, err := json.Marshal(view)
	check(t, err)
	fixture, err := os.ReadFile("../../tests/research-browser/lifecycle.json")
	check(t, err)
	if !bytes.Equal(raw, bytes.TrimSpace(fixture)) {
		t.Fatal(string(raw))
	}
	j = journal(t)
	_, err = allocationRun(j, packet(t))
	check(t, err)
	view, err = j.Lifecycle(start.AddDate(0, 0, 8))
	check(t, err)
	row := view.Rows[0]
	if row.Stage != books.Paused || row.Manual || row.Reason != "drawdown" || row.Hosted != nil || row.Paper == nil || row.Paper.Net != -1403000 || row.Paper.Drawdown != 1403000 {
		t.Fatal(row)
	}
}
