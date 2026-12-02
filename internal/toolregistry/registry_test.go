package toolregistry

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type echoInput struct {
	Text string `json:"text"`
}

func TestRegistryRegistersTypedToolAndValidatesInput(t *testing.T) {
	registry := NewRegistry()
	definition := Definition{
		ID: "text.echo", Name: "Echo", Description: "Returns supplied text.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`),
		Risk: RiskReadOnly, TimeoutMillis: 1000,
	}
	err := Register[echoInput, echoInput](registry, definition, func(input echoInput) error {
		if input.Text == "" { return errors.New("text is required") }
		return nil
	}, func(_ context.Context, input echoInput) (echoInput, error) {
		return input, nil
	})
	if err != nil { t.Fatal(err) }
	if err := registry.validateInput("text.echo", json.RawMessage(`{"text":"hello"}`)); err != nil {
		t.Fatalf("valid typed input rejected: %v", err)
	}
	if err := registry.validateInput("text.echo", json.RawMessage(`{"text":"hello","extra":true}`)); err == nil {
		t.Fatal("unknown input field should be rejected")
	}
	if err := registry.validateInput("text.echo", json.RawMessage(`{"text":""}`)); err == nil {
		t.Fatal("typed validator should reject empty text")
	}
	if err := registry.validateInput("text.echo", json.RawMessage(`{"text":"one"} {"text":"two"}`)); err == nil {
		t.Fatal("multiple JSON values should be rejected")
	}
	if err := registry.validateInput("text.echo", json.RawMessage(`null`)); err == nil {
		t.Fatal("non-object input should be rejected")
	}
	if got := len(registry.Definitions()); got != 1 {
		t.Fatalf("expected one registered tool, got %d", got)
	}
}

func TestRegisteredToolRunsTypedHandlerAndEncodesOutput(t *testing.T) {
	registry := NewRegistry()
	definition := Definition{
		ID: "text.echo", Name: "Echo", Description: "Returns supplied text.",
		InputSchema: json.RawMessage(`{"type":"object"}`), Risk: RiskReadOnly, TimeoutMillis: 1000,
	}
	err := Register[echoInput, echoInput](registry, definition, func(input echoInput) error {
		if input.Text == "" { return errors.New("text is required") }
		return nil
	}, func(_ context.Context, input echoInput) (echoInput, error) {
		return echoInput{Text: "echo: " + input.Text}, nil
	})
	if err != nil { t.Fatal(err) }
	tool, ok := registry.get("text.echo")
	if !ok { t.Fatal("registered tool was not found") }
	output, err := tool.execute(context.Background(), json.RawMessage(`{"text":"hello"}`))
	if err != nil { t.Fatal(err) }
	var got echoInput
	if err := json.Unmarshal(output, &got); err != nil { t.Fatal(err) }
	if got.Text != "echo: hello" { t.Fatalf("unexpected typed handler output: %#v", got) }
}

func TestRegistryRejectsDuplicateAndInvalidDefinitions(t *testing.T) {
	registry := NewRegistry()
	definition := Definition{
		ID: "text.echo", Name: "Echo", Description: "Returns supplied text.",
		InputSchema: json.RawMessage(`{"type":"object"}`), Risk: RiskReadOnly, TimeoutMillis: 1000,
	}
	handler := func(_ context.Context, input echoInput) (echoInput, error) { return input, nil }
	validator := func(input echoInput) error { if input.Text == "" { return errors.New("text is required") }; return nil }
	if err := Register[echoInput, echoInput](registry, definition, validator, handler); err != nil { t.Fatal(err) }
	if err := Register[echoInput, echoInput](registry, definition, validator, handler); err == nil {
		t.Fatal("duplicate tool ID should be rejected")
	}
	invalid := definition
	invalid.ID = "Text Echo"
	if err := Register[echoInput, echoInput](registry, invalid, validator, handler); err == nil {
		t.Fatal("tool IDs with spaces or uppercase characters should be rejected")
	}
	invalid = definition
	invalid.InputSchema = json.RawMessage(`{"type":"array"}`)
	if err := Register[echoInput, echoInput](registry, invalid, validator, handler); err == nil {
		t.Fatal("non-object input schema should be rejected")
	}
}
