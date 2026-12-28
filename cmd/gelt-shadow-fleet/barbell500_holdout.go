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

const cappedCoreCandidate = "barbell500-lowvol-capped-core-invvol"
const cappedCorePin = "7076aee92abdbd46189702bc5bbdf8ca880e18d16c7915c3f695f1d5860f5c18"
const conjunctionCandidate = "barbell500-120d-signedvar-volcap-invvol"
const conjunctionPin = "fde688217b9f845eb59d6daa74b16b901c9f19e7aed6c5654c64b443e460144b"
const qualificationPin = "f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069"

type qualificationReceipt struct {
	Schema          string `json:"schema"`
	Status          string `json:"status,omitempty"`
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

type qualificationCandidate struct {
	name, pin string
	replay    func(barbell500.Tape, barbell500.Tape) (barbell500.Qualification, error)
}

// Bind the replay and receipt identity to the same bytes. No caller can
// override one component of the pinned strategy or its cost tiers.
func readQualificationManifest(path string) (qualificationCandidate, error) {
	raw, err := qualificationInput(path, 64<<10)
	if err != nil {
		return qualificationCandidate{}, errOperator
	}
	candidate, err := pinnedQualification(qualificationDigest(raw))
	if err != nil {
		return qualificationCandidate{}, err
	}
	fields, err := decodeChainPage(raw)
	if err != nil || fields["schema"] != "gelt.barbell500.qualification.v1" || fields["tier3_locked"] != true ||
		fields["route"] != barbell500.Route || fields["candidate"] != candidate.name || fields["min_hold_sessions"] != json.Number("1") ||
		(candidate.pin == cappedCorePin && fields["status"] != "NOT_QUALIFIED") {
		return qualificationCandidate{}, errOperator
	}
	return candidate, nil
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
	candidate, err := readQualificationManifest(manifest)
	if err != nil {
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
	q, err := candidate.replay(e, c)
	if err != nil {
		return errOperator
	}
	receipt := qualificationReceipt{Schema: "gelt.barbell500.holdout_qualification.v1", Tier3Locked: true,
		Route: barbell500.Route, Candidate: candidate.name, Source: c.Source, ManifestSHA: candidate.pin,
		ETFSHA: esh, CryptoSHA: csh, MinHoldSessions: 1, Qualification: q}
	if candidate.pin == cappedCorePin {
		receipt.Status = "NOT_QUALIFIED"
	}
	raw, err := json.Marshal(receipt)
	if err != nil || len(raw) > barbellLimit || publishBarbell(root, path, raw) != nil {
		return errOperator
	}
	_, err = fmt.Fprintf(w, "{\"sha256\":\"%s\"}\n", qualificationDigest(raw))
	return err
}
