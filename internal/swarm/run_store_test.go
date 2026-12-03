package swarm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/agentruntime"
)

func TestRunStorePersistsAndRecoversInterruptedRuns(t *testing.T) {
	store, err := OpenRunStore(filepath.Join(t.TempDir(), "runs.json"))
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	definition := testDefinition("recover", []Task{{ID:"a", Title:"A", AgentID:"worker", Prompt:"Do A."}})
	run := Run{
		ID:"r0123456789abcdef0123456789abcdef", DefinitionID:definition.ID,
		DefinitionName:definition.Name, Definition:definition, Status:"running",
		CurrentNodeID:"a", Nodes:[]RunNode{{TaskID:"a", Status:"running", ChildTaskID:"swarm-r0123456789abcdef0123456789abcdef-a"}},
		CreatedAt:now, UpdatedAt:now, StartedAt:now,
	}
	if err := store.Create(run); err != nil { t.Fatal(err) }
	if err := store.RecoverInterrupted(); err != nil { t.Fatal(err) }
	got, err := store.Get(run.ID)
	if err != nil { t.Fatal(err) }
	if got.Status != "interrupted" || got.Nodes[0].Status != "interrupted" {
		t.Fatalf("active run was not recovered as interrupted: %#v", got)
	}
	if got.Nodes[0].ChildTaskID != run.Nodes[0].ChildTaskID {
		t.Fatal("recovery changed the child task reference")
	}
}

func TestRunStoreRejectsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":1,"runs":[],"unexpected":true}`), 0o600); err != nil { t.Fatal(err) }
	store, err := OpenRunStore(path)
	if err == nil || store != nil { t.Fatal("expected unknown run-store field to be rejected") }
}

type testProfileRepository struct { items map[string]agentruntime.AgentProfile }

func (p *testProfileRepository) Get(id string) (agentruntime.AgentProfile, error) {
	profile, ok := p.items[id]
	if !ok { return agentruntime.AgentProfile{}, errors.New("profile not found") }
	return profile, nil
}

type testTaskHistory struct {
	mu sync.Mutex
	items map[string]agentruntime.TaskHistoryRecord
}

func newTestTaskHistory() *testTaskHistory { return &testTaskHistory{items:make(map[string]agentruntime.TaskHistoryRecord)} }

func (h *testTaskHistory) Get(id string) (agentruntime.TaskHistoryRecord, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	record, ok := h.items[id]
	if !ok { return agentruntime.TaskHistoryRecord{}, errors.New("task history not found") }
	return record, nil
}

func (h *testTaskHistory) put(record agentruntime.TaskHistoryRecord) {
	h.mu.Lock()
	h.items[record.TaskID] = record
	h.mu.Unlock()
}

type testTaskRunner struct {
	mu sync.Mutex
	history *testTaskHistory
	calls []agentruntime.ProfileTaskInput
	sequences map[string][]agentruntime.TaskResult
	pending map[string]bool
	cancelSignals map[string]chan struct{}
	blockTaskSuffix string
	blockAll bool
	active int
	maxActive int
	releaseAll chan struct{}
	started chan string
}

func newTestTaskRunner(history *testTaskHistory) *testTaskRunner {
	return &testTaskRunner{
		history:history, sequences:make(map[string][]agentruntime.TaskResult),
		pending:make(map[string]bool), cancelSignals:make(map[string]chan struct{}),
		started:make(chan string, 8),
	}
}

func (r *testTaskRunner) RunProfileTask(input agentruntime.ProfileTaskInput) (agentruntime.TaskResult, error) {
	r.mu.Lock()
	r.calls = append(r.calls, input)
	r.active++
	if r.active > r.maxActive { r.maxActive = r.active }
	nodeID := input.TaskID[strings.LastIndex(input.TaskID, "-")+1:]
	var result agentruntime.TaskResult
	if sequence := r.sequences[nodeID]; len(sequence) > 0 {
		result = sequence[0]
		r.sequences[nodeID] = sequence[1:]
	} else {
		result = agentruntime.TaskResult{Status:"generated", Output:"output-"+nodeID, ProviderID:"provider", ModelID:"model"}
	}
	block := r.blockAll || r.blockTaskSuffix == nodeID
	var signal chan struct{}
	if block && !r.blockAll {
		signal = make(chan struct{})
		r.cancelSignals[input.TaskID] = signal
	}
	if result.Status == "approval_required" && r.pending[nodeID] {
		r.pending[input.TaskID] = true
	}
	r.mu.Unlock()

	if block {
		r.started <- input.TaskID
		if r.blockAll { <-r.releaseAll } else { <-signal }
		if r.blockTaskSuffix == nodeID {
			result = agentruntime.TaskResult{TaskID:input.TaskID, AgentID:input.AgentID, Status:"cancelled", Message:"cancelled"}
		}
	}
	r.mu.Lock()
	r.active--
	r.mu.Unlock()

	historyStatus := result.Status
	if historyStatus == "generated" { historyStatus = "completed" }
	r.history.put(agentruntime.TaskHistoryRecord{
		TaskHistorySummary:agentruntime.TaskHistorySummary{
			TaskID:input.TaskID, AgentID:input.AgentID, AgentName:"Worker",
			ProviderID:result.ProviderID, ModelID:result.ModelID, Task:input.Task, Status:historyStatus, Message:result.Message,
		},
		Output:result.Output,
	})
	result.TaskID = input.TaskID
	result.AgentID = input.AgentID
	result.AgentName = "Worker"
	return result, nil
}

