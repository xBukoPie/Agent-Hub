package agentruntime

import (
	"context"
	"errors"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// TaskHistoryService exposes local task-history reads and explicit deletion.
// Reading history never contacts providers or starts model inference.
type ProjectTaskReferenceCleaner interface {
	RemoveAgentTaskReferences(string) (int, error)
}

type TaskHistoryService struct {
	store *TaskHistoryStore
	projectReferences ProjectTaskReferenceCleaner
}

func NewTaskHistoryService(store *TaskHistoryStore) *TaskHistoryService {
	return &TaskHistoryService{store: store}
}

func (s *TaskHistoryService) SetProjectReferenceCleaner(cleaner ProjectTaskReferenceCleaner) {
	s.projectReferences = cleaner
}

func (s *TaskHistoryService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s == nil || s.store == nil {
		return errors.New("agent task history storage is unavailable")
	}
	return s.store.RecoverInterrupted()
}

func (s *TaskHistoryService) ListTaskHistory(limit, offset int) ([]TaskHistorySummary, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("agent task history storage is unavailable")
	}
	return s.store.List(limit, offset)
}

func (s *TaskHistoryService) GetTaskHistory(taskID string) (TaskHistoryRecord, error) {
	if s == nil || s.store == nil {
		return TaskHistoryRecord{}, errors.New("agent task history storage is unavailable")
	}
	return s.store.Get(taskID)
}

func (s *TaskHistoryService) DeleteTaskHistory(taskID string) error {
	if s == nil || s.store == nil {
		return errors.New("agent task history storage is unavailable")
	}
	if err := s.store.Delete(taskID); err != nil { return err }
	if s.projectReferences != nil {
		if _, err := s.projectReferences.RemoveAgentTaskReferences(taskID); err != nil {
			return fmt.Errorf("Agent Task history was deleted, but Project reference cleanup failed: %w", err)
		}
	}
	return nil
}

