// Command compile holds one FLEET-498 registry for a stream of validated packets.
package main

import (
	"encoding/json"
	"os"

	"gelt/pkg/rules"
)

func main() {
	var registry rules.Registry
	input, output := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for input.More() {
		var packet json.RawMessage
		if input.Decode(&packet) != nil {
			os.Exit(1)
		}
		receipt := registry.Compile(packet)
		receipt.Config = nil
		if output.Encode(receipt) != nil {
			os.Exit(1)
		}
	}
}