func (r *testTaskRunner) CancelProfileTask(taskID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	signal := r.cancelSignals[taskID]
	if signal == nil { return false }
	delete(r.cancelSignals, taskID)
	close(signal)
	return true
}

func (r *testTaskRunner) HasPendingToolApproval(taskID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pending[taskID]
}

func (r *testTaskRunner) GetPendingToolApproval(taskID string) (agentruntime.PendingToolApproval, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.pending[taskID] {
		return agentruntime.PendingToolApproval{}, false
	}
	return agentruntime.PendingToolApproval{
		ToolID: "test.tool", ToolName: "Test tool",
		Description: "Test approval details", Arguments: "{}",
	}, true
}

func (r *testTaskRunner) setPending(nodeID string, pending bool) {
	r.mu.Lock()
	r.pending[nodeID] = pending
	r.mu.Unlock()
}

func (r *testTaskRunner) callSnapshot() []agentruntime.ProfileTaskInput {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]agentruntime.ProfileTaskInput(nil), r.calls...)
}

func newTestSwarmService(t *testing.T, runner *testTaskRunner, history *testTaskHistory) *Service {
	t.Helper()
	dir := t.TempDir()
	definitions, err := Open(filepath.Join(dir, "definitions.json"))
	if err != nil { t.Fatal(err) }
	runs, err := OpenRunStore(filepath.Join(dir, "runs.json"))
	if err != nil { t.Fatal(err) }
	profiles := &testProfileRepository{items:map[string]agentruntime.AgentProfile{
		"worker":{ID:"worker", Name:"Worker", ProviderID:"provider", ModelID:"model"},
	}}
	return NewService(definitions, runs, profiles, runner, history)
}

func testDefinition(id string, tasks []Task) Definition {
	return Definition{ID:id, Name:"Test Swarm", MemberIDs:[]string{"worker"}, Tasks:tasks}
}

func waitForRunStatus(t *testing.T, service *Service, runID, status string) Run {
	t.Helper()
	deadline := time.Now().Add(3*time.Second)
	for time.Now().Before(deadline) {
		run, err := service.GetSwarmRun(runID)
		if err == nil && run.Status == status { return run }
		time.Sleep(5*time.Millisecond)
	}
	run, err := service.GetSwarmRun(runID)
	if err != nil { t.Fatal(err) }
	t.Fatalf("run status = %q, want %q; message=%q", run.Status, status, run.Message)
	return Run{}
}

