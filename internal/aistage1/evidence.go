//go:build legacy_parked

package aistage1

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"
)

// Persist the response ID digest and bounded usage accounting only.
// Exposure uses the conservative rate card. It is never an invoice amount.
type receipt struct {
	response                                   [32]byte
	input, output, cached, reasoning, exposure int64
	unquantified                               string
}

func (r receipt) valid() bool {
	// Beyond this band the whole request reprices. Neither initial
	// settlement nor recovery may release a hold at the short rate.
	const shortContextLimit = 272_000
	cost, ok := liability(r.input, r.output)
	return ok && r.unquantified == "" && r.response != [32]byte{} &&
		r.input > 0 && r.input <= shortContextLimit && r.output > 0 &&
		r.cached >= 0 && r.cached <= r.input && r.reasoning >= 0 && r.reasoning <= r.output &&
		cost == r.exposure
}

func (r receipt) overrun(a approval) bool {
	return r.input > a.verifiedInputBound || r.output > maxOutputTokens || r.exposure > campaignLimit
}

type object = map[string]any

// JSON syntax was verified by the decoder. Check both fields' grammar
// before classifying either one as a valid but unrepresentable count.
func natural(value any) (json.Number, bool) {
	n, ok := value.(json.Number)
	return n, ok && !strings.ContainsAny(string(n), "-+.Ee")
}

func tokenCount(value any) (int64, bool) {
	n, ok := natural(value)
	if !ok {
		return 0, false
	}
	count, err := n.Int64()
	return count, err == nil
}

// A syntactically invalid document yields no evidence. A bad key anywhere
// disqualifies completion but only invalidates its own field for accounting.
// This preserves independently unambiguous model and usage counters.
type envelopeDecoder struct {
	*json.Decoder
	strict bool
}

func decodeObject(raw []byte) (object, bool) {
	if len(raw) == 0 || len(raw) > maxResponseBytes || !utf8.Valid(raw) {
		return nil, false
	}
	decoder := envelopeDecoder{Decoder: json.NewDecoder(bytes.NewReader(raw)), strict: true}
	decoder.UseNumber()
	value, ok := decoder.readValue(0)
	root, isObject := value.(object)
	_, err := decoder.Token()
	if !ok || !isObject || err != io.EOF {
		return nil, false
	}
	return root, decoder.strict
}

func (d *envelopeDecoder) readValue(depth int) (any, bool) {
	if depth > 32 {
		d.strict = false
		var skipped json.RawMessage
		return nil, d.Decode(&skipped) == nil
	}
	t, err := d.Token()
	if err != nil {
		return nil, false
	}
	switch t {
	case json.Delim('{'):
		obj := make(object)
		seen := make(map[string]bool)
		for d.More() {
			name, err := d.Token()
			key, ok := name.(string)
			folded := strings.ToLower(key)
			if err != nil || !ok {
				return nil, false
			}
			item, valid := d.readValue(depth + 1)
			if !valid {
				return nil, false
			}
			// Provider schema echoes can include additionalProperties.
			if seen[folded] || key != folded && key != "additionalProperties" {
				d.strict = false
				obj[folded] = nil
			} else {
				obj[key] = item
			}
			seen[folded] = true
		}
		closeToken, err := d.Token()
		return obj, err == nil && closeToken == json.Delim('}')
	case json.Delim('['):
		var array []any
		for d.More() {
			item, valid := d.readValue(depth + 1)
			if !valid {
				return nil, false
			}
			array = append(array, item)
		}
		closeToken, err := d.Token()
		return array, err == nil && closeToken == json.Delim(']')
	default:
		return t, true
	}
}

func validOutput(value any) bool {
	items, _ := value.([]any)
	if len(items) == 2 {
		first, _ := items[0].(object)
		status, provided := first["status"]
		if first["type"] != "reasoning" || provided && status != "completed" {
			return false
		}
		items = items[1:]
	}
	if len(items) != 1 {
		return false
	}
	message, _ := items[0].(object)
	content, _ := message["content"].([]any)
	if message["type"] != "message" || message["status"] != "completed" ||
		message["role"] != "assistant" || len(content) != 1 {
		return false
	}
	part, _ := content[0].(object)
	text, _ := part["text"].(string)
	result, ok := decodeObject([]byte(text))
	return part["type"] == "output_text" && ok && len(result) == 1 && result["status"] == "ok"
}

func reportedExposure(root object) (receipt, bool) {
	if root["model"] != model {
		return receipt{}, false
	}
	usage, _ := root["usage"].(object)
	in, inOK := natural(usage["input_tokens"])
	out, outOK := natural(usage["output_tokens"])
	if !inOK || !outOK {
		return receipt{}, false
	}
	input, inErr := in.Int64()
	output, outErr := out.Int64()
	if inErr != nil || outErr != nil {
		return receipt{unquantified: "usage_count_out_of_range"}, false
	}
	cost, costOK := liability(input, output)
	if !costOK {
		return receipt{unquantified: "usage_cost_uncomputable"}, false
	}
	return receipt{input: input, output: output, exposure: cost}, true
}

// Reads and writes are disjoint subsets of input. The short-context card
// already prices every input at the highest write rate, so the optional
// retention split can validate the receipt but never change its exposure.
func cachedReads(details object, input int64) (int64, bool) {
	reads, ok := tokenCount(details["cached_tokens"])
	if !ok || reads > input {
		return 0, false
	}
	if len(details) == 1 {
		return reads, true // Legacy receipt.
	}
	writes, ok := tokenCount(details["cache_write_tokens"])
	if !ok || writes > input-reads {
		return 0, false
	}
	if len(details) == 2 {
		return reads, true
	}
	split, _ := details["cache_write_tokens_details"].(object)
	if len(details) != 3 || len(split) != 2 {
		return 0, false
	}
	short, shortOK := tokenCount(split["ttl_30m_tokens"])
	long, longOK := tokenCount(split["ttl_12h_tokens"])
	return reads, shortOK && longOK && short <= writes && long == writes-short
}

// A rejected or incomplete exchange can establish extra liability. It
// cannot establish successful completion or release the original hold.
func parseReceipt(raw []byte) (receipt, bool) {
	root, strict := decodeObject(raw)
	r, quantified := reportedExposure(root)
	if !quantified || !strict {
		return r, false
	}
	usage, _ := root["usage"].(object)
	total, totalOK := tokenCount(usage["total_tokens"])
	inputDetails, _ := usage["input_tokens_details"].(object)
	outputDetails, _ := usage["output_tokens_details"].(object)
	var cachedOK, reasoningOK bool
	r.cached, cachedOK = cachedReads(inputDetails, r.input)
	r.reasoning, reasoningOK = tokenCount(outputDetails["reasoning_tokens"])
	id, _ := root["id"].(string)
	r.response = sha256.Sum256([]byte(id))
	metadata, _ := root["metadata"].(object)
	reasoning, _ := root["reasoning"].(object)
	tools, toolsOK := root["tools"].([]any)
	return r, r.valid() && validIdentifier(id, "resp_") && root["object"] == "response" &&
		root["status"] == "completed" && root["incomplete_details"] == nil && root["error"] == nil &&
		root["store"] == false && root["service_tier"] == "default" && reasoning["effort"] == effort &&
		metadata["gelt_campaign"] == campaignID && toolsOK && len(tools) == 0 &&
		len(usage) == 5 && totalOK && total == r.input+r.output && cachedOK && reasoningOK &&
		len(outputDetails) == 1 && validOutput(root["output"])
}
