package projectservice

import (
	"errors"
	"fmt"
	"strings"

	"github.com/xBukoPie/Agent-Hub/internal/projectstore"
)

type executionReferenceValidator func(string) error
type executionReferenceChecker func(string) (bool, error)

// SetExecutionReferenceValidators installs read-only existence checks against
// the authoritative Agent Task and Swarm Run stores.
func (s *Service) SetExecutionReferenceValidators(task, run executionReferenceValidator) {
	s.taskReferenceExists = task
	s.runReferenceExists = run
}

// SetExecutionReferenceCheckers installs error-aware existence checks used to
// remove stale links without treating storage failures as missing records.
func (s *Service) SetExecutionReferenceCheckers(task, run func(string) (bool, error)) {
	s.taskReferenceCheck = task
	s.runReferenceCheck = run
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
	projectID = strings.TrimSpace(projectID)
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	associations, err := s.store.ExecutionAssociations(projectID)
	if err != nil { return projectstore.ExecutionAssociations{}, err }
	if s.taskReferenceCheck != nil {
		for _, id := range associations.AgentTaskIDs {
			exists, err := s.taskReferenceCheck(id)
			if err != nil { return projectstore.ExecutionAssociations{}, fmt.Errorf("verify Agent Task reference: %w", err) }
			if !exists {
				if _, err := s.store.RemoveAgentTaskReferences(id); err != nil { return projectstore.ExecutionAssociations{}, err }
			}
		}
	}
	if s.runReferenceCheck != nil {
		for _, id := range associations.SwarmRunIDs {
			exists, err := s.runReferenceCheck(id)
			if err != nil { return projectstore.ExecutionAssociations{}, fmt.Errorf("verify Swarm Run reference: %w", err) }
			if !exists {
				if _, err := s.store.RemoveSwarmRunReferences(id); err != nil { return projectstore.ExecutionAssociations{}, err }
			}
		}
	}
	return s.store.ExecutionAssociations(projectID)
}

// RemoveAgentTaskReferences removes a deleted task's links from all Projects.
func (s *Service) RemoveAgentTaskReferences(taskID string) (int, error) {
	if s == nil || s.store == nil { return 0, errors.New("Project service is unavailable") }
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	return s.store.RemoveAgentTaskReferences(taskID)
}

// RemoveSwarmRunReferences removes a deleted run's links from all Projects.
func (s *Service) RemoveSwarmRunReferences(runID string) (int, error) {
	if s == nil || s.store == nil { return 0, errors.New("Project service is unavailable") }
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	return s.store.RemoveSwarmRunReferences(runID)
}

// ReconcileDanglingExecutionReferences removes links whose source records no
// longer exist. Storage errors abort reconciliation rather than deleting links.
func (s *Service) ReconcileDanglingExecutionReferences() (int, int, error) {
	if s == nil || s.store == nil || s.taskReferenceCheck == nil || s.runReferenceCheck == nil {
		return 0, 0, errors.New("Project execution reference reconciliation is unavailable")
	}
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	projects, err := s.store.List(true)
	if err != nil { return 0, 0, err }
	removedTasks, removedRuns := 0, 0
	seenTasks, seenRuns := map[string]struct{}{}, map[string]struct{}{}
	for _, project := range projects {
		associations, err := s.store.ExecutionAssociations(project.ID)
		if err != nil { return removedTasks, removedRuns, err }
		for _, id := range associations.AgentTaskIDs {
			if _, seen := seenTasks[id]; seen { continue }
			seenTasks[id] = struct{}{}
			exists, err := s.taskReferenceCheck(id)
			if err != nil { return removedTasks, removedRuns, fmt.Errorf("verify Agent Task %q: %w", id, err) }
			if !exists {
				count, err := s.store.RemoveAgentTaskReferences(id)
				if err != nil { return removedTasks, removedRuns, err }
				removedTasks += count
			}
		}
		for _, id := range associations.SwarmRunIDs {
			if _, seen := seenRuns[id]; seen { continue }
			seenRuns[id] = struct{}{}
			exists, err := s.runReferenceCheck(id)
			if err != nil { return removedTasks, removedRuns, fmt.Errorf("verify Swarm Run %q: %w", id, err) }
			if !exists {
				count, err := s.store.RemoveSwarmRunReferences(id)
				if err != nil { return removedTasks, removedRuns, err }
				removedRuns += count
			}
		}
	}
	return removedTasks, removedRuns, nil
}

