package main

import (
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gelt/internal/options"
)

const optionsAuditOp = "audit-options-corpus"

func auditOptionsCorpus(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(optionsAuditOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, key := range []string{"op", "dir", "observed-at-file", "contract-terms-file", "close-dte"} {
		fs.Func(key, "", func(v string) error {
			if values[key] != "" || v == "" || strings.HasPrefix(v, "-") {
				return errOperator
			}
			values[key] = v
			return nil
		})
	}
	if slices.Contains(args, "--") || fs.Parse(args) != nil || fs.NArg() != 0 ||
		values["op"] != optionsAuditOp || values["dir"] == "" {
		return errOperator
	}
	closeDTE := 2
	if raw := values["close-dte"]; raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || strconv.Itoa(n) != raw || n < 2 || n >= 45 {
			return errOperator
		}
		closeDTE = n
	}
	var terms options.ContractTerms
	if path := values["contract-terms-file"]; path != "" {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return errOperator
		}
		var err error
		terms, err = (optionsRequest{termsFile: path}).contractTerms()
		if err != nil {
			return errSnapshot
		}
	}
	records, err := readSortedOptionsSeries(values["dir"], values["observed-at-file"], 1)
	if err != nil {
		return errSnapshot
	}
	report, err := terms.AuditCorpus(records, closeDTE)
	if err != nil {
		return errSnapshot
	}
	return json.NewEncoder(out).Encode(report)
}
