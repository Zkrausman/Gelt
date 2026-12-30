package main

import (
	"encoding/json"
	"errors"
	"io"

	"gelt/pkg/macro"
)

func vintageCausalityCLI(args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != "-op" || args[1] != "audit-vintage-causality" {
		return errors.New("usage: gelt-books-fixture -op audit-vintage-causality")
	}
	report, err := macro.AuditVintageCausality()
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
