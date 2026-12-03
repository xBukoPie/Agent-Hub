package toolregistry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
)

const maxToolOutputBytes = 1 << 20

type RiskLevel string

const (
	RiskReadOnly    RiskLevel = "read"
	RiskWrite       RiskLevel = "write"
	RiskDestructive RiskLevel = "destructive"
)

type Definition struct {
	ID              string                     `json:"id"`
	Name            string                     `json:"name"`
	Description     string                     `json:"description"`
	InputSchema     json.RawMessage            `json:"inputSchema"`
	Risk            RiskLevel                  `json:"risk"`
	ExternalService bool                       `json:"externalService,omitempty"`
	ExternalData    bool                       `json:"externalData,omitempty"`
	RequiresApproval bool                      `json:"requiresApproval,omitempty"`
	EstimatedCost   *executionpolicy.CostLimit `json:"estimatedCost,omitempty"`
	TimeoutMillis   int64                      `json:"timeoutMillis"`
}

type registeredTool struct {
	definition Definition
	validate   func(json.RawMessage) error
	execute    func(context.Context, json.RawMessage) (json.RawMessage, error)
	dynamic    bool
}

type Registry struct {
	mu    sync.RWMutex
	tools map[string]registeredTool
}

func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]registeredTool)}
}

// Register adds a typed tool. The JSON boundary is decoded into I before the
// handler runs; unknown fields and trailing JSON values are rejected.
func Register[I any, O any](
	registry *Registry,
	definition Definition,
	validate func(I) error,
	handler func(context.Context, I) (O, error),
) error {
	if registry == nil {
		return errors.New("tool registry is unavailable")
	}
	if validate == nil {
		return errors.New("typed tool input validator is required")
	}
	if handler == nil {
		return errors.New("tool handler is required")
	}
	if err := definition.Validate(); err != nil {
		return err
	}

	decode := func(raw json.RawMessage) (I, error) {
		var input I
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			return input, fmt.Errorf("decode tool input: %w", err)
		}
		var trailing any
		if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
			if err == nil {
				return input, errors.New("tool input must contain one JSON value")
			}
			return input, fmt.Errorf("read tool input: %w", err)
		}
		if validate != nil {
			if err := validate(input); err != nil {
				return input, fmt.Errorf("validate tool input: %w", err)
			}
		}
		return input, nil
	}

	entry := registeredTool{
		definition: cloneDefinition(definition),
		validate: func(raw json.RawMessage) error {
			_, err := decode(raw)
			return err
		},
		execute: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			input, err := decode(raw)
			if err != nil {
				return nil, err
			}
			output, err := handler(ctx, input)
			if err != nil {
				return nil, err
			}
			encoded, err := json.Marshal(output)
			if err != nil {
				return nil, fmt.Errorf("encode tool output: %w", err)
			}
			if len(encoded) > maxToolOutputBytes {
				return nil, fmt.Errorf("tool output exceeds the %d-byte limit", maxToolOutputBytes)
			}
			return encoded, nil
		},
	}

	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.tools[definition.ID]; exists {
		return fmt.Errorf("tool %q is already registered", definition.ID)
	}
	registry.tools[definition.ID] = entry
	return nil

}

// RegisterDynamic registers an externally supplied tool behind a caller-provided
// validator. Dynamic handlers still pass through the same execution service,
// permission checks, budget reservations, approval gates, and audit trail.
func RegisterDynamic(
	registry *Registry,
	definition Definition,
	validate func(json.RawMessage) error,
	handler func(context.Context, json.RawMessage) (json.RawMessage, error),
) error {
	if registry == nil { return errors.New("tool registry is unavailable") }
	if validate == nil || handler == nil { return errors.New("dynamic tool validator and handler are required") }
	if err := definition.Validate(); err != nil { return err }
	entry := registeredTool{
		definition: cloneDefinition(definition),
		validate: validate,
		dynamic: true,
		execute: func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
			if err := validate(input); err != nil { return nil, fmt.Errorf("validate dynamic tool input: %w", err) }
			output, err := handler(ctx, input)
			if err != nil { return nil, err }
			if len(output) == 0 || len(output) > maxToolOutputBytes || !json.Valid(output) {
				return nil, fmt.Errorf("dynamic tool output must be valid JSON and not exceed %d bytes", maxToolOutputBytes)
			}
			return append(json.RawMessage(nil), output...), nil
		},
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.tools[definition.ID]; exists { return fmt.Errorf("tool %q is already registered", definition.ID) }
	registry.tools[definition.ID] = entry
	return nil
}

