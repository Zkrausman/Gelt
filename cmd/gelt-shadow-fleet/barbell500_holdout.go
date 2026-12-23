package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gelt/internal/barbell500"
)

const qualificationPin = "f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069"

type qualificationReceipt struct {
	Schema          string `json:"schema"`
	Tier3Locked     bool   `json:"tier3_locked"`
	Route           string `json:"route"`
	Candidate       string `json:"candidate"`
	Source          string `json:"source"`
	ManifestSHA     string `json:"manifest_sha256"`
	ETFSHA          string `json:"etf_tape_sha256"`
	CryptoSHA       string `json:"crypto_tape_sha256"`
	MinHoldSessions int    `json:"min_hold_sessions"`
	barbell500.Qualification
}

func qualificationInput(path string, limit int64) ([]byte, error) {
	root, err := barbellRoot(path)
	if err != nil {
		return nil, errOperator
	}
	defer func() { _ = root.Close() }()
	return readPrivate(root, filepath.Base(path), limit)
}

func qualificationDigest(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func checkQualificationManifest(path string) error {
	raw, err := qualificationInput(path, 64<<10)
	if err != nil || qualificationDigest(raw) != qualificationPin {
		return errOperator
	}
	fields, err := decodeChainPage(raw)
	if err != nil || fields["schema"] != "gelt.barbell500.qualification.v1" || fields["tier3_locked"] != true ||
		fields["route"] != barbell500.Route || fields["candidate"] != "barbell500-225-225" || fields["min_hold_sessions"] != json.Number("1") {
		return errOperator
	}
	return nil
}

// Bind each digest to the exact bytes decoded. Do not reopen a tape to hash it.
func qualificationTape(path string) (barbell500.Tape, string, error) {
	raw, err := qualificationInput(path, barbellLimit)
	if err != nil {
		return barbell500.Tape{}, "", errOperator
	}
	t, err := decodeBarbellTape(raw)
	if err != nil {
		return barbell500.Tape{}, "", errOperator
	}
	return t, qualificationDigest(raw), nil
}

func qualifyBarbell(manifest, etfPath, cryptoPath, path string, w io.Writer) error {
	if checkQualificationManifest(manifest) != nil {
		return errOperator
	}
	root, err := barbellRoot(path)
	if err != nil {
		return errOperator
	}
	defer func() { _ = root.Close() }()
	if _, err := root.Lstat(filepath.Base(path)); !errors.Is(err, os.ErrNotExist) {
		return errOperator
	}
	e, esh, err := qualificationTape(etfPath)
	if err != nil {
		return errOperator
	}
	c, csh, err := qualificationTape(cryptoPath)
	if err != nil {
		return errOperator
	}
	q, err := barbell500.Qualify(e, c)
	if err != nil {
		return errOperator
	}
	receipt := qualificationReceipt{Schema: "gelt.barbell500.holdout_qualification.v1", Tier3Locked: true,
		Route: barbell500.Route, Candidate: "barbell500-225-225", Source: c.Source, ManifestSHA: qualificationPin,
		ETFSHA: esh, CryptoSHA: csh, MinHoldSessions: 1, Qualification: q}
	raw, err := json.Marshal(receipt)
	if err != nil || len(raw) > barbellLimit || publishBarbell(root, path, raw) != nil {
		return errOperator
	}
	_, err = fmt.Fprintf(w, "{\"sha256\":\"%s\"}\n", qualificationDigest(raw))
	return err
}
