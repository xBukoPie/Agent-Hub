package agentruntime

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openTestTaskHistory(t *testing.T) *TaskHistoryStore {
	t.Helper()
	store, err := OpenTaskHistoryStore(filepath.Join(t.TempDir(), "agent-tasks.db"))
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func sampleHistorySummary(id string) TaskHistorySummary {
	return TaskHistorySummary{
		TaskID: id, AgentID: "researcher", AgentName: "Research Agent",
		ProviderID: "provider-a", ModelID: "model-a",
		Task: "Compare two approaches.",
	}
}

func TestTaskHistoryPersistsTaskResultAndEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-tasks.db")
	store, err := OpenTaskHistoryStore(path)
	if err != nil { t.Fatal(err) }
	record := sampleHistorySummary("history-1")
	if err := store.StartOrResume(record, true); err != nil { t.Fatal(err) }
	result := TaskResult{
		TaskID: record.TaskID, Status: "generated", Message: "done",
		Output: "Comparison complete.", InputTokens: 21, OutputTokens: 13,
		Skills: []SkillActivation{{Name: "research", Checksum: "sha256:abc"}},
		ToolExecutions: []ToolExecutionSummary{{ToolID: "utility.calculator", ExecutionID: "execution-1", Status: "completed", DurationMillis: 2}},
		StartedAt: time.Now().UTC().Add(-time.Second), FinishedAt: time.Now().UTC(),
	}
	if err := store.Finish(record.TaskID, result, nil); err != nil { t.Fatal(err) }
	if err := store.Close(); err != nil { t.Fatal(err) }

	reopened, err := OpenTaskHistoryStore(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	got, err := reopened.Get(record.TaskID)
	if err != nil { t.Fatal(err) }
	if got.Status != "completed" || got.Output != result.Output || got.InputTokens != 21 || got.OutputTokens != 13 {
		t.Fatalf("task result was not persisted: %#v", got)
	}
	if len(got.Skills) != 1 || got.Skills[0].Checksum != "sha256:abc" {
		t.Fatalf("skill provenance was not persisted: %#v", got.Skills)
	}
	if len(got.ToolExecutions) != 1 || got.ToolExecutions[0].ToolID != "utility.calculator" || got.ToolExecutions[0].Status != "completed" {
		t.Fatalf("tool execution trace was not persisted: %#v", got.ToolExecutions)
	}
	if len(got.Events) != 2 || got.Events[0].Status != "running" || got.Events[1].Status != "completed" {
		t.Fatalf("unexpected lifecycle events: %#v", got.Events)
	}
}

func TestTaskHistoryApprovalRetryUsesOneRecord(t *testing.T) {
	store := openTestTaskHistory(t)
	record := sampleHistorySummary("approval-1")
	if err := store.StartOrResume(record, false); err != nil { t.Fatal(err) }
	if err := store.Finish(record.TaskID, TaskResult{Status: "approval_required", Message: "approval needed"}, nil); err != nil { t.Fatal(err) }
	if err := store.StartOrResume(record, true); err != nil { t.Fatal(err) }
	if err := store.Finish(record.TaskID, TaskResult{Status: "generated", Output: "approved result"}, nil); err != nil { t.Fatal(err) }
	got, err := store.Get(record.TaskID)
	if err != nil { t.Fatal(err) }
	if got.Status != "completed" || got.Output != "approved result" {
		t.Fatalf("approved retry did not finish the original record: %#v", got)
	}
	want := []string{"running", "approval_required", "running", "completed"}
	if len(got.Events) != len(want) { t.Fatalf("expected one record with four lifecycle events, got %#v", got.Events) }
	for i, status := range want {
		if got.Events[i].Status != status { t.Fatalf("event %d: expected %s, got %s", i, status, got.Events[i].Status) }
	}
	if err := store.StartOrResume(record, true); !errors.Is(err, ErrTaskAlreadyExists) {
		t.Fatalf("completed task ID should not be reusable: %v", err)
	}
}

func TestTaskHistoryRejectsMismatchedOrDuplicateRunningTask(t *testing.T) {
	store := openTestTaskHistory(t)
	record := sampleHistorySummary("duplicate-1")
	if err := store.StartOrResume(record, false); err != nil { t.Fatal(err) }
	if err := store.StartOrResume(record, false); !errors.Is(err, ErrTaskAlreadyExists) {
		t.Fatalf("expected duplicate running task to be rejected, got %v", err)
	}
	changed := record
	changed.Task = "Different task."
	if err := store.StartOrResume(changed, true); err == nil {
		t.Fatal("same task ID must not be reusable for different task data")
	}
}

func TestTaskHistoryRecoversInterruptedTasksAndSupportsDeletion(t *testing.T) {
	store := openTestTaskHistory(t)
	record := sampleHistorySummary("interrupted-1")
	if err := store.StartOrResume(record, false); err != nil { t.Fatal(err) }
	if err := store.RecoverInterrupted(); err != nil { t.Fatal(err) }
	got, err := store.Get(record.TaskID)
	if err != nil { t.Fatal(err) }
	if got.Status != "interrupted" || got.FinishedAt == nil || got.FinishedAt.IsZero() {
		t.Fatalf("running task was not marked interrupted: %#v", got)
	}
	if len(got.Events) != 2 || got.Events[1].Status != "interrupted" {
		t.Fatalf("interruption event missing: %#v", got.Events)
	}
	items, err := store.List(10, 0)
	if err != nil || len(items) != 1 { t.Fatalf("unexpected history list: %#v, %v", items, err) }
	if err := store.Delete(record.TaskID); err != nil { t.Fatal(err) }
	if _, err := store.Get(record.TaskID); !errors.Is(err, ErrTaskHistoryNotFound) {
		t.Fatalf("deleted history record still exists: %v", err)
	}
}

func TestTaskHistoryMapsFailuresAndCancellation(t *testing.T) {
	store := openTestTaskHistory(t)
	for _, test := range []struct{ id, providerStatus, want string }{
		{"blocked-1", "blocked", "blocked"},
		{"cancelled-1", "cancelled", "cancelled"},
		{"error-1", "error", "failed"},
	} {
		record := sampleHistorySummary(test.id)
		if err := store.StartOrResume(record, true); err != nil { t.Fatal(err) }
		if err := store.Finish(test.id, TaskResult{Status: test.providerStatus, Message: test.providerStatus}, nil); err != nil { t.Fatal(err) }
		got, err := store.Get(test.id)
		if err != nil { t.Fatal(err) }
		if got.Status != test.want { t.Fatalf("%s: expected %s, got %s", test.id, test.want, got.Status) }
	}
}

func TestTaskHistoryCannotDeleteRunningTask(t *testing.T) {
	store := openTestTaskHistory(t)
	record := sampleHistorySummary("active-delete")
	if err := store.StartOrResume(record, false); err != nil { t.Fatal(err) }
	if err := store.Delete(record.TaskID); !errors.Is(err, ErrTaskAlreadyRunning) {
		t.Fatalf("expected running task deletion to be rejected, got %v", err)
	}
	if _, err := store.Get(record.TaskID); err != nil {
		t.Fatalf("running task record should remain available: %v", err)
	}
	if err := store.Finish(record.TaskID, TaskResult{Status: "approval_required", Message: "pending tool approval", ToolExecutions: []ToolExecutionSummary{{ToolID: "utility.calculator", Status: "approval_required"}}}, nil); err != nil { t.Fatal(err) }
	if err := store.Delete(record.TaskID); !errors.Is(err, ErrTaskAlreadyRunning) {
		t.Fatalf("pending approval task must not be deletable: %v", err)
	}
}

func TestTaskHistoryListSupportsPagination(t *testing.T) {
	store := openTestTaskHistory(t)
	for _, id := range []string{"page-a", "page-b", "page-c"} {
		record := sampleHistorySummary(id)
		if err := store.StartOrResume(record, true); err != nil { t.Fatal(err) }
		if err := store.Finish(id, TaskResult{Status: "generated", Output: id}, nil); err != nil { t.Fatal(err) }
	}
	first, err := store.List(2, 0)
	if err != nil { t.Fatal(err) }
	second, err := store.List(2, 2)
	if err != nil { t.Fatal(err) }
	if len(first) != 2 || len(second) != 1 {
		t.Fatalf("unexpected history pages: first=%d second=%d", len(first), len(second))
	}
	seen := map[string]bool{}
	for _, item := range append(first, second...) {
		if seen[item.TaskID] { t.Fatalf("duplicate task across pages: %s", item.TaskID) }
		seen[item.TaskID] = true
	}
}


func TestTaskHistoryToolApprovalCanResumeOrBeRejected(t *testing.T) {
	store := openTestTaskHistory(t)
	record := sampleHistorySummary("tool-approval-resume")
	if err := store.StartOrResume(record, false); err != nil { t.Fatal(err) }
	if err := store.Finish(record.TaskID, TaskResult{Status: "approval_required", Message: "tool approval", ToolExecutions: []ToolExecutionSummary{{ToolID: "utility.calculator", Status: "approval_required"}}}, nil); err != nil { t.Fatal(err) }
	if err := store.ResumeToolApproval(record.TaskID); err != nil { t.Fatal(err) }
	if err := store.Finish(record.TaskID, TaskResult{Status: "generated", Output: "resumed"}, nil); err != nil { t.Fatal(err) }
	got, err := store.Get(record.TaskID)
	if err != nil { t.Fatal(err) }
	if got.Status != "completed" || got.Output != "resumed" {
		t.Fatalf("tool-approved task did not complete: %#v", got)
	}
	want := []string{"running", "approval_required", "running", "completed"}
	if len(got.Events) != len(want) { t.Fatalf("unexpected tool approval lifecycle: %#v", got.Events) }
	for i, status := range want {
		if got.Events[i].Status != status { t.Fatalf("event %d: want %s, got %s", i, status, got.Events[i].Status) }
	}

	rejected := sampleHistorySummary("tool-approval-rejected")
	if err := store.StartOrResume(rejected, false); err != nil { t.Fatal(err) }
	if err := store.Finish(rejected.TaskID, TaskResult{Status: "approval_required", Message: "tool approval"}, nil); err != nil { t.Fatal(err) }
	if err := store.RejectToolApproval(rejected.TaskID); err != nil { t.Fatal(err) }
	rejectedRecord, err := store.Get(rejected.TaskID)
	if err != nil { t.Fatal(err) }
	if rejectedRecord.Status != "blocked" || !strings.Contains(rejectedRecord.Message, "rejected") {
		t.Fatalf("rejected tool approval was not recorded: %#v", rejectedRecord)
	}
}

func TestTaskHistoryMarksPendingToolApprovalInterruptedOnRestart(t *testing.T) {
	store := openTestTaskHistory(t)
	record := sampleHistorySummary("tool-approval-interrupted")
	if err := store.StartOrResume(record, false); err != nil { t.Fatal(err) }
	if err := store.Finish(record.TaskID, TaskResult{Status: "approval_required", Message: "pending tool approval", ToolExecutions: []ToolExecutionSummary{{ToolID: "utility.calculator", Status: "approval_required"}}}, nil); err != nil { t.Fatal(err) }
	if err := store.RecoverInterrupted(); err != nil { t.Fatal(err) }
	got, err := store.Get(record.TaskID)
	if err != nil { t.Fatal(err) }
	if got.Status != "interrupted" || got.FinishedAt == nil {
		t.Fatalf("pending tool approval was not marked interrupted: %#v", got)
	}
}


// Provider consent has not started inference. Keep its exact task record and
// pinned provider/model available for an explicit one-time continuation.
func TestTaskHistoryPreservesProviderConsentPauseAcrossRestart(t *testing.T) {
	store := openTestTaskHistory(t)
	record := sampleHistorySummary("provider-consent-restart")
	if err := store.StartOrResume(record, false); err != nil { t.Fatal(err) }
	if err := store.Finish(record.TaskID, TaskResult{Status: "approval_required", Message: "provider consent required", ProviderID: record.ProviderID, ModelID: record.ModelID}, nil); err != nil { t.Fatal(err) }
	if err := store.RecoverInterrupted(); err != nil { t.Fatal(err) }
	paused, err := store.Get(record.TaskID)
	if err != nil { t.Fatal(err) }
	if paused.Status != "approval_required" || paused.ProviderID != record.ProviderID || paused.ModelID != record.ModelID {
		t.Fatalf("provider-consent pause was not preserved: %#v", paused)
	}
	if err := store.StartOrResume(record, true); err != nil { t.Fatal(err) }
	if err := store.Finish(record.TaskID, TaskResult{Status: "generated", Output: "continued", ProviderID: record.ProviderID, ModelID: record.ModelID}, nil); err != nil { t.Fatal(err) }
	continued, err := store.Get(record.TaskID)
	if err != nil { t.Fatal(err) }
	if continued.Status != "completed" || continued.Output != "continued" || len(continued.Events) != 4 {
		t.Fatalf("provider-consent continuation did not reuse the original task record: %#v", continued)
	}
}
