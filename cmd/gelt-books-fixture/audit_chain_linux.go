package main

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"gelt/internal/audit"
)

const auditChainFlag = "-audit-chain"

func auditChainCLI(args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != auditChainFlag || strings.HasPrefix(args[1], "-") {
		return errors.New("usage: gelt-books-fixture -audit-chain FILE")
	}
	// Share the fixture path guard, including raw and absolute path checks,
	// no-follow directory walk and bounded, single-link regular file policy.
	f, err := openVintage(args[1])
	if err != nil {
		return errors.New("audit chain requires a permitted local fixture file")
	}
	defer func() { _ = f.Close() }()
	summary, err := audit.VerifyChain(f)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(summary)
}