func TestSwarmRunExecutesTopologicallyAndHandsOffOnlyDirectDependencies(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	service := newTestSwarmService(t, runner, history)
	definition := testDefinition("pipeline", []Task{
		{ID:"c", Title:"C", AgentID:"worker", Prompt:"Do C.", DependsOn:[]string{"b"}},
		{ID:"a", Title:"A", AgentID:"worker", Prompt:"Do A."},
		{ID:"b", Title:"B", AgentID:"worker", Prompt:"Do B.", DependsOn:[]string{"a"}},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }
	completed := waitForRunStatus(t, service, run.ID, "completed")
	if len(completed.Nodes) != 3 { t.Fatalf("unexpected run nodes: %#v", completed.Nodes) }
	calls := runner.callSnapshot()
	if len(calls) != 3 { t.Fatalf("child calls = %d, want 3", len(calls)) }
	wantOrder := []string{"-a", "-b", "-c"}
	for i, suffix := range wantOrder {
		if !strings.HasSuffix(calls[i].TaskID, suffix) { t.Fatalf("call %d task ID = %q, want suffix %q", i, calls[i].TaskID, suffix) }
	}
	if !strings.Contains(calls[1].Task, "output-a") { t.Fatal("dependent task did not receive its direct dependency output") }
	if !strings.Contains(calls[2].Task, "output-b") || strings.Contains(calls[2].Task, "output-a") {
		t.Fatal("task C should receive only direct dependency B's output")
	}
}

func TestSwarmRunPausesForProviderConsentAndDoesNotReplayCompletedNodes(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	runner.sequences["a"] = []agentruntime.TaskResult{
		{Status:"approval_required", Message:"provider consent required", ProviderID:"provider", ModelID:"model"},
		{Status:"generated", Output:"approved result", ProviderID:"provider", ModelID:"model"},
	}
	service := newTestSwarmService(t, runner, history)
	definition := testDefinition("approval", []Task{
		{ID:"pre", Title:"Pre", AgentID:"worker", Prompt:"Complete first."},
		{ID:"a", Title:"A", AgentID:"worker", Prompt:"Do A.", DependsOn:[]string{"pre"}},
		{ID:"b", Title:"B", AgentID:"worker", Prompt:"Do B.", DependsOn:[]string{"a"}},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }
	waitForRunStatus(t, service, run.ID, "approval_required")
	if _, err := service.ContinueSwarmRun(run.ID, true); err != nil { t.Fatal(err) }
	waitForRunStatus(t, service, run.ID, "completed")
	calls := runner.callSnapshot()
	var preCalls, aCalls, bCalls int
	var approvedRetry *agentruntime.ProfileTaskInput
	for i := range calls {
		call := calls[i]
		switch {
		case strings.HasSuffix(call.TaskID, "-pre"):
			preCalls++
		case strings.HasSuffix(call.TaskID, "-a"):
			aCalls++
			if call.Consent { approvedRetry = &calls[i] }
		case strings.HasSuffix(call.TaskID, "-b"):
			bCalls++
		}
	}
	if preCalls != 1 || aCalls != 2 || bCalls != 1 {
		t.Fatalf("completed children were replayed or skipped: pre=%d A=%d B=%d", preCalls, aCalls, bCalls)
	}
	if approvedRetry == nil || approvedRetry.ProviderID != "provider" || approvedRetry.ModelID != "model" {
		t.Fatalf("provider approval retry did not pin the selected route: %#v", approvedRetry)
	}
}

func TestSwarmRunWaitsForExistingToolApprovalFlow(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	runner.sequences["a"] = []agentruntime.TaskResult{{Status:"approval_required", Message:"tool approval required", ProviderID:"provider", ModelID:"model"}}
	runner.setPending("a", true)
	service := newTestSwarmService(t, runner, history)
	definition := testDefinition("tool-approval", []Task{{ID:"a", Title:"A", AgentID:"worker", Prompt:"Use an approved tool."}})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }
	paused := waitForRunStatus(t, service, run.ID, "approval_required")
	childID := paused.Nodes[0].ChildTaskID
	if _, err := service.ContinueSwarmRun(run.ID, true); err != nil { t.Fatal(err) }
	time.Sleep(30*time.Millisecond)
	if len(runner.callSnapshot()) != 1 { t.Fatal("swarm retried a child instead of waiting for the existing tool approval flow") }
	runner.setPending("a", false)
	record, _ := history.Get(childID)
	record.Status = "completed"
	record.Output = "tool-approved result"
	history.put(record)
	if _, err := service.ContinueSwarmRun(run.ID, false); err != nil { t.Fatal(err) }
	waitForRunStatus(t, service, run.ID, "completed")
	if len(runner.callSnapshot()) != 1 { t.Fatal("completed tool-approved child was executed again") }
}

func TestCancelSwarmRunCancelsActiveChildAndPreventsDownstreamTasks(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	runner.blockTaskSuffix = "a"
	service := newTestSwarmService(t, runner, history)
	definition := testDefinition("cancel", []Task{
		{ID:"a", Title:"A", AgentID:"worker", Prompt:"Wait."},
		{ID:"b", Title:"B", AgentID:"worker", Prompt:"Must not run.", DependsOn:[]string{"a"}},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }
	<-runner.started
	if _, err := service.CancelSwarmRun(run.ID); err != nil { t.Fatal(err) }
	cancelled := waitForRunStatus(t, service, run.ID, "cancelled")
	if cancelled.Nodes[1].Status != "pending" { t.Fatalf("downstream node unexpectedly started: %#v", cancelled.Nodes[1]) }
	if len(runner.callSnapshot()) != 1 { t.Fatal("downstream task started after cancellation") }
}

func TestSaveSwarmDefinitionRequiresExistingProfiles(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	service := newTestSwarmService(t, runner, history)
	definition := Definition{ID:"missing-agent", Name:"Missing", MemberIDs:[]string{"not-saved"}, Tasks:[]Task{{ID:"a", Title:"A", AgentID:"not-saved", Prompt:"Do work."}}}
	if _, err := service.SaveSwarmDefinition(definition); err == nil {
		t.Fatal("expected missing profile to be rejected")
	}
}


func TestSwarmRunStopsAfterBlockedChild(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	runner.sequences["a"] = []agentruntime.TaskResult{{Status:"blocked", Message:"tool was blocked"}}
	service := newTestSwarmService(t, runner, history)
	t.Cleanup(func() {
		if err := service.ServiceShutdown(); err != nil {
			t.Errorf("shutdown swarm service: %v", err)
		}
	})
	definition := testDefinition("blocked", []Task{
		{ID:"a", Title:"A", AgentID:"worker", Prompt:"Attempt work."},
		{ID:"b", Title:"B", AgentID:"worker", Prompt:"Do not run.", DependsOn:[]string{"a"}},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }
	blocked := waitForRunStatus(t, service, run.ID, "blocked")
	if blocked.Nodes[1].Status != "pending" { t.Fatalf("downstream task was not held: %#v", blocked.Nodes[1]) }
	if len(runner.callSnapshot()) != 1 { t.Fatal("scheduler started downstream work after a blocked child") }
}

func TestSwarmRunRejectsOversizedDependencyHandoff(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	runner.sequences["a"] = []agentruntime.TaskResult{{
		Status:"generated", Output:strings.Repeat("x", MaxDependencyOutputBytes+1),
	}}
	service := newTestSwarmService(t, runner, history)
	t.Cleanup(func() {
		if err := service.ServiceShutdown(); err != nil {
			t.Errorf("shutdown swarm service: %v", err)
		}
	})
	definition := testDefinition("large-output", []Task{
		{ID:"a", Title:"A", AgentID:"worker", Prompt:"Produce output."},
		{ID:"b", Title:"B", AgentID:"worker", Prompt:"Use prerequisite.", DependsOn:[]string{"a"}},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }
	failed := waitForRunStatus(t, service, run.ID, "failed")
	if !strings.Contains(failed.Message, "handoff limit") { t.Fatalf("unexpected failure reason: %q", failed.Message) }
	if len(runner.callSnapshot()) != 1 { t.Fatal("oversized dependency output was passed to another agent") }
}


func TestSwarmRunsIndependentTasksInParallelAndGatesDependencies(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	runner.blockAll = true
	runner.releaseAll = make(chan struct{})
	service := newTestSwarmService(t, runner, history)
	definition := testDefinition("parallel", []Task{
		{ID:"c", Title:"C", AgentID:"worker", Prompt:"Use both results.", DependsOn:[]string{"a", "b"}},
		{ID:"b", Title:"B", AgentID:"worker", Prompt:"Do B."},
		{ID:"a", Title:"A", AgentID:"worker", Prompt:"Do A."},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }

	first := <-runner.started
	second := <-runner.started
	if first == second { t.Fatalf("the same child started twice: %q", first) }
	select {
	case unexpected := <-runner.started:
		t.Fatalf("third task %q started before a worker slot was released", unexpected)
	case <-time.After(60 * time.Millisecond):
	}
	runner.mu.Lock()
	if runner.maxActive != MaxParallelSwarmTasks {
		t.Fatalf("maximum active workers = %d, want %d", runner.maxActive, MaxParallelSwarmTasks)
	}
	runner.mu.Unlock()

	close(runner.releaseAll)
	completed := waitForRunStatus(t, service, run.ID, "completed")
	if len(completed.Nodes) != 3 {
		t.Fatalf("unexpected completed nodes: %#v", completed.Nodes)
	}
	calls := runner.callSnapshot()
	if len(calls) != 3 { t.Fatalf("child calls = %d, want 3", len(calls)) }
	var cPrompt string
	for _, call := range calls {
		if strings.HasSuffix(call.TaskID, "-c") { cPrompt = call.Task }
	}
	if !strings.Contains(cPrompt, "output-a") || !strings.Contains(cPrompt, "output-b") {
		t.Fatalf("dependent task did not receive both completed prerequisite outputs: %q", cPrompt)
	}
	runner.mu.Lock()
	maxActive := runner.maxActive
	runner.mu.Unlock()
	if maxActive > MaxParallelSwarmTasks {
		t.Fatalf("worker limit exceeded: observed %d active workers", maxActive)
	}
}

func TestSwarmFailureStopsNewTasksAndCancelsRunningSiblings(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	runner.blockTaskSuffix = "b"
	runner.sequences["a"] = []agentruntime.TaskResult{{Status:"blocked", Message:"provider blocked"}}
	service := newTestSwarmService(t, runner, history)
	t.Cleanup(func() {
		if err := service.ServiceShutdown(); err != nil {
			t.Errorf("shutdown swarm service: %v", err)
		}
	})
	definition := testDefinition("parallel-failure", []Task{
		{ID:"a", Title:"A", AgentID:"worker", Prompt:"Fail safely."},
		{ID:"b", Title:"B", AgentID:"worker", Prompt:"Wait for cancellation."},
		{ID:"c", Title:"C", AgentID:"worker", Prompt:"Must not run.", DependsOn:[]string{"a", "b"}},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }
	<-runner.started
	failed := waitForRunStatus(t, service, run.ID, "blocked")
	if failed.Nodes[2].Status != "pending" {
		t.Fatalf("dependent task should remain pending after prerequisite failure: %#v", failed.Nodes[2])
	}
	if failed.Nodes[1].Status != "cancelled" {
		t.Fatalf("running sibling should be marked cancelled after failure: %#v", failed.Nodes[1])
	}
	if len(runner.callSnapshot()) != 2 {
		t.Fatalf("unexpected child executions after failure: %#v", runner.callSnapshot())
	}
}


func TestCancelSwarmRunCancelsEveryActiveChild(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	runner.blockAll = true
	runner.releaseAll = make(chan struct{})
	service := newTestSwarmService(t, runner, history)
	definition := testDefinition("cancel-parallel", []Task{
		{ID:"a", Title:"A", AgentID:"worker", Prompt:"Wait."},
		{ID:"b", Title:"B", AgentID:"worker", Prompt:"Wait too."},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }
	<-runner.started
	<-runner.started
	cancelled, err := service.CancelSwarmRun(run.ID)
	if err != nil { t.Fatal(err) }
	if cancelled.Status != "cancelled" {
		t.Fatalf("run status = %q, want cancelled", cancelled.Status)
	}
	for _, node := range cancelled.Nodes {
		if node.Status != "cancelled" {
			t.Fatalf("active child was not cancelled: %#v", node)
		}
	}
	close(runner.releaseAll)
	if err := service.ServiceShutdown(); err != nil { t.Fatal(err) }
}


func TestSwarmPresentsConcurrentProviderApprovalsOneAtATime(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	runner.sequences["a"] = []agentruntime.TaskResult{
		{Status:"approval_required", Message:"consent required", ProviderID:"provider", ModelID:"model"},
		{Status:"generated", Output:"approved A", ProviderID:"provider", ModelID:"model"},
	}
	runner.sequences["b"] = []agentruntime.TaskResult{
		{Status:"approval_required", Message:"consent required", ProviderID:"provider", ModelID:"model"},
		{Status:"generated", Output:"approved B", ProviderID:"provider", ModelID:"model"},
	}
	service := newTestSwarmService(t, runner, history)
	definition := testDefinition("two-approvals", []Task{
		{ID:"a", Title:"A", AgentID:"worker", Prompt:"Task A."},
		{ID:"b", Title:"B", AgentID:"worker", Prompt:"Task B."},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }

	deadline := time.Now().Add(3 * time.Second)
	var paused Run
	for time.Now().Before(deadline) {
		paused, err = service.GetSwarmRun(run.ID)
		if err == nil && paused.Status == "approval_required" &&
			findRunNode(&paused, "a").Status == "approval_required" &&
			findRunNode(&paused, "b").Status == "approval_required" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if paused.Status != "approval_required" ||
		findRunNode(&paused, "a").Status != "approval_required" ||
		findRunNode(&paused, "b").Status != "approval_required" {
		t.Fatalf("both concurrent approvals did not pause: %#v", paused)
	}
	firstApproval := paused.CurrentNodeID
	if firstApproval == "" { t.Fatal("first approval node was not selected") }

	continueApproved := func() {
		t.Helper()
		until := time.Now().Add(3 * time.Second)
		for time.Now().Before(until) {
			_, continueErr := service.ContinueSwarmRun(run.ID, true)
			if continueErr == nil { return }
			if !errors.Is(continueErr, ErrRunAlreadyActive) {
				t.Fatalf("continue swarm run: %v", continueErr)
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("swarm run remained active and could not accept approval continuation")
	}
	continueApproved()

	var secondApproval Run
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		secondApproval, err = service.GetSwarmRun(run.ID)
		if err == nil && secondApproval.Status == "approval_required" &&
			secondApproval.CurrentNodeID != "" && secondApproval.CurrentNodeID != firstApproval &&
			findRunNode(&secondApproval, firstApproval).Status == "completed" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if secondApproval.Status != "approval_required" ||
		secondApproval.CurrentNodeID == "" || secondApproval.CurrentNodeID == firstApproval {
		t.Fatalf("second approval was not presented after the first completed: %#v", secondApproval)
	}
	continueApproved()
	waitForRunStatus(t, service, run.ID, "completed")
	if len(runner.callSnapshot()) != 4 {
		t.Fatalf("expected one initial call and one approved retry per child, got %d", len(runner.callSnapshot()))
	}
}


func TestDefinitionContextSourcesAreExecutionPrerequisites(t *testing.T) {
	definition := validDefinition()
	definition.Tasks[0].DependsOn = nil
	definition.Tasks[0].ContextFrom = []string{"draft"}
	if err := definition.Validate(); err != nil {
		t.Fatalf("context source should be valid: %v", err)
	}
	order, err := TopologicalOrder(definition)
	if err != nil { t.Fatal(err) }
	positions := map[string]int{}
	for i, task := range order { positions[task.ID] = i }
	if positions["draft"] >= positions["review"] {
		t.Fatalf("context source must precede recipient: %#v", positions)
	}
	definition.Tasks[1].ContextFrom = []string{"review"}
	if err := definition.Validate(); err == nil {
		t.Fatal("context-source cycle should be rejected")
	}
}

func TestSwarmSharesOnlyExplicitlySelectedContextSources(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	service := newTestSwarmService(t, runner, history)
	t.Cleanup(func() {
		if err := service.ServiceShutdown(); err != nil {
			t.Errorf("shutdown swarm service: %v", err)
		}
	})
	definition := testDefinition("shared-context", []Task{
		{ID:"a", Title:"A", AgentID:"worker", Prompt:"Produce A."},
		{ID:"b", Title:"B", AgentID:"worker", Prompt:"Produce B."},
		{ID:"c", Title:"C", AgentID:"worker", Prompt:"Use A as context.", ContextFrom:[]string{"a"}},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	run, err := service.StartSwarmRun(definition.ID)
	if err != nil { t.Fatal(err) }
	waitForRunStatus(t, service, run.ID, "completed")
	calls := runner.callSnapshot()
	var taskC string
	for _, call := range calls {
		if strings.HasSuffix(call.TaskID, "-c") { taskC = call.Task }
	}
	if taskC == "" { t.Fatal("task C did not execute") }
	if !strings.Contains(taskC, "output-a") {
		t.Fatal("task C did not receive its explicitly shared context from task A")
	}
	if strings.Contains(taskC, "output-b") {
		t.Fatal("task C received context from task B even though it was not selected")
	}
}


// A provider-consent pause can continue after restart with the same child ID
// and pinned provider/model. Completed siblings must not execute again.
func TestSwarmRecoveryContinuesProviderConsentWithoutReplayingCompletedNodes(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	service := newTestSwarmService(t, runner, history)
	definition := testDefinition("provider-consent-recovery", []Task{
		{ID: "a", Title: "A", AgentID: "worker", Prompt: "Complete A."},
		{ID: "b", Title: "B", AgentID: "worker", Prompt: "Continue B."},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	run := Run{
		ID: "r0123456789abcdef0123456789abcdef", DefinitionID: definition.ID,
		DefinitionName: definition.Name, Definition: definition, Status: "approval_required",
		CurrentNodeID: "b",
		Nodes: []RunNode{
			{TaskID: "a", Status: "completed", ChildTaskID: "swarm-r0123456789abcdef0123456789abcdef-a"},
			{TaskID: "b", Status: "approval_required", ChildTaskID: "swarm-r0123456789abcdef0123456789abcdef-b"},
		},
		CreatedAt: now, UpdatedAt: now, StartedAt: now,
	}
	if err := service.runs.Create(run); err != nil { t.Fatal(err) }
	history.put(agentruntime.TaskHistoryRecord{TaskHistorySummary: agentruntime.TaskHistorySummary{
		TaskID: run.Nodes[0].ChildTaskID, AgentID: "worker", AgentName: "Worker",
		ProviderID: "provider", ModelID: "model", Task: "Complete A.", Status: "completed",
	}, Output: "output-a"})
	history.put(agentruntime.TaskHistoryRecord{TaskHistorySummary: agentruntime.TaskHistorySummary{
		TaskID: run.Nodes[1].ChildTaskID, AgentID: "worker", AgentName: "Worker",
		ProviderID: "pinned-provider", ModelID: "pinned-model", Task: "Continue B.",
		Status: "approval_required", Message: "consent required",
	}})
	if err := service.recoverInterruptedRuns(); err != nil { t.Fatal(err) }
	recovered, err := service.GetSwarmRun(run.ID)
	if err != nil { t.Fatal(err) }
	if recovered.Status != "approval_required" || findRunNode(&recovered, "a").Status != "completed" ||
		findRunNode(&recovered, "b").Status != "approval_required" {
		t.Fatalf("provider-consent recovery lost durable progress: %#v", recovered)
	}
	if _, err := service.ContinueSwarmRun(run.ID, true); err != nil { t.Fatal(err) }
	waitForRunStatus(t, service, run.ID, "completed")
	calls := runner.callSnapshot()
	if len(calls) != 1 || calls[0].TaskID != run.Nodes[1].ChildTaskID ||
		calls[0].ProviderID != "pinned-provider" || calls[0].ModelID != "pinned-model" || !calls[0].Consent {
		t.Fatalf("continuation did not reuse the pinned child task: %#v", calls)
	}
}

// A child interrupted during inference has an unknown outcome. Recovery must
// preserve that uncertainty and must not issue a duplicate provider request.
func TestSwarmRecoveryDoesNotRetryUnknownChildOutcome(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	service := newTestSwarmService(t, runner, history)
	definition := testDefinition("unknown-outcome", []Task{
		{ID: "a", Title: "A", AgentID: "worker", Prompt: "May have run already."},
	})
	if _, err := service.SaveSwarmDefinition(definition); err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	run := Run{
		ID: "r1123456789abcdef0123456789abcdef", DefinitionID: definition.ID,
		DefinitionName: definition.Name, Definition: definition, Status: "running",
		Nodes: []RunNode{{TaskID: "a", Status: "running", ChildTaskID: "swarm-r1123456789abcdef0123456789abcdef-a"}},
		CreatedAt: now, UpdatedAt: now, StartedAt: now,
	}
	if err := service.runs.Create(run); err != nil { t.Fatal(err) }
	history.put(agentruntime.TaskHistoryRecord{TaskHistorySummary: agentruntime.TaskHistorySummary{
		TaskID: run.Nodes[0].ChildTaskID, AgentID: "worker", AgentName: "Worker",
		ProviderID: "provider", ModelID: "model", Task: "May have run already.",
		Status: "interrupted", Message: "Application closed before this task completed.",
	}})
	if err := service.recoverInterruptedRuns(); err != nil { t.Fatal(err) }
	recovered, err := service.GetSwarmRun(run.ID)
	if err != nil { t.Fatal(err) }
	if recovered.Status != "interrupted" || recovered.Nodes[0].Status != "interrupted" {
		t.Fatalf("unknown child outcome was not retained as interrupted: %#v", recovered)
	}
	if len(runner.callSnapshot()) != 0 { t.Fatal("recovery unexpectedly retried an interrupted child") }
}


func retentionTestRun(index int, status string, created time.Time) Run {
	definition := testDefinition("retention", []Task{{ID:"a", Title:"A", AgentID:"worker", Prompt:"Do A."}})
	return Run{
		ID: "r" + fmt.Sprintf("%032x", index), DefinitionID: definition.ID,
		DefinitionName: definition.Name, Definition: definition, Status: status,
		Nodes: []RunNode{{TaskID:"a", Status:status}},
		CreatedAt: created, UpdatedAt: created, StartedAt: created,
	}
}

func TestRunStoreRetentionSettingsPersistAndValidate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.json")
	store, err := OpenRunStore(path)
	if err != nil { t.Fatal(err) }
	defaults, err := store.GetRetentionSettings()
	if err != nil { t.Fatal(err) }
	if defaults.Enabled || defaults.KeepRecent != DefaultRetainedTerminalRuns {
		t.Fatalf("unexpected retention defaults: %#v", defaults)
	}
	want := RunRetentionSettings{Enabled:true, KeepRecent:7}
	if err := store.UpdateRetentionSettings(want); err != nil { t.Fatal(err) }
	reopened, err := OpenRunStore(path)
	if err != nil { t.Fatal(err) }
	got, err := reopened.GetRetentionSettings()
	if err != nil { t.Fatal(err) }
	if got != want { t.Fatalf("retention settings = %#v, want %#v", got, want) }
	if err := reopened.UpdateRetentionSettings(RunRetentionSettings{Enabled:true, KeepRecent:0}); err == nil {
		t.Fatal("invalid retention count should be rejected")
	}
}

func TestRunStoreAutomaticRetentionPrunesOldestTerminalRunsOnlyAtCapacity(t *testing.T) {
	store, err := OpenRunStore(filepath.Join(t.TempDir(), "runs.json"))
	if err != nil { t.Fatal(err) }
	if err := store.UpdateRetentionSettings(RunRetentionSettings{Enabled:true, KeepRecent:5}); err != nil { t.Fatal(err) }
	base := time.Now().UTC().Add(-time.Hour)
	for i:=0; i<maxStoredRuns; i++ {
		if err := store.Create(retentionTestRun(i, "completed", base.Add(time.Duration(i)*time.Second))); err != nil { t.Fatalf("create run %d: %v", i, err) }
	}
	if err := store.Create(retentionTestRun(maxStoredRuns, "running", time.Now().UTC())); err != nil { t.Fatalf("automatic retention did not make room: %v", err) }
	runs, err := store.List(maxStoredRuns)
	if err != nil { t.Fatal(err) }
	if len(runs) != 6 {
		t.Fatalf("stored runs after retention = %d, want 6 (five retained terminal runs plus the new run)", len(runs))
	}
	for _, run := range runs {
		if run.ID == retentionTestRun(0, "completed", base).ID {
			t.Fatal("oldest terminal run was not pruned")
		}
	}
}

func TestRunStoreAutomaticRetentionNeverDeletesActiveRuns(t *testing.T) {
	store, err := OpenRunStore(filepath.Join(t.TempDir(), "runs.json"))
	if err != nil { t.Fatal(err) }
	if err := store.UpdateRetentionSettings(RunRetentionSettings{Enabled:true, KeepRecent:1}); err != nil { t.Fatal(err) }
	base := time.Now().UTC()
	for i:=0; i<maxStoredRuns; i++ {
		status := "running"
		if i == 0 { status = "completed" }
		run := retentionTestRun(i, status, base.Add(time.Duration(i)*time.Second))
		if status == "running" { run.Nodes[0].Status = "running" }
		if err := store.Create(run); err != nil { t.Fatalf("create run %d: %v", i, err) }
	}
	if err := store.Create(retentionTestRun(maxStoredRuns, "running", time.Now().UTC())); err != nil {
		t.Fatalf("one terminal record should be removed to make room: %v", err)
	}
	runs, err := store.List(maxStoredRuns)
	if err != nil { t.Fatal(err) }
	wantRunningID := retentionTestRun(1, "running", base).ID
	foundRunning := false
	for _, run := range runs {
		if run.ID == wantRunningID {
			foundRunning = true
			break
		}
	}
	if !foundRunning {
		t.Fatal("automatic retention deleted a running run")
	}
	if err := store.Create(retentionTestRun(maxStoredRuns+1, "running", time.Now().UTC())); err == nil {
		t.Fatal("store should reject creation when no terminal records remain to prune")
	}
}

func TestRunStoreDeleteRejectsNonTerminalAndDeletesTerminal(t *testing.T) {
	store, err := OpenRunStore(filepath.Join(t.TempDir(), "runs.json"))
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	active := retentionTestRun(1, "approval_required", now)
	if err := store.Create(active); err != nil { t.Fatal(err) }
	if err := store.Delete(active.ID); !errors.Is(err, ErrRunNotTerminal) {
		t.Fatalf("Delete(active) error = %v, want ErrRunNotTerminal", err)
	}
	terminal := retentionTestRun(2, "completed", now)
	if err := store.Create(terminal); err != nil { t.Fatal(err) }
	if err := store.Delete(terminal.ID); err != nil { t.Fatal(err) }
	if _, err := store.Get(terminal.ID); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("deleted run lookup error = %v, want ErrRunNotFound", err)
	}
}


type testProjectRunCleaner struct { removed []string }

func (c *testProjectRunCleaner) RemoveSwarmRunReferences(runID string) (int, error) {
	c.removed = append(c.removed, runID)
	return 1, nil
}

func TestDeleteSwarmRunPreservesChildTaskHistoryAndRejectsActiveExecution(t *testing.T) {
	history := newTestTaskHistory()
	runner := newTestTaskRunner(history)
	service := newTestSwarmService(t, runner, history)
	cleaner := &testProjectRunCleaner{}
	service.SetProjectReferenceCleaner(cleaner)
	now := time.Now().UTC()
	run := retentionTestRun(42, "completed", now)
	run.Nodes[0].ChildTaskID = "child-retention-record"
	if err := service.runs.Create(run); err != nil { t.Fatal(err) }
	history.put(agentruntime.TaskHistoryRecord{TaskHistorySummary:agentruntime.TaskHistorySummary{
		TaskID:run.Nodes[0].ChildTaskID, AgentID:"worker", AgentName:"Worker",
		Task:"Preserve this history.", Status:"completed",
	}, Output:"durable child output"})
	service.mu.Lock()
	service.running[run.ID] = true
	service.mu.Unlock()
	if err := service.DeleteSwarmRun(run.ID); err == nil {
		t.Fatal("deleting a run with an active coordinator should be rejected")
	}
	service.mu.Lock()
	delete(service.running, run.ID)
	service.mu.Unlock()
	if err := service.DeleteSwarmRun(run.ID); err != nil { t.Fatal(err) }
	if len(cleaner.removed) != 1 || cleaner.removed[0] != run.ID {
		t.Fatalf("Project run cleanup calls = %#v, want deleted run ID", cleaner.removed)
	}
	if _, err := service.GetSwarmRun(run.ID); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("deleted parent run lookup error = %v", err)
	}
	child, err := history.Get(run.Nodes[0].ChildTaskID)
	if err != nil { t.Fatalf("parent deletion removed child task history: %v", err) }
	if child.Output != "durable child output" { t.Fatalf("child history output changed: %q", child.Output) }
}


func TestRunStoreHistoryInfoWarnsAtConfiguredCapacityMilestones(t *testing.T) {
	store, err := OpenRunStore(filepath.Join(t.TempDir(), "runs.json"))
	if err != nil { t.Fatal(err) }
	base := time.Now().UTC()
	for i:=0; i<RunHistoryWarningThreshold; i++ {
		if err := store.Create(retentionTestRun(i, "completed", base.Add(time.Duration(i)*time.Second))); err != nil { t.Fatal(err) }
	}
	info, err := store.HistoryInfo()
	if err != nil { t.Fatal(err) }
	if info.WarningLevel != "warning" || info.StoredRuns != RunHistoryWarningThreshold {
		t.Fatalf("warning threshold info = %#v", info)
	}
	for i:=RunHistoryWarningThreshold; i<RunHistoryCriticalThreshold; i++ {
		if err := store.Create(retentionTestRun(i, "completed", base.Add(time.Duration(i)*time.Second))); err != nil { t.Fatal(err) }
	}
	info, err = store.HistoryInfo()
	if err != nil { t.Fatal(err) }
	if info.WarningLevel != "critical" || info.StoredRuns != RunHistoryCriticalThreshold {
		t.Fatalf("critical threshold info = %#v", info)
	}
}


func TestRunStoreAutomaticRetentionProtectsCoordinatorsStillDraining(t *testing.T) {
	store, err := OpenRunStore(filepath.Join(t.TempDir(), "runs.json"))
	if err != nil { t.Fatal(err) }
	if err := store.UpdateRetentionSettings(RunRetentionSettings{Enabled:true, KeepRecent:5}); err != nil { t.Fatal(err) }
	base := time.Now().UTC()
	protected := retentionTestRun(0, "cancelled", base)
	if err := store.Create(protected); err != nil { t.Fatal(err) }
	for i:=1; i<maxStoredRuns; i++ {
		if err := store.Create(retentionTestRun(i, "completed", base.Add(time.Duration(i)*time.Second))); err != nil { t.Fatal(err) }
	}
	newRun := retentionTestRun(maxStoredRuns, "running", time.Now().UTC())
	if err := store.CreateProtecting(newRun, map[string]struct{}{protected.ID: struct{}{}}); err != nil { t.Fatal(err) }
	if _, err := store.Get(protected.ID); err != nil {
		t.Fatalf("automatic retention removed a terminal-status run whose coordinator is still draining: %v", err)
	}
}

func TestRunStoreAtCapacityRequiresExplicitRetentionOrManualCleanup(t *testing.T) {
	store, err := OpenRunStore(filepath.Join(t.TempDir(), "runs.json"))
	if err != nil { t.Fatal(err) }
	base := time.Now().UTC()
	for i:=0; i<maxStoredRuns; i++ {
		if err := store.Create(retentionTestRun(i, "completed", base.Add(time.Duration(i)*time.Second))); err != nil { t.Fatal(err) }
	}
	if err := store.Create(retentionTestRun(maxStoredRuns, "running", time.Now().UTC())); err == nil {
		t.Fatal("automatic cleanup should remain disabled by default")
	}
	info, err := store.HistoryInfo()
	if err != nil { t.Fatal(err) }
	if info.StoredRuns != maxStoredRuns { t.Fatalf("failed create changed history count: %d", info.StoredRuns) }
}
