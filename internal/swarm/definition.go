package swarm

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

const (
	MaxDefinitions = 50
	MaxMembers = 6
	MaxTasks = 12
	MaxNameBytes = 120
	MaxDescriptionBytes = 2048
	MaxTaskTitleBytes = 160
	MaxTaskPromptBytes = 32 * 1024
	MaxTotalDefinitionBytes = 512 * 1024
)

var (
	ErrNotFound = errors.New("swarm definition not found")
	ErrInvalidDefinition = errors.New("invalid swarm definition")
)

type Definition struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Description string `json:"description,omitempty"`
	MemberIDs []string `json:"memberIds"`
	Tasks []Task `json:"tasks"`
}

type Task struct {
	ID string `json:"id"`
	Title string `json:"title"`
	AgentID string `json:"agentId"`
	Prompt string `json:"prompt"`
	DependsOn []string `json:"dependsOn,omitempty"`
	ContextFrom []string `json:"contextFrom,omitempty"`
}

func (d Definition) Validate() error {
	if !validIdentifier(d.ID) {
		return fmt.Errorf("%w: invalid swarm ID", ErrInvalidDefinition)
	}
	if strings.TrimSpace(d.Name) == "" || len(d.Name) > MaxNameBytes || !utf8.ValidString(d.Name) {
		return fmt.Errorf("%w: name is required and must not exceed %d bytes", ErrInvalidDefinition, MaxNameBytes)
	}
	if len(d.Description) > MaxDescriptionBytes || !utf8.ValidString(d.Description) {
		return fmt.Errorf("%w: description must not exceed %d bytes", ErrInvalidDefinition, MaxDescriptionBytes)
	}
	if len(d.MemberIDs) == 0 || len(d.MemberIDs) > MaxMembers {
		return fmt.Errorf("%w: team must contain 1 to %d agents", ErrInvalidDefinition, MaxMembers)
	}
	members := make(map[string]struct{}, len(d.MemberIDs))
	for _, rawID := range d.MemberIDs {
		id := strings.TrimSpace(rawID)
		if id != rawID || skills.ValidateAgentID(id) != nil {
			return fmt.Errorf("%w: invalid member agent ID", ErrInvalidDefinition)
		}
		if _, exists := members[id]; exists {
			return fmt.Errorf("%w: duplicate team member %q", ErrInvalidDefinition, id)
		}
		members[id] = struct{}{}
	}
	if len(d.Tasks) == 0 || len(d.Tasks) > MaxTasks {
		return fmt.Errorf("%w: team must contain 1 to %d tasks", ErrInvalidDefinition, MaxTasks)
	}
	totalBytes := len(d.ID) + len(d.Name) + len(d.Description)
	taskIDs := make(map[string]struct{}, len(d.Tasks))
	for _, task := range d.Tasks {
		if !validIdentifier(task.ID) {
			return fmt.Errorf("%w: invalid task ID %q", ErrInvalidDefinition, task.ID)
		}
		if _, exists := taskIDs[task.ID]; exists {
			return fmt.Errorf("%w: duplicate task ID %q", ErrInvalidDefinition, task.ID)
		}
		taskIDs[task.ID] = struct{}{}
		if strings.TrimSpace(task.Title) == "" || len(task.Title) > MaxTaskTitleBytes || !utf8.ValidString(task.Title) {
			return fmt.Errorf("%w: task %q requires a title of at most %d bytes", ErrInvalidDefinition, task.ID, MaxTaskTitleBytes)
		}
		if strings.TrimSpace(task.Prompt) == "" || len(task.Prompt) > MaxTaskPromptBytes || !utf8.ValidString(task.Prompt) {
			return fmt.Errorf("%w: task %q requires a prompt of at most %d bytes", ErrInvalidDefinition, task.ID, MaxTaskPromptBytes)
		}
		if _, ok := members[task.AgentID]; !ok {
			return fmt.Errorf("%w: task %q is assigned to an agent outside this team", ErrInvalidDefinition, task.ID)
		}
		if len(task.ContextFrom) > MaxTasks-1 {
			return fmt.Errorf("%w: task %q exceeds the context-source limit", ErrInvalidDefinition, task.ID)
		}
		totalBytes += len(task.ID) + len(task.Title) + len(task.AgentID) + len(task.Prompt)
		for _, dependency := range task.DependsOn {
			totalBytes += len(dependency)
		}
		for _, sourceID := range task.ContextFrom {
			if strings.TrimSpace(sourceID) != sourceID {
				return fmt.Errorf("%w: task %q has an invalid context source ID", ErrInvalidDefinition, task.ID)
			}
			totalBytes += len(sourceID)
		}
		if totalBytes > MaxTotalDefinitionBytes {
			return fmt.Errorf("%w: definition exceeds %d bytes", ErrInvalidDefinition, MaxTotalDefinitionBytes)
		}
	}
	if _, err := TopologicalOrder(d); err != nil {
		return err
	}
	return nil
}

// TopologicalOrder returns a deterministic task order. Independent tasks are
// ordered by task ID; dependencies always precede the task that requires them.
func TopologicalOrder(d Definition) ([]Task, error) {
	byID := make(map[string]Task, len(d.Tasks))
	for _, task := range d.Tasks {
		if _, exists := byID[task.ID]; exists {
			return nil, fmt.Errorf("%w: duplicate task ID %q", ErrInvalidDefinition, task.ID)
		}
		byID[task.ID] = task
	}
	indegree := make(map[string]int, len(d.Tasks))
	dependents := make(map[string][]string, len(d.Tasks))
	for _, task := range d.Tasks {
		seen := make(map[string]struct{}, len(task.DependsOn))
		prerequisites := append(append([]string(nil), task.DependsOn...), task.ContextFrom...)
		for _, dependency := range prerequisites {
			dependency = strings.TrimSpace(dependency)
			if dependency == task.ID {
				return nil, fmt.Errorf("%w: task %q cannot depend on itself", ErrInvalidDefinition, task.ID)
			}
			if _, exists := byID[dependency]; !exists {
				return nil, fmt.Errorf("%w: task %q depends on unknown task %q", ErrInvalidDefinition, task.ID, dependency)
			}
			if _, exists := seen[dependency]; exists {
				return nil, fmt.Errorf("%w: task %q contains duplicate dependency %q", ErrInvalidDefinition, task.ID, dependency)
			}
			seen[dependency] = struct{}{}
			indegree[task.ID]++
			dependents[dependency] = append(dependents[dependency], task.ID)
		}
	}
	ready := make([]string, 0, len(d.Tasks))
	for id := range byID {
		if indegree[id] == 0 { ready = append(ready, id) }
	}
	sort.Strings(ready)
	order := make([]Task, 0, len(d.Tasks))
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		order = append(order, byID[id])
		next := dependents[id]
		sort.Strings(next)
		for _, dependent := range next {
			indegree[dependent]--
			if indegree[dependent] == 0 {
				ready = append(ready, dependent)
				sort.Strings(ready)
			}
		}
	}
	if len(order) != len(d.Tasks) {
		return nil, fmt.Errorf("%w: task dependencies contain a cycle", ErrInvalidDefinition)
	}
	return order, nil
}

func validIdentifier(value string) bool {
	if len(value) == 0 || len(value) > 64 { return false }
	for i, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (i > 0 && (r == '_' || r == '-')) {
			continue
		}
		return false
	}
	return true
}
