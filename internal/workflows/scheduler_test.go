package workflows

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

type schedulerRunnerFake struct {
	active bool
	activeErr error
	startErr error
	starts int
	workflowID string
}

func (f *schedulerRunnerFake) HasActiveRun() (bool, error) {
	return f.active, f.activeErr
}

func (f *schedulerRunnerFake) StartWorkflowRun(workflowID string) (Run, error) {
	f.starts++
	f.workflowID = workflowID
	if f.startErr != nil {
		return Run{}, f.startErr
	}
	return Run{ID: "run-scheduled-1"}, nil
}

func newSchedulerTestService(t *testing.T, schedule WorkflowSchedule, runner *schedulerRunnerFake) (*SchedulerService, *ScheduleStore) {
	t.Helper()
	definitions, err := OpenStore(filepath.Join(t.TempDir(), "workflows.json"))
	if err != nil { t.Fatal(err) }
	if _, err := definitions.Save(validDefinition()); err != nil { t.Fatal(err) }
	store, err := OpenScheduleStore(filepath.Join(t.TempDir(), "workflow-schedules.json"))
	if err != nil { t.Fatal(err) }
	if err := store.Save(schedule); err != nil { t.Fatal(err) }
	return NewSchedulerService(store, definitions, runner), store
}

func TestSchedulerStartsDueScheduleOnlyOnce(t *testing.T) {
	now := time.Date(2026, 12, 3, 8, 30, 0, 0, time.UTC)
	schedule := validSchedule()
	schedule.NextRunAt = now
	runner := &schedulerRunnerFake{}
	service, store := newSchedulerTestService(t, schedule, runner)
	if err := service.processDue(now); err != nil { t.Fatal(err) }
	if err := service.processDue(now); err != nil { t.Fatal(err) }
	if runner.starts != 1 || runner.workflowID != schedule.WorkflowID {
		t.Fatalf("scheduled starts = %d for %q", runner.starts, runner.workflowID)
	}
	got, err := store.Get(schedule.ID)
	if err != nil { t.Fatal(err) }
	if got.LastOutcome != "started" || got.LastRunID != "run-scheduled-1" || got.LastRunAt == nil {
		t.Fatalf("unexpected scheduled run metadata: %#v", got)
	}
	if !got.NextRunAt.After(now) { t.Fatalf("next run was not advanced: %s", got.NextRunAt) }
}

func TestSchedulerSkipsDueScheduleWhileAnotherRunIsActive(t *testing.T) {
	now := time.Date(2026, 12, 3, 8, 30, 0, 0, time.UTC)
	schedule := validSchedule()
	schedule.NextRunAt = now
	runner := &schedulerRunnerFake{active: true}
	service, store := newSchedulerTestService(t, schedule, runner)
	if err := service.processDue(now); err != nil { t.Fatal(err) }
	got, err := store.Get(schedule.ID)
	if err != nil { t.Fatal(err) }
	if runner.starts != 0 || got.LastOutcome != "skipped_busy" || got.LastRunID != "" {
		t.Fatalf("busy schedule was not skipped: starts=%d schedule=%#v", runner.starts, got)
	}
}

func TestSchedulerSkipsStaleDueOccurrenceWithoutCatchUp(t *testing.T) {
	now := time.Date(2026, 12, 3, 8, 32, 0, 0, time.UTC)
	schedule := validSchedule()
	schedule.NextRunAt = now.Add(-2 * time.Minute)
	runner := &schedulerRunnerFake{}
	service, store := newSchedulerTestService(t, schedule, runner)
	if err := service.processDue(now); err != nil { t.Fatal(err) }
	got, err := store.Get(schedule.ID)
	if err != nil { t.Fatal(err) }
	if runner.starts != 0 || got.LastOutcome != "missed" || !got.NextRunAt.After(now) {
		t.Fatalf("stale occurrence was not skipped: starts=%d schedule=%#v", runner.starts, got)
	}
}

func TestSchedulerAdvancesMissedOccurrencesAtStartup(t *testing.T) {
	now := time.Date(2026, 12, 3, 8, 32, 0, 0, time.UTC)
	schedule := validSchedule()
	schedule.NextRunAt = now.Add(-2 * time.Minute)
	runner := &schedulerRunnerFake{}
	service, store := newSchedulerTestService(t, schedule, runner)
	if err := service.advanceMissedSchedules(now); err != nil { t.Fatal(err) }
	got, err := store.Get(schedule.ID)
	if err != nil { t.Fatal(err) }
	if runner.starts != 0 || got.LastOutcome != "missed" || !got.NextRunAt.After(now) {
		t.Fatalf("startup catch-up was not skipped: starts=%d schedule=%#v", runner.starts, got)
	}
}

func TestSchedulerDoesNotRunDisabledSchedules(t *testing.T) {
	now := time.Date(2026, 12, 3, 8, 30, 0, 0, time.UTC)
	schedule := validSchedule()
	schedule.Enabled = false
	schedule.NextRunAt = now
	runner := &schedulerRunnerFake{}
	service, store := newSchedulerTestService(t, schedule, runner)
	if err := service.processDue(now); err != nil { t.Fatal(err) }
	got, err := store.Get(schedule.ID)
	if err != nil { t.Fatal(err) }
	if runner.starts != 0 || got.LastOutcome != "" {
		t.Fatalf("disabled schedule triggered: starts=%d schedule=%#v", runner.starts, got)
	}
}

func TestSchedulerRecordsDispatchErrorsAndDoesNotRetryOccurrence(t *testing.T) {
	now := time.Date(2026, 12, 3, 8, 30, 0, 0, time.UTC)
	schedule := validSchedule()
	schedule.NextRunAt = now
	runner := &schedulerRunnerFake{startErr: errors.New("provider runtime unavailable")}
	service, store := newSchedulerTestService(t, schedule, runner)
	if err := service.processDue(now); err != nil { t.Fatal(err) }
	got, err := store.Get(schedule.ID)
	if err != nil { t.Fatal(err) }
	if got.LastOutcome != "failed_to_start" || got.LastMessage == "" || !got.NextRunAt.After(now) {
		t.Fatalf("dispatch failure was not recorded: %#v", got)
	}
}

func TestSchedulerMarksInterruptedDispatchOnRestart(t *testing.T) {
	now := time.Date(2026, 12, 3, 8, 32, 0, 0, time.UTC)
	schedule := validSchedule()
	schedule.NextRunAt = now.Add(time.Hour)
	schedule.LastOutcome = "starting"
	runner := &schedulerRunnerFake{}
	service, store := newSchedulerTestService(t, schedule, runner)
	if err := service.advanceMissedSchedules(now); err != nil { t.Fatal(err) }
	got, err := store.Get(schedule.ID)
	if err != nil { t.Fatal(err) }
	if got.LastOutcome != "interrupted" || got.LastMessage == "" {
		t.Fatalf("interrupted dispatch was not reconciled: %#v", got)
	}
	if runner.starts != 0 { t.Fatalf("restart unexpectedly launched a workflow: %d", runner.starts) }
}
