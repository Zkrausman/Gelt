package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"gelt/internal/barbellpaper"
)

const paperParityUsage = "-barbell-paper-parity FIXTURE.json [--markdown]"

func runPaperParity(args []string, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 || len(args) == 2 && args[1] != "--markdown" {
		return errors.New(paperParityUsage)
	}
	path := args[0]
	name := filepath.Base(path)
	if filepath.Clean(path) != path || strings.HasPrefix(path, "-") || strings.HasPrefix(name, ".") ||
		strings.Contains(strings.ToLower(name), "holdout") || !strings.HasSuffix(name, ".json") {
		return errParityInput
	}
	// Pin the parent without traversing links, then read exactly one
	// bounded single-link regular file using O_NOFOLLOW and O_NONBLOCK.
	dir, err := parityDirectory(filepath.Dir(path))
	if err != nil {
		return errParityInput
	}
	defer func() { _ = dir.Close() }()
	raw, err := parityRead(dir, "", name)
	if err != nil {
		return errParityInput
	}
	r, auditErr := barbellpaper.ShadowParity(context.Background(), raw)
	if r.Verdict == "" {
		return errParityInput
	}
	if len(args) == 1 {
		err = json.NewEncoder(out).Encode(r)
	} else {
		var b strings.Builder
		fmt.Fprintf(&b, "# Synthetic Barbell Paper comparison · %s\n\n%s · %s · tier3_locked: true · BTC floor %s\n\n", r.Verdict, r.Status, r.Route, r.Floor)
		b.WriteString("| Sequence | Bar | Shadow USD | Paper USD | Difference USD | Drift |\n|---|---|---:|---:|---:|---|\n")
		for _, row := range r.Rows {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", row.Sequence, row.Bar.Format("2006-01-02"), row.ShadowEquity, row.PaperEquity, row.Difference, strings.Join(row.Drift, ", "))
		}
		_, err = io.WriteString(out, b.String())
	}
	return errors.Join(err, auditErr)
}
