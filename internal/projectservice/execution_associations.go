package projectservice

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/xBukoPie/Agent-Hub/internal/projectstore"
)

type executionReferenceValidator func(string) error

// SetExecutionReferenceValidators installs read-only existence checks against
// the authoritative Agent Task and Swarm Run stores.
func (s *Service) SetExecutionReferenceValidators(task, run executionReferenceValidator) {
	s.taskReferenceExists = task
	s.runReferenceExists = run
}

// AddAgentTaskToProject links an existing task as organizational metadata only.
func (s *Service) AddAgentTaskToProject(projectID, taskID string) error {
	if s == nil || s.store == nil || s.taskReferenceExists == nil {
		return errors.New("Agent Task Project association service is unavailable")
	}
	projectID, taskID = strings.TrimSpace(projectID), strings.TrimSpace(taskID)
	if taskID == "" { return errors.New("Agent Task ID is required") }
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	if _, err := s.store.Get(projectID); err != nil { return err }
	if err := s.taskReferenceExists(taskID); err != nil { return fmt.Errorf("Agent Task does not exist: %w", err) }
	return s.store.AddAgentTask(projectID, taskID)
}

func (s *Service) RemoveAgentTaskFromProject(projectID, taskID string) error {
	if s == nil || s.store == nil { return errors.New("Project service is unavailable") }
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	return s.store.RemoveAgentTask(projectID, taskID)
}

func (s *Service) AddSwarmRunToProject(projectID, runID string) error {
	if s == nil || s.store == nil || s.runReferenceExists == nil {
		return errors.New("Swarm Run Project association service is unavailable")
	}
	projectID, runID = strings.TrimSpace(projectID), strings.TrimSpace(runID)
	if runID == "" { return errors.New("Swarm Run ID is required") }
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	if _, err := s.store.Get(projectID); err != nil { return err }
	if err := s.runReferenceExists(runID); err != nil { return fmt.Errorf("Swarm Run does not exist: %w", err) }
	return s.store.AddSwarmRun(projectID, runID)
}

func (s *Service) RemoveSwarmRunFromProject(projectID, runID string) error {
	if s == nil || s.store == nil { return errors.New("Project service is unavailable") }
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	return s.store.RemoveSwarmRun(projectID, runID)
}

func (s *Service) GetProjectExecutionAssociations(projectID string) (projectstore.ExecutionAssociations, error) {
	if s == nil || s.store == nil { return projectstore.ExecutionAssociations{}, errors.New("Project service is unavailable") }
	return s.store.ExecutionAssociations(strings.TrimSpace(projectID))
}

var _ sync.Locker
