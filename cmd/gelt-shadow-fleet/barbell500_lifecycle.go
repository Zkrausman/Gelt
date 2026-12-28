package main

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/lifecycle"
	"gelt/internal/router"
)

const barbellLifecycleOp = "eval-barbell-lifecycle"

type barbellAudit struct {
	Schema        string             `json:"schema"`
	AsOf          time.Time          `json:"as_of"`
	Tier3Locked   bool               `json:"tier3_locked"`
	Route         string             `json:"route"`
	Qualification string             `json:"qualification"`
	ETFSHA        string             `json:"etf_tape_sha256"`
	CryptoSHA     string             `json:"crypto_tape_sha256"`
	Books         []barbellBookAudit `json:"books"`
}

type barbellBookAudit struct {
	ReceiptSHA string `json:"receipt_sha256"`
	router.BarbellDecision
}

// The reader validates the canonical schema, strategy, lock, status, caps
// and history. Bind every variable summary field to an independent replay.
// Rounded display values are used solely for the comparison at this boundary.
func barbellMatches(r barbellReceipt, f barbell500.Forward) bool {
	return r.AsOf.Equal(f.AsOf) && r.State == f.State && r.BreakerTrips == f.BreakerTrips &&
		r.CryptoFirstDate.Equal(f.CryptoFirstDate) && r.ETFFirstDate.Equal(f.ETFFirstDate) &&
		r.BarsProcessed == f.BarsProcessed && r.ETFBarsProcessed == f.ETFBarsProcessed &&
		r.ETFHeld == f.ETFHeld && r.CryptoHeld == f.CryptoHeld &&
		r.Equity.String() == f.Equity.Fixed(2) && r.Reserve.String() == f.Reserve.Fixed(2) &&
		r.ETFCap.String() == f.ETFCap.Fixed(2) && r.CryptoCap.String() == f.CryptoCap.Fixed(2) &&
		r.MaxDDPct.String() == f.MaxDDPct.Fixed(6)
}

func evaluateBarbellBook(book forwardBook, r barbellReceipt, etf barbell500.ForwardETF, crypto barbell500.Tape, now time.Time) (router.BarbellDecision, error) {
	if book.name == "" || book != selectForwardBook(book.selector, book.mode == "invvol") ||
		r.Strategy != book.strategy || r.Mode != book.mode {
		return router.BarbellDecision{}, errCollection
	}
	f, marks, episodes, err := book.replay(etf, crypto)
	if err != nil || !barbellMatches(r, f) {
		return router.BarbellDecision{}, errCollection
	}
	wire, err := episodeWire(episodes)
	if err != nil || wire != r.DrawdownEpisodes {
		return router.BarbellDecision{}, errCollection
	}
	return router.RouteBarbell(lifecycle.BarbellEvidence{
		Mode: r.Mode, AsOf: r.AsOf, Verified: true, Tier3Locked: r.Tier3Locked, BreakerTrips: r.BreakerTrips,
		Sessions: crypto.Sessions, Marks: marks, Episodes: episodes,
	}, now)
}

func barbellLifecycleArgs(args []string) (map[string]string, error) {
	fs := flag.NewFlagSet(barbellLifecycleOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	barbellStrategyFlag(fs, values)
	for _, key := range []string{"op", "receipts", "etf-tape", "crypto-tape", "out"} {
		fs.Func(key, "", func(v string) error {
			if v == "" || values[key] != "" {
				return errOperator
			}
			if key != "op" && (!filepath.IsAbs(v) || filepath.Clean(v) != v ||
				strings.Contains(strings.ToUpper(v), "SEALED-HOLDOUT-") || strings.Contains(v+"/", "/gelt-datalake/")) {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || values["op"] != barbellLifecycleOp || args[len(args)-1] == "--" ||
		values["receipts"] == "" || values["etf-tape"] == "" || values["crypto-tape"] == "" {
		return nil, errOperator
	}
	return values, nil
}

func evalBarbellLifecycle(args []string, out io.Writer, now time.Time) error {
	values, err := barbellLifecycleArgs(args)
	if err != nil {
		return err
	}
	root, err := etfPrivateRoot(values["receipts"])
	if err != nil {
		return errCollection
	}
	defer func() { _ = root.Close() }()
	etfRaw, err := barbellInput(values["etf-tape"], false)
	if err != nil {
		return errCollection
	}
	cryptoRaw, err := barbellInput(values["crypto-tape"], true)
	if err != nil {
		return errCollection
	}
	audit := barbellAudit{
		Schema: "gelt.barbell.lifecycle.v1", AsOf: now.UTC().Truncate(24 * time.Hour),
		Tier3Locked: true, Route: router.ShadowOnly, Qualification: "NOT_QUALIFIED",
		ETFSHA: fmt.Sprintf("%x", sha256.Sum256(etfRaw)), CryptoSHA: fmt.Sprintf("%x", sha256.Sum256(cryptoRaw)),
	}
	etf, err := barbellETF(etfRaw)
	if err != nil || etf.AsOf.After(audit.AsOf) {
		return errCollection
	}
	macro, err := forwardMacro(etf, audit.AsOf)
	if err != nil {
		return errCollection
	}
	crypto, err := barbellCrypto(cryptoRaw, now)
	if err != nil {
		return errCollection
	}
	for _, inverse := range []bool{false, true} {
		book := selectForwardBook(values["strategy"], inverse)
		r, raw, err := readBarbellForward(root, book.name)
		if err != nil || r.AsOf != audit.AsOf || r.ETFSHA != audit.ETFSHA || r.CryptoSHA != audit.CryptoSHA {
			return errCollection
		}
		decision, err := evaluateBarbellBook(book, r, macro, crypto, now)
		if err != nil {
			return errCollection
		}
		audit.Books = append(audit.Books, barbellBookAudit{fmt.Sprintf("%x", sha256.Sum256(raw)), decision})
	}
	data, err := json.Marshal(audit)
	if err != nil {
		return errCollection
	}
	data = append(data, '\n')
	if path := values["out"]; path != "" && publishBenchExport(path, data) != nil {
		return errOperator
	}
	_, err = out.Write(data)
	return err
}
