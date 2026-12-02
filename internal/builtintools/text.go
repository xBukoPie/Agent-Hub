package builtintools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/toolregistry"
)

const maxTextInputBytes = 32 * 1024

type textInput struct {
	Operation string `json:"operation"`
	Text      string `json:"text"`
}

type textOutput struct {
	Operation  string `json:"operation"`
	Result     string `json:"result,omitempty"`
	Bytes      int    `json:"bytes,omitempty"`
	Characters int    `json:"characters,omitempty"`
	Words      int    `json:"words,omitempty"`
	Lines      int    `json:"lines,omitempty"`
}

func registerText(registry *toolregistry.Registry) error {
	return toolregistry.Register[textInput, textOutput](
		registry,
		toolregistry.Definition{
			ID: "utility.text",
			Name: "Text Utility",
			Description: "Analyze text length and counts, trim surrounding whitespace, normalize whitespace, or change letter case. Processes only the supplied text locally.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"operation":{"type":"string","enum":["analyze","trim","normalize_whitespace","uppercase","lowercase"]},"text":{"type":"string","maxLength":32768}},"required":["operation","text"],"additionalProperties":false}`),
			Risk: toolregistry.RiskReadOnly,
			EstimatedCost: &executionpolicy.CostLimit{Amount: 0, Unit: "USD"},
			TimeoutMillis: 1000,
		},
		validateTextInput,
		func(ctx context.Context, input textInput) (textOutput, error) {
			if err := ctx.Err(); err != nil {
				return textOutput{}, err
			}
			out := textOutput{Operation: input.Operation}
			switch input.Operation {
			case "analyze":
				out.Bytes = len(input.Text)
				out.Characters = utf8.RuneCountInString(input.Text)
				out.Words = len(strings.Fields(input.Text))
				if input.Text == "" {
					out.Lines = 0
				} else {
					out.Lines = strings.Count(input.Text, "\n") + 1
				}
			case "trim":
				out.Result = strings.TrimSpace(input.Text)
			case "normalize_whitespace":
				out.Result = strings.Join(strings.Fields(input.Text), " ")
			case "uppercase":
				out.Result = strings.ToUpper(input.Text)
			case "lowercase":
				out.Result = strings.ToLower(input.Text)
			default:
				return textOutput{}, errors.New("unsupported text operation")
			}
			return out, nil
		},
	)
}

func validateTextInput(input textInput) error {
	if len(input.Text) > maxTextInputBytes {
		return errors.New("text must not exceed 32768 bytes")
	}
	switch input.Operation {
	case "analyze", "trim", "normalize_whitespace", "uppercase", "lowercase":
		return nil
	default:
		return errors.New("operation must be analyze, trim, normalize_whitespace, uppercase, or lowercase")
	}
}
