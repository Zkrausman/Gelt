package main

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func store(t *testing.T, path string, create bool) *sql.DB {
	t.Helper()
	db, err := openStore(path, create)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
func TestDaily(t *testing.T) {
	for _, c := range []struct{ arg, want string }{{"above", breakout}, {"tie", cash}, {"below", cash}, {"unfinished", missing}, {"eth-outage", breakout}} {
		out, err := run([]string{c.arg})
		if err != nil {
			t.Fatal(err)
		}
		r := out.(receipt)
		if !r.Synthetic || !r.ETHObservationOnly || r.Verdict != c.want {
			t.Fatal(c.arg, r.Verdict)
		}
		if c.want != missing && (len(r.Chain) != 3 || r.Revision != "v1" || r.MaxPrior != "100" || r.KnownAt != r.Validated || r.KnownAt.After(r.Cutoff) || r.InputDigest == "" || r.ETHObserved != (c.arg != "eth-outage")) {
			t.Fatal(c.arg)
		}
	}
	if _, err := run([]string{"live"}); err == nil {
		t.Fatal("alternate mode")
	}
	if qualify(sample("100.000000000000000001")).Verdict != breakout {
		t.Fatal("decimal rounded")
	}
}
func TestInvalid(t *testing.T) {
	for name, change := range map[string]func(*evidence){
		"explicit-suspend":      func(e *evidence) { e.Cutoff.Suspended = true },
		"backdated-observation": func(e *evidence) { e.Signal.Pages[0].Rows[0].Observed = e.Session },
		"prior-omitted":         func(e *evidence) { e.Prior.Pages = nil },
		"wrong-source":          func(e *evidence) { e.Signal.Pages[0].Rows[0].Source.Venue = "other" },
		"location":              func(e *evidence) { e.Signal.Pages[0].Scope.Source.Location = "other" },
		"feed":                  func(e *evidence) { e.Prior.Scope.Source.Feed = "other" },
		"intraday":              func(e *evidence) { e.Signal.Pages[0].Rows[0].Source.Interval = "5Min" },
		"eth":                   func(e *evidence) { e.Signal.Pages[0].Rows[0].Source.Pair = "ETH/USD" },
		"missing":               func(e *evidence) { e.Prior.Pages[1].Rows = e.Prior.Pages[1].Rows[:74] },
		"extra":                 func(e *evidence) { e.Prior.Pages[1].Rows = append(e.Prior.Pages[1].Rows, e.Signal.Pages[0].Rows[0]) },
		"conflict":              func(e *evidence) { b := &e.Prior.Pages[1].Rows[1]; b.End = b.End.Add(-day); b.Revision = "revised" },
		"old-999": func(e *evidence) {
			b := &e.Prior.Pages[1].Rows[1]
			b.End = e.Session.Add(-151 * day)
			b.Close = "999"
			b.High = "999"
		},
		"wrong-session":    func(e *evidence) { e.Signal.Pages[0].Rows[0].End = e.Session.Add(-day) },
		"missing-revision": func(e *evidence) { e.Signal.Pages[0].Rows[0].Revision = "" },
		"not-final":        func(e *evidence) { e.Prior.Pages[1].Rows[74].Final = false },
		"negative":         func(e *evidence) { e.Signal.Pages[0].Rows[0].Close = "-1" },
		"earlier":          func(e *evidence) { e.Signal.Pages[0].Rows[0].Observed = e.Session.Add(-1) },
		"late": func(e *evidence) {
			e.Signal.Pages[0].Validated = e.Cutoff
			e.Signal.Pages[0].Validated.UTC = e.Cutoff.UTC.Add(1)
		},
		"retrospective": func(e *evidence) { e.Prior.Pages[1].Received = e.Cutoff; e.Prior.Pages[1].Validated = e.Cutoff },
		"late-freeze":   func(e *evidence) { e.Freeze = e.Signal.Pages[0].Received },
		"skew":          func(e *evidence) { e.Cutoff.Boot += time.Second + 1 },
		"suspend":       func(e *evidence) { e.Signal.Pages[0].Validated.Boot += day },
		"restart":       func(e *evidence) { e.Signal.Pages[0].Received.Epoch = "new" },
		"cutoff":        func(e *evidence) { e.Cutoff.UTC = e.Session.Add(120 * time.Second); e.Cutoff.Boot += 90 * time.Second },
		"cycle":         func(e *evidence) { e.Prior.Pages[1].Next = "page-two" },
		"unlinked":      func(e *evidence) { e.Prior.Pages[1].Previous = "other" },
		"token":         func(e *evidence) { e.Prior.Pages[1].Token = "wrong" },
	} {
		t.Run(name, func(t *testing.T) {
			in := sample("100.01")
			change(&in)
			if r := qualify(in); r.Verdict != missing || r.InputDigest != "" {
				t.Fatal(r.Verdict)
			}
		})
	}
}
func TestCorrection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.sqlite")
	db := store(t, path, true)
	in := sample("100")
	first, err := freeze(db, in)
	if err != nil || first.Verdict != cash {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = store(t, path, false)
	b := &in.Signal.Pages[0].Rows[0]
	b.Revision, b.Close = "v2", "101"
	if _, err = freeze(db, in); err == nil {
		t.Fatal("rewrite")
	}
	got, err := frozen(db)
	if err != nil || got.Verdict != cash || got.Revision != "v1" || got.InputDigest != first.InputDigest {
		t.Fatal(err)
	}
}

func TestReopenKeepsRejection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rejected.sqlite")
	db := store(t, path, true)
	in := sample("100.01")
	ts := &in.Signal.Pages[0].Received.UTC
	*ts = ts.In(time.FixedZone("not UTC", 0))
	r, err := freeze(db, in)
	if err != nil || r.Verdict != missing {
		t.Fatal(err, r.Verdict)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	cold := store(t, path, false)
	r, err = frozen(cold)
	if err != nil || r.Verdict != missing || r.InputDigest != "" {
		t.Fatal(err, r.Verdict)
	}
	if _, err = freeze(cold, sample("100.01")); err == nil {
		t.Fatal("replaced rejection")
	}
}

func TestUnserializableRejection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.sqlite")
	db := store(t, path, true)
	in := sample("100.01")
	in.Signal.Pages[0].Received.UTC = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	r, err := freeze(db, in)
	if err != nil || r.Verdict != missing {
		t.Fatal(err, r.Verdict)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	cold := store(t, path, false)
	if _, err = freeze(cold, sample("100.01")); err == nil {
		t.Fatal("correction replaced tombstone")
	}
	if got, err := frozen(cold); err != nil || got.Verdict != missing {
		t.Fatal(err, got.Verdict)
	}
}
