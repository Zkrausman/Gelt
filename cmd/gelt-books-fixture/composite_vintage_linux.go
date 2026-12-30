package main

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"gelt/pkg/macro"
)

const compositeVintageFlag = "--verify-composite-vintage"

func compositeVintageCLI(args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != compositeVintageFlag || strings.HasPrefix(args[1], "-") {
		return errors.New("usage: gelt-books-fixture --verify-composite-vintage FILE")
	}
	f, err := openVintage(args[1])
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	summary, err := macro.LoadCompositeVintage(f)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(summary)
}
