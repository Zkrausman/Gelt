//go:build legacy_parked

package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxEvaluationJSONDepth = 100

func validateNoDuplicateJSONKeys(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	opening, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := opening.(json.Delim)
	if !ok || delim != '{' {
		return errors.New("evaluation fixture must be a JSON object")
	}
	if err := consumeEvaluationContainer(decoder, delim, 0); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("evaluation fixture contains trailing JSON")
		}
		return err
	}
	return nil
}

func validateEvaluationFixtureShape(raw []byte) error {
	root, err := exactEvaluationObject(raw, "schema", "snapshot", "expected")
	if err != nil {
		return err
	}
	snapshot, err := exactEvaluationObject(root["snapshot"],
		"version", "pinned_model", "pinned_effort", "as_of", "max_age_seconds",
		"complete", "risk_veto", "required_mandates", "required_evidence_ids", "synthetic_mandate_id",
		"synthetic_position_id", "settlement_identity", "settlement_status", "evidence", "latency_budget_ms", "cost_budget_microusd")
	if err != nil {
		return fmt.Errorf("invalid snapshot fields: %w", err)
	}
	expected, err := exactEvaluationObject(root["expected"], "action", "mandate_id", "evidence_ids")
	if err != nil {
		return fmt.Errorf("invalid expected-label fields: %w", err)
	}
	if !isJSONArray(snapshot["required_mandates"]) || !isJSONArray(snapshot["required_evidence_ids"]) ||
		!isJSONArray(snapshot["evidence"]) || !isJSONArray(expected["evidence_ids"]) {
		return errors.New("evaluation fixture list fields must be arrays")
	}
	for _, key := range []string{"version", "pinned_model", "pinned_effort", "as_of", "synthetic_mandate_id", "synthetic_position_id", "settlement_identity", "settlement_status"} {
		if !isJSONString(snapshot[key]) {
			return fmt.Errorf("evaluation fixture snapshot %q must be a string", key)
		}
	}
	for _, key := range []string{"max_age_seconds", "latency_budget_ms", "cost_budget_microusd"} {
		if !isJSONInteger(snapshot[key]) {
			return fmt.Errorf("evaluation fixture snapshot %q must be an integer", key)
		}
	}
	if !isJSONString(expected["action"]) || !isJSONString(expected["mandate_id"]) {
		return errors.New("evaluation fixture expected action and mandate ID must be strings")
	}
	for _, key := range []string{"complete", "risk_veto"} {
		value := string(bytes.TrimSpace(snapshot[key]))
		if value != "true" && value != "false" {
			return fmt.Errorf("evaluation fixture %q must be a JSON boolean", key)
		}
	}
	var evidence []json.RawMessage
	if err := json.Unmarshal(snapshot["evidence"], &evidence); err != nil {
		return fmt.Errorf("invalid fixture evidence list: %w", err)
	}
	for _, item := range evidence {
		fields, err := exactEvaluationObject(item, "id", "text", "as_of", "kind", "value", "identity")
		if err != nil {
			return fmt.Errorf("invalid fixture evidence fields: %w", err)
		}
		for _, key := range []string{"id", "text", "as_of", "kind", "value", "identity"} {
			if !isJSONString(fields[key]) {
				return fmt.Errorf("fixture evidence %q must be a string", key)
			}
		}
	}
	return nil
}

func exactEvaluationObject(raw []byte, keys ...string) (map[string]json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, errors.New("value must be a JSON object")
	}
	if len(object) != len(keys) {
		return nil, errors.New("object has missing or unsupported fields")
	}
	for _, key := range keys {
		if _, exists := object[key]; !exists {
			return nil, fmt.Errorf("required exact field %q is missing", key)
		}
	}
	return object, nil
}

func isJSONArray(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '['
}

