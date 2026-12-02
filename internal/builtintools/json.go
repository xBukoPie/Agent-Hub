package builtintools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/toolregistry"
)

const maxJSONInputBytes = 32 * 1024

type jsonInput struct {
	Operation string `json:"operation"`
	JSON      string `json:"json"`
}

type jsonOutput struct {
	Operation string   `json:"operation"`
	Valid     bool     `json:"valid"`
	Result    string   `json:"result,omitempty"`
	Keys      []string `json:"keys,omitempty"`
}

func registerJSON(registry *toolregistry.Registry) error {
	return toolregistry.Register[jsonInput, jsonOutput](
		registry,
		toolregistry.Definition{
			ID: "utility.json",
			Name: "JSON Utility",
			Description: "Validate JSON, pretty-print it, compact it, or list top-level object keys. Processes only the supplied JSON locally.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"operation":{"type":"string","enum":["validate","pretty","compact","keys"]},"json":{"type":"string","minLength":1,"maxLength":32768}},"required":["operation","json"],"additionalProperties":false}`),
			Risk: toolregistry.RiskReadOnly,
			EstimatedCost: &executionpolicy.CostLimit{Amount: 0, Unit: "USD"},
			TimeoutMillis: 1000,
		},
		validateJSONInput,
		func(ctx context.Context, input jsonInput) (jsonOutput, error) {
			if err := ctx.Err(); err != nil {
				return jsonOutput{}, err
			}
			var value any
			decoder := json.NewDecoder(bytes.NewBufferString(input.JSON))
			decoder.UseNumber()
			if err := decoder.Decode(&value); err != nil {
				return jsonOutput{}, fmt.Errorf("invalid JSON: %w", err)
			}
			var trailing any
			if err := decoder.Decode(&trailing); err == nil {
				return jsonOutput{}, errors.New("input must contain exactly one JSON value")
			} else if err.Error() != "EOF" {
				return jsonOutput{}, fmt.Errorf("invalid trailing JSON data: %w", err)
			}
			out := jsonOutput{Operation: input.Operation, Valid: true}
			switch input.Operation {
			case "validate":
				return out, nil
			case "pretty":
				formatted, err := json.MarshalIndent(value, "", "  ")
				if err != nil { return jsonOutput{}, err }
				out.Result = string(formatted)
			case "compact":
				var compact bytes.Buffer
				if err := json.Compact(&compact, []byte(input.JSON)); err != nil { return jsonOutput{}, err }
				out.Result = compact.String()
			case "keys":
				object, ok := value.(map[string]any)
				if !ok { return jsonOutput{}, errors.New("keys operation requires a top-level JSON object") }
				out.Keys = make([]string, 0, len(object))
				for key := range object { out.Keys = append(out.Keys, key) }
				sortStrings(out.Keys)
			default:
				return jsonOutput{}, errors.New("unsupported JSON operation")
			}
			return out, nil
		},
	)
}

func validateJSONInput(input jsonInput) error {
	if len(input.JSON) == 0 || len(input.JSON) > maxJSONInputBytes {
		return errors.New("JSON input must contain 1 to 32768 bytes")
	}
	switch input.Operation {
	case "validate", "pretty", "compact", "keys":
		return nil
	default:
		return errors.New("operation must be validate, pretty, compact, or keys")
	}
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
