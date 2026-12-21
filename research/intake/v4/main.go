// Command v4 is a stdin-only bridge for the offline corpus and parity tests.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"gelt/pkg/rules"
)

type request struct {
	Packet      json.RawMessage
	Bars        []rules.DayV4
	Rates       []rules.CarryV4
	Start, Slip int
	Walk        *struct{ Days, Fit, Embargo, Warm, Test int }
}

func run(req request) (any, error) {
	if w := req.Walk; w != nil {
		return rules.WalkV4(w.Days, w.Fit, w.Embargo, w.Warm, w.Test)
	}
	r, err := rules.CompileV4(req.Packet)
	if err != nil {
		return nil, err
	}
	return r.Replay(req.Bars, req.Start, req.Slip, req.Rates)
}

func main() {
	var req request
	d := json.NewDecoder(os.Stdin)
	d.DisallowUnknownFields()
	err := d.Decode(&req)
	if err == nil {
		var result any
		result, err = run(req)
		if err == nil {
			err = json.NewEncoder(os.Stdout).Encode(result)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
