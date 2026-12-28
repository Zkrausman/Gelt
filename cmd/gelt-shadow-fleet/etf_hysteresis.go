package main

import (
	"encoding/json"
	"flag"
	"io"

	"gelt/internal/barbell500"
)

const hysteresisOp = "screen-etf-hysteresis"

func screenETFHysteresis(args []string, out io.Writer) error {
	fs := flag.NewFlagSet(hysteresisOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, name := range []string{"op", "etf-tape", "coinbase-crypto-tape", "alpaca-crypto-tape"} {
		fs.Func(name, "", func(v string) error {
			if v == "" || values[name] != "" {
				return errOperator
			}
			values[name] = v
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || len(values) != 4 || values["op"] != hysteresisOp || args[len(args)-1] == "--" {
		return errOperator
	}
	report, err := barbell500.ScreenETFHysteresis(values["etf-tape"], values["coinbase-crypto-tape"], values["alpaca-crypto-tape"])
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
