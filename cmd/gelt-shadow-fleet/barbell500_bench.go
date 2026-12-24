package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gelt/internal/barbell500"
)

const (
	barbellBenchOp  = "replay-barbell500-bench"
	barbellBenchPin = "0e1af1ad0391172aca2b0b14c32a26afb8a0bde81dd4b69a5d53b1b338cb403f"
)

// The bench is identified by fixed bytes, never a caller-supplied strategy.
//
//go:embed manifests/candidates/qualification/barbell500-volcap-lowvol.json
var barbellBenchManifest string

//go:embed manifests/candidates/qualification/barbell500-volcap-lowvol-spyscale.json
var spyScaleManifest string

const spyScalePin = "7efd317b7b95d70df4b1e8171c09313b68fc3bc09b81264fc6dac5d437ababd4"

type barbellBenchReport struct {
	barbell500.Result
	Candidate      string `json:"candidate"`
	Status         string `json:"status"`
	ManifestSHA256 string `json:"manifest_sha256"`
	EnforceBreaker bool   `json:"enforce_breaker"`
}

// Scan the entire invocation so mixed operations reach the strict parser
// even if the bench op occurs after a positional argument or another op.
func barbellBenchRequested(args []string) bool {
	for i, arg := range args {
		key, value, inline := strings.Cut(arg, "=")
		if key != "-op" && key != "--op" {
			continue
		}
		if !inline && i+1 < len(args) {
			value = args[i+1]
		}
		if value == barbellBenchOp {
			return true
		}
	}
	return false
}

func replayBarbellBench(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(barbellBenchOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "etf-tape", "crypto-tape", "out"} {
		fs.Func(key, "", func(v string) error {
			if v == "" || strings.HasPrefix(v, "-") || values[key] != "" {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	var scaled bool
	fs.Func("variant", "", func(value string) error {
		if scaled || value != "spyscale" {
			return errOperator
		}
		scaled = true
		return nil
	})
	mode := barbell500.Audit
	fs.BoolFunc("enforce-breaker", "", func(v string) error {
		if mode != barbell500.Audit || v != "true" {
			return errOperator
		}
		mode = barbell500.EnforceBreaker
		return nil
	})
	if fs.Parse(args) != nil || fs.NArg() != 0 || len(values) != 4 ||
		values["op"] != barbellBenchOp || args[len(args)-1] == "--" {
		return errOperator
	}
	replay, candidate := barbell500.ReplayWithLowVol, "barbell500-volcap-lowvol"
	manifest, pin := barbellBenchManifest, barbellBenchPin
	if scaled {
		replay, candidate = barbell500.ReplayWithSPYScale, "barbell500-volcap-lowvol-spyscale"
		manifest, pin = spyScaleManifest, spyScalePin
	}
	if fmt.Sprintf("%x", sha256.Sum256([]byte(manifest))) != pin {
		return errOperator
	}

	path := values["out"]
	root, err := barbellRoot(path)
	if err != nil {
		return errOperator
	}
	defer func() { _ = root.Close() }()
	if _, err := root.Lstat(filepath.Base(path)); !errors.Is(err, os.ErrNotExist) {
		return errOperator
	}
	etf, err := barbellTape(values["etf-tape"])
	if err != nil {
		return errOperator
	}
	crypto, err := barbellTape(values["crypto-tape"])
	if err != nil {
		return errOperator
	}
	result, err := replay(etf, crypto, mode)
	if err != nil {
		return errOperator
	}
	data, err := json.Marshal(barbellBenchReport{
		Result: result, Candidate: candidate, Status: "NOT_QUALIFIED",
		ManifestSHA256: pin, EnforceBreaker: mode == barbell500.EnforceBreaker,
	})
	if err != nil || len(data) > barbellLimit || publishBarbell(root, path, data) != nil {
		return errOperator
	}
	_, err = fmt.Fprintf(out, "{\"sha256\":\"%x\"}\n", sha256.Sum256(data))
	return err
}
