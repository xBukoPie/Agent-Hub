package agentruntime

import (
	"context"
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// TaskHistoryService exposes local task-history reads and explicit deletion.
// Reading history never contacts providers or starts model inference.
type TaskHistoryService struct {
	store *TaskHistoryStore
}

func NewTaskHistoryService(store *TaskHistoryStore) *TaskHistoryService {
	return &TaskHistoryService{store: store}
}

func (s *TaskHistoryService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s == nil || s.store == nil {
		return errors.New("agent task history storage is unavailable")
	}
	return s.store.RecoverInterrupted()
}

func (s *TaskHistoryService) ListTaskHistory(limit int) ([]TaskHistorySummary, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("agent task history storage is unavailable")
	}
	return s.store.List(limit)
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
	return s.store.Delete(taskID)
}

func (s *TaskHistoryService) ServiceShutdown(_ context.Context) error {
	if s == nil || s.store == nil {
		return nil
	}
	return s.store.Close()
}
