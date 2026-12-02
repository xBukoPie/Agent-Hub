package agentruntime

import (
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestTaskHistoryServiceStartupRecoversInterruptedTasks(t *testing.T) {
	store, err := OpenTaskHistoryStore(filepath.Join(t.TempDir(), "agent-tasks.db"))
	if err != nil { t.Fatal(err) }
	if err := store.StartOrResume(sampleHistorySummary("startup-recovery"), false); err != nil { t.Fatal(err) }
	service := NewTaskHistoryService(store)
	if err := service.ServiceStartup(nil, application.ServiceOptions{}); err != nil { t.Fatal(err) }
	record, err := service.GetTaskHistory("startup-recovery")
	if err != nil { t.Fatal(err) }
	if record.Status != "interrupted" { t.Fatalf("expected interrupted state after startup recovery, got %s", record.Status) }
	if err := service.ServiceShutdown(); err != nil { t.Fatal(err) }
}