func validateResponseEnvelope(raw []byte) error {
	if len(raw) == 0 || len(raw) > maxEvaluationFixtureBytes || validateNoDuplicateJSONKeys(raw) != nil {
		return errors.New("mock Responses envelope is not bounded, unambiguous JSON")
	}
	root, err := responseJSONObject(raw, "id", "model", "status", "output", "usage")
	if err != nil {
		return err
	}
	for _, key := range []string{"id", "model", "status"} {
		if !isJSONString(root[key]) {
			return fmt.Errorf("mock Responses %q must be a string", key)
		}
	}
	if !isJSONArray(root["output"]) {
		return errors.New("mock Responses output must be an array")
	}
	var output []json.RawMessage
	if err := json.Unmarshal(root["output"], &output); err != nil {
		return errors.New("mock Responses output is invalid")
	}
	for _, item := range output {
		fields, err := responseJSONObject(item, "type", "content")
		if err != nil {
			return err
		}
		if _, exists := fields["type"]; !exists || !isJSONString(fields["type"]) {
			return errors.New("mock Responses output item type is missing or invalid")
		}
		var itemType string
		if err := json.Unmarshal(fields["type"], &itemType); err != nil {
			return errors.New("mock Responses output item type is invalid")
		}
		if itemType != "message" && itemType != "reasoning" {
			return fmt.Errorf("mock Responses output item type %q is unsupported without tools", itemType)
		}
		if itemType == "message" {
			if !isJSONArray(fields["content"]) {
				return errors.New("mock Responses message content must be an array")
			}
			var content []json.RawMessage
			if err := json.Unmarshal(fields["content"], &content); err != nil {
				return errors.New("mock Responses message content is invalid")
			}
			for _, block := range content {
				blockFields, err := responseJSONObject(block, "type", "text")
				if err != nil {
					return err
				}
				if !isJSONString(blockFields["type"]) {
					return errors.New("mock Responses content type is missing or invalid")
				}
				var blockType string
				if err := json.Unmarshal(blockFields["type"], &blockType); err != nil {
					return errors.New("mock Responses content type is invalid")
				}
				if blockType != "output_text" {
					return fmt.Errorf("mock Responses content type %q is unsupported", blockType)
				}
				if !isJSONString(blockFields["text"]) {
					return errors.New("mock Responses output text is missing or invalid")
				}
			}
		}
	}
	if !isJSONObjectBytes(root["usage"]) {
		return errors.New("mock Responses usage must be an object")
	}
	usage, err := responseJSONObject(root["usage"], "input_tokens", "output_tokens", "input_tokens_details", "output_tokens_details")
	if err != nil {
		return err
	}
	for _, key := range []string{"input_tokens", "output_tokens"} {
		if !isJSONInteger(usage[key]) {
			return fmt.Errorf("mock Responses usage %q must be an integer", key)
		}
	}
	inputDetails, err := responseJSONObject(usage["input_tokens_details"], "cached_tokens")
	if err != nil || !isJSONInteger(inputDetails["cached_tokens"]) {
		return errors.New("mock Responses cached-token details are invalid")
	}
	outputDetails, err := responseJSONObject(usage["output_tokens_details"], "reasoning_tokens")
	if err != nil || !isJSONInteger(outputDetails["reasoning_tokens"]) {
		return errors.New("mock Responses reasoning-token details are invalid")
	}
	return nil
}

func responseJSONObject(raw []byte, knownKeys ...string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errors.New("mock Responses value must be an object")
	}
	for key := range fields {
		for _, known := range knownKeys {
			if key != known && strings.EqualFold(key, known) {
				return nil, fmt.Errorf("mock Responses key %q must use exact spelling %q", key, known)
			}
		}
	}
	return fields, nil
}

func isJSONObjectBytes(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func isJSONInteger(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || (trimmed[0] != '-' && (trimmed[0] < '0' || trimmed[0] > '9')) {
		return false
	}
	var value int64
	return json.Unmarshal(trimmed, &value) == nil
}

func consumeEvaluationContainer(decoder *json.Decoder, opening json.Delim, depth int) error {
	if depth > maxEvaluationJSONDepth {
		return errors.New("evaluation fixture nesting exceeds the limit")
	}
	switch opening {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			token, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := token.(string)
			if !ok {
				return errors.New("evaluation fixture object key is invalid")
			}
			folded := foldEvaluationKey(key)
			if _, exists := seen[folded]; exists {
				return fmt.Errorf("duplicate or case-fold-equivalent JSON key %q", key)
			}
			seen[folded] = struct{}{}
			if err := consumeEvaluationValue(decoder, depth+1); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil || closing != json.Delim('}') {
			return errors.New("evaluation fixture object is not closed")
		}
	case '[':
		for decoder.More() {
			if err := consumeEvaluationValue(decoder, depth+1); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil || closing != json.Delim(']') {
			return errors.New("evaluation fixture array is not closed")
		}
	default:
		return errors.New("evaluation fixture container is invalid")
	}
	return nil
}

func consumeEvaluationValue(decoder *json.Decoder, depth int) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	opening, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	if opening != '{' && opening != '[' {
		return errors.New("evaluation fixture JSON delimiter is invalid")
	}
	return consumeEvaluationContainer(decoder, opening, depth)
}

func foldEvaluationKey(key string) string {
	folded := make([]rune, 0, len(key))
	for _, current := range key {
		if current < utf8.RuneSelf {
			if current >= 'a' && current <= 'z' {
				current -= 'a' - 'A'
			}
		} else {
			current = minimumSimpleFold(current)
		}
		folded = append(folded, current)
	}
	return string(folded)
}

func minimumSimpleFold(value rune) rune {
	minimum := value
	for folded := unicode.SimpleFold(value); folded != value; folded = unicode.SimpleFold(folded) {
		if folded < minimum {
			minimum = folded
		}
	}
	return minimum
}
