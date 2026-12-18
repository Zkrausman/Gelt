package main

import (
	"database/sql"
	"encoding/json"
	"os"
	"time"

	_ "modernc.org/sqlite"
)

// Only internally selected memory or private temporary fixture paths.
// A cold lookup cannot recreate a lost database.
func openStore(dsn string, create bool) (*sql.DB, error) {
	options := "?_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)"
	if !create {
		dsn = "file:" + dsn
		options += "&mode=rw"
	}
	db, err := sql.Open("sqlite", dsn+options)
	if err != nil {
		return nil, errRefused
	}
	db.SetMaxOpenConns(1)
	if create {
		_, err = db.Exec(evidenceSchema + ledgerSchema)
	}
	if err != nil || db.Ping() != nil {
		_ = db.Close()
		return nil, errRefused
	}
	return db, nil
}

func sample(price string) evidence {
	return sampleAt(price, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
}
func sampleAt(price string, end time.Time) evidence {
	at := func(d time.Duration) stamp {
		return stamp{UTC: end.Add(d), Boot: time.Hour + d, Epoch: "synthetic-boot"}
	}
	src := fixtureSource()
	prior := request{src, end.Add(-priorCount * day), end.Add(-day)}
	signal := request{src, end, end}
	in := evidence{Session: end, Anchor: at(-10 * time.Second), Freeze: at(-time.Second), Cutoff: at(30 * time.Second), ETHObserved: true}
	in.Prior.Scope = prior
	var token, prev string
	for i := 0; i < 2; i++ {
		p := page{Scope: prior, Token: token, Previous: prev, Received: at(time.Duration(-8+i*3) * time.Second), Validated: at(time.Duration(-7+i*3) * time.Second)}
		if i == 0 {
			p.Next = "page-two"
		}
		for j := 0; j < 75; j++ {
			b := bar{src, prior.FirstEnd.Add(time.Duration(i*75+j) * day), p.Received.UTC, "95", "200", "v1", true}
			if j == 0 {
				b.Close = "100"
			}
			p.Rows = append(p.Rows, b)
		}
		in.Prior.Pages = append(in.Prior.Pages, p)
		body, _ := json.Marshal(p)
		token, prev = p.Next, digest(body)
	}
	in.Signal = chain{signal, []page{{Scope: signal, Received: at(2 * time.Second), Validated: at(3 * time.Second), Rows: []bar{{src, end, at(2 * time.Second).UTC, price, "200", "v1", true}}}}}
	return in
}

func run(args []string) (any, error) {
	if len(args) != 1 {
		return nil, errRefused
	}
	in := sample("100.01")
	switch args[0] {
	case "lifecycle":
		return exercise(in)
	case "above":
	case "tie":
		in.Signal.Pages[0].Rows[0].Close = "100"
	case "below":
		in.Signal.Pages[0].Rows[0].Close = "99.99"
	case "unfinished":
		in.Signal.Pages[0].Rows[0].Final = false
	case "eth-outage":
		in.ETHObserved = false
	default:
		return nil, errRefused
	}
	db, err := openStore(":memory:", true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	r, err := freeze(db, in)
	if err != nil {
		return nil, err
	}
	return r, nil
}

func main() {
	result, err := run(os.Args[1:])
	if err != nil || json.NewEncoder(os.Stdout).Encode(result) != nil {
		os.Exit(1)
	}
}
