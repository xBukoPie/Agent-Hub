package agentruntime

import (
	"path/filepath"
	"time"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestTaskHistoryServiceStartupRecoversInterruptedTasks(t *testing.T) {
	store, err := OpenTaskHistoryStore(filepath.Join(t.TempDir(), "agent-tasks.db"))
	if err != nil { t.Fatal(err) }
	if err := store.StartOrResume(sampleHistorySummary("startup-recovery"), false); err != nil { t.Fatal(err) }
	defer store.Close()
	service := NewTaskHistoryService(store)
	if err := service.ServiceStartup(nil, application.ServiceOptions{}); err != nil { t.Fatal(err) }
	record, err := service.GetTaskHistory("startup-recovery")
	if err != nil { t.Fatal(err) }
	if record.Status != "interrupted" { t.Fatalf("expected interrupted state after startup recovery, got %s", record.Status) }
}

type testProjectTaskCleaner struct {
	removed []string
	err error
}

func (c *testProjectTaskCleaner) RemoveAgentTaskReferences(taskID string) (int, error) {
	c.removed = append(c.removed, taskID)
	return 1, c.err
}

func TestDeleteTaskHistoryCleansProjectReferences(t *testing.T) {
	store, err := OpenTaskHistoryStore(filepath.Join(t.TempDir(), "agent-tasks.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	record := sampleHistorySummary("delete-project-reference")
	if err := store.StartOrResume(record, true); err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	result := TaskResult{TaskID: record.TaskID, Status: "generated", StartedAt: now, FinishedAt: now}
	if err := store.Finish(record.TaskID, result, nil); err != nil { t.Fatal(err) }

	cleaner := &testProjectTaskCleaner{}
	service := NewTaskHistoryService(store)
	service.SetProjectReferenceCleaner(cleaner)
	if err := service.DeleteTaskHistory(record.TaskID); err != nil { t.Fatal(err) }
	if len(cleaner.removed) != 1 || cleaner.removed[0] != record.TaskID {
		t.Fatalf("Project cleanup calls = %#v, want deleted task ID", cleaner.removed)
	}
	if _, err := store.Get(record.TaskID); err != ErrTaskHistoryNotFound {
		t.Fatalf("deleted task lookup error = %v, want ErrTaskHistoryNotFound", err)
	}
}

