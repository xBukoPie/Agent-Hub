package workflows

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScheduleStorePersistsSchedulesAndDefaultsToAppOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "workflow-schedules.json")
	store, err := OpenScheduleStore(path)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.RuntimeMode != RuntimeModeAppOpen {
		t.Fatalf("default runtime mode = %q, want %q", settings.RuntimeMode, RuntimeModeAppOpen)
	}
	schedule := validSchedule()
	schedule.NextRunAt = time.Date(2026, 12, 4, 8, 30, 0, 0, time.UTC)
	if err := store.Save(schedule); err != nil {
		t.Fatal(err)
	}
	items, err := store.List()
	if err != nil || len(items) != 1 {
		t.Fatalf("List() = %d, %v", len(items), err)
	}
	got, err := store.Get(schedule.ID)
	if err != nil || got.WorkflowID != schedule.WorkflowID {
		t.Fatalf("Get() = %#v, %v", got, err)
	}
	if got.Weekdays == nil {
		t.Fatal("daily schedule weekdays should serialize as an empty array")
	}
	if found, err := store.HasWorkflowSchedules(schedule.WorkflowID); err != nil || !found {
		t.Fatalf("schedule reference was not found: found=%v err=%v", found, err)
	}
	if err := store.SetRuntimeMode(RuntimeModeBackground); err != nil {
		t.Fatal(err)
	}
	settings, err = store.GetSettings()
	if err != nil || settings.RuntimeMode != RuntimeModeBackground {
		t.Fatalf("updated runtime settings = %#v, %v", settings, err)
	}
	if err := store.Delete(schedule.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(schedule.ID); !errors.Is(err, ErrScheduleNotFound) {
		t.Fatalf("expected ErrScheduleNotFound, got %v", err)
	}
	if found, err := store.HasWorkflowSchedules(schedule.WorkflowID); err != nil || found {
		t.Fatalf("deleted schedule still references workflow: found=%v err=%v", found, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("schedule store file missing: %v", err)
	}
}

func TestScheduleStoreRejectsUnknownFieldsAndUnsupportedSchema(t *testing.T) {
	tests := map[string]string{
		"unknown field": `{"schemaVersion":1,"runtimeMode":"app_open","schedules":[],"unexpected":true}`,
		"unsupported schema": `{"schemaVersion":2,"runtimeMode":"app_open","schedules":[]}`,
		"invalid runtime mode": `{"schemaVersion":1,"runtimeMode":"always_on","schedules":[]}`,
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "workflow-schedules.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := OpenScheduleStore(path); err == nil {
				t.Fatal("expected malformed schedule store to be rejected")
			}
		})
	}
}
