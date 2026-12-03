package workflows

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

const (
	MaxDefinitions = 50
	MaxSteps = 10
	MaxNameBytes = 120
	MaxDescriptionBytes = 2048
	MaxStepTitleBytes = 160
	MaxStepPromptBytes = 16 * 1024
	MaxDefinitionBytes = 128 * 1024
)

var (
	ErrNotFound = errors.New("workflow not found")
	ErrInvalidWorkflow = errors.New("invalid workflow")
)

// Definition is a reusable, strictly sequential workflow. Swarm remains the
// execution engine for branching and parallel task graphs.
type Definition struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Description string `json:"description,omitempty"`
	Steps []Step `json:"steps"`
}

type Step struct {
	ID string `json:"id"`
	Title string `json:"title"`
	AgentID string `json:"agentId"`
	Prompt string `json:"prompt"`
}

func (d Definition) Validate() error {
	if !validID(d.ID) {
		return fmt.Errorf("%w: invalid workflow ID", ErrInvalidWorkflow)
	}
	if strings.TrimSpace(d.Name) == "" || len(d.Name) > MaxNameBytes || !utf8.ValidString(d.Name) {
		return fmt.Errorf("%w: name is required and must not exceed %d bytes", ErrInvalidWorkflow, MaxNameBytes)
	}
	if len(d.Description) > MaxDescriptionBytes || !utf8.ValidString(d.Description) {
		return fmt.Errorf("%w: description must not exceed %d bytes", ErrInvalidWorkflow, MaxDescriptionBytes)
	}
	if len(d.Steps) == 0 || len(d.Steps) > MaxSteps {
		return fmt.Errorf("%w: workflow must contain 1 to %d sequential steps", ErrInvalidWorkflow, MaxSteps)
	}

	total := len(d.ID) + len(d.Name) + len(d.Description)
	seen := make(map[string]struct{}, len(d.Steps))
	for _, step := range d.Steps {
		if !validID(step.ID) {
			return fmt.Errorf("%w: invalid step ID %q", ErrInvalidWorkflow, step.ID)
		}
		if _, exists := seen[step.ID]; exists {
			return fmt.Errorf("%w: duplicate step ID %q", ErrInvalidWorkflow, step.ID)
		}
		seen[step.ID] = struct{}{}
		if strings.TrimSpace(step.Title) == "" || len(step.Title) > MaxStepTitleBytes || !utf8.ValidString(step.Title) {
			return fmt.Errorf("%w: step %q requires a title of at most %d bytes", ErrInvalidWorkflow, step.ID, MaxStepTitleBytes)
		}
		if skills.ValidateAgentID(strings.TrimSpace(step.AgentID)) != nil || strings.TrimSpace(step.AgentID) != step.AgentID {
			return fmt.Errorf("%w: step %q must reference a valid saved agent profile ID", ErrInvalidWorkflow, step.ID)
		}
		if strings.TrimSpace(step.Prompt) == "" || len(step.Prompt) > MaxStepPromptBytes || !utf8.ValidString(step.Prompt) {
			return fmt.Errorf("%w: step %q requires a prompt of at most %d bytes", ErrInvalidWorkflow, step.ID, MaxStepPromptBytes)
		}
		total += len(step.ID) + len(step.Title) + len(step.AgentID) + len(step.Prompt)
		if total > MaxDefinitionBytes {
			return fmt.Errorf("%w: workflow exceeds %d bytes", ErrInvalidWorkflow, MaxDefinitionBytes)
		}
	}
	return nil
}

func validID(value string) bool {
	if len(value) == 0 || len(value) > 64 { return false }
	for i, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (i > 0 && (r == '_' || r == '-')) {
			continue
		}
		return false
	}
	return true
}

func cloneDefinition(item Definition) Definition {
	item.Steps = append([]Step(nil), item.Steps...)
	return item
}
