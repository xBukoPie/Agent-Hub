package agentruntime

import (
	"errors"
	"strings"
	"time"
)

// ApproveToolTask resumes the same in-memory task after the user approves its
// exact pending tool call. The token is never returned to the frontend.
func (s *ProfileTaskService) ApproveToolTask(taskID string) (TaskResult, error) {
	if s == nil || s.runtime == nil || s.history == nil {
		return TaskResult{}, errors.New("profile task service is unavailable")
	}
	s.mu.Lock()
	if s.closed { s.mu.Unlock(); return TaskResult{}, errors.New("profile task service is shutting down") }
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()
	taskID = strings.TrimSpace(taskID)
	if !s.runtime.HasPendingToolApproval(taskID) {
		return TaskResult{}, errors.New("no pending tool approval exists for this task")
	}
	if err := s.history.ResumeToolApproval(taskID); err != nil { return TaskResult{}, err }
	result, runErr := s.runtime.ResumeToolTask(taskID)
	if runErr != nil {
		s.runtime.RejectPendingToolTask(taskID)
		record, _ := s.history.Get(taskID)
		failed := TaskResult{
			TaskID: taskID, AgentID: record.AgentID, AgentName: record.AgentName,
			ProviderID: record.ProviderID, ModelID: record.ModelID,
			Status: "error", Message: runErr.Error(), Skills: []SkillActivation{},
			StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC(),
		}
		if finishErr := s.history.Finish(taskID, failed, runErr); finishErr != nil {
			return failed, errors.Join(runErr, finishErr)
		}
		return failed, runErr
	}
	if err := s.history.Finish(taskID, result, nil); err != nil {
		return result, errors.New("tool task resumed, but its history could not be finalized: " + err.Error())
	}
	return result, nil
}

// RejectToolTask closes a pending approval without invoking the tool or
// generating another model response.
func (s *ProfileTaskService) RejectToolTask(taskID string) (TaskResult, error) {
	if s == nil || s.runtime == nil || s.history == nil {
		return TaskResult{}, errors.New("profile task service is unavailable")
	}
	s.mu.Lock()
	if s.closed { s.mu.Unlock(); return TaskResult{}, errors.New("profile task service is shutting down") }
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()
	taskID = strings.TrimSpace(taskID)
	if !s.runtime.RejectPendingToolTask(taskID) {
		return TaskResult{}, errors.New("no pending tool approval exists for this task")
	}
	if err := s.history.RejectToolApproval(taskID); err != nil { return TaskResult{}, err }
	record, err := s.history.Get(taskID)
	if err != nil { return TaskResult{}, err }
	return TaskResult{
		TaskID: record.TaskID, AgentID: record.AgentID, AgentName: record.AgentName,
		ProviderID: record.ProviderID, ModelID: record.ModelID,
		Status: "blocked", Message: record.Message, Output: record.Output,
		PartialOutput: record.PartialOutput, Skills: record.Skills,
		InputTokens: record.InputTokens, OutputTokens: record.OutputTokens,
		StartedAt: record.StartedAt, FinishedAt: time.Now().UTC(),
		ToolExecutions: record.ToolExecutions,
	}, nil
}