// UnregisterDynamic removes only tools registered through RegisterDynamic.
func (r *Registry) UnregisterDynamic(toolID string) error {
	if r == nil { return errors.New("tool registry is unavailable") }
	r.mu.Lock()
	defer r.mu.Unlock()
	tool, exists := r.tools[toolID]
	if !exists { return nil }
	if !tool.dynamic { return fmt.Errorf("tool %q is not a dynamic tool", toolID) }
	delete(r.tools, toolID)
	return nil
}

func (d Definition) Validate() error {
	if !validToolID(d.ID) || strings.TrimSpace(d.Name) == "" ||
		len(d.Name) > 120 || strings.TrimSpace(d.Description) == "" ||
		len(d.Description) > 4096 {
		return errors.New("tool definition requires a valid ID, name, and description")
	}
	if d.Risk != RiskReadOnly && d.Risk != RiskWrite && d.Risk != RiskDestructive {
		return errors.New("tool definition has an unsupported risk level")
	}
	if len(d.InputSchema) == 0 || len(d.InputSchema) > 64*1024 {
		return errors.New("tool input schema is required and must not exceed 64 KiB")
	}
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(d.InputSchema, &schema); err != nil || schema == nil {
		return errors.New("tool input schema must be a JSON object")
	}
	var schemaType string
	if err := json.Unmarshal(schema["type"], &schemaType); err != nil || schemaType != "object" {
		return errors.New("tool input schema root type must be object")
	}
	if d.TimeoutMillis < 1 || d.TimeoutMillis > 120000 {
		return errors.New("tool timeout must be between 1 and 120000 milliseconds")
	}
	policy := executionpolicy.Default()
	policy.MaxEstimatedCost = d.EstimatedCost
	if err := policy.Validate(); err != nil {
		return fmt.Errorf("invalid tool cost estimate: %w", err)
	}
	return nil
}

func (r *Registry) Definitions() []Definition {
	if r == nil {
		return []Definition{}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	items := make([]Definition, 0, len(r.tools))
	for _, tool := range r.tools {
		items = append(items, cloneDefinition(tool.definition))
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items
}

func (r *Registry) get(toolID string) (registeredTool, bool) {
	if r == nil {
		return registeredTool{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	tool, ok := r.tools[toolID]
	tool.definition = cloneDefinition(tool.definition)
	return tool, ok
}

func (r *Registry) validateInput(toolID string, input json.RawMessage) error {
	tool, ok := r.get(toolID)
	if !ok {
		return fmt.Errorf("tool %q is not registered", toolID)
	}
	trimmed := bytes.TrimSpace(input)
	if len(input) == 0 || len(input) > 1<<20 || len(trimmed) == 0 || trimmed[0] != '{' {
		return errors.New("tool input must be a JSON object and must not exceed 1 MiB")
	}
	return tool.validate(input)
}

func validToolID(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') ||
			char == '-' || char == '_' || char == '.' {
			continue
		}
		return false
	}
	return true
}

func cloneDefinition(definition Definition) Definition {
	definition.InputSchema = append(json.RawMessage(nil), definition.InputSchema...)
	if definition.EstimatedCost != nil {
		copy := *definition.EstimatedCost
		definition.EstimatedCost = &copy
	}
	return definition
}
