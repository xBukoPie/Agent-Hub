package toolregistry

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func newExecutionTestService(t *testing.T, definition Definition, handler func(context.Context, echoInput) (echoInput, error), policy PolicyProvider) (*Service, *usageledger.Ledger, *AuditStore, chan ToolExecutionResult) {
	t.Helper()
	registry := NewRegistry()
	validator := func(input echoInput) error {
		if strings.TrimSpace(input.Text) == "" {
			return errors.New("text is required")
		}
		return nil
	}
	if err := Register[echoInput, echoInput](registry, definition, validator, handler); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	permissions, err := OpenPermissionStore(filepath.Join(dir, "permissions.json"))
	if err != nil {
		t.Fatal(err)
	}
	audit, err := OpenAuditStore(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	ledger := usageledger.New()
	service := NewService(registry, permissions, ledger, audit, policy)
	if err := service.SetAgentToolPermission("agent-a", definition.ID, true); err != nil {
		t.Fatal(err)
	}
	events := make(chan ToolExecutionResult, 8)
	service.SetEventEmitter(func(_ string, data any) {
		if result, ok := data.(ToolExecutionResult); ok {
			events <- result
		}
	})
	t.Cleanup(func() {
		_ = service.ServiceShutdown()
	})
	return service, ledger, audit, events
}

func executionTestDefinition(risk RiskLevel, timeoutMillis int64) Definition {
	definition := testToolDefinition()
	definition.Risk = risk
	definition.TimeoutMillis = timeoutMillis
	definition.EstimatedCost = &executionpolicy.CostLimit{Amount: 0, Unit: "USD"}
	return definition
}

func waitForToolCompletion(t *testing.T, events <-chan ToolExecutionResult) ToolExecutionResult {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case result := <-events:
			if result.Status != "running" {
				return result
			}
		case <-timer.C:
			t.Fatal("timed out waiting for tool execution completion event")
		}
	}
}

func TestStartToolCallBindsApprovalToExactInputAndConsumesItOnce(t *testing.T) {
	calls := 0
	service, ledger, audit, events := newExecutionTestService(t, executionTestDefinition(RiskWrite, 1000),
		func(_ context.Context, input echoInput) (echoInput, error) {
			calls++
			time.Sleep(10 * time.Millisecond)
			return echoInput{Text: "processed: " + input.Text}, nil
		}, executionpolicy.Default)

	request := `{"text":"hello"}`
	pending, err := service.StartToolCall("agent-a", "text.echo", request, "")
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status != "approval_required" || pending.ApprovalToken == "" {
		t.Fatalf("expected one-time approval challenge: %#v", pending)
	}

	mismatched, err := service.StartToolCall("agent-a", "text.echo", `{"text":"different"}`, pending.ApprovalToken)
	if err != nil {
		t.Fatal(err)
	}
	if mismatched.Status != "blocked" {
		t.Fatalf("approval token must not authorize changed input: %#v", mismatched)
	}

	started, err := service.StartToolCall("agent-a", "text.echo", request, pending.ApprovalToken)
	if err != nil {
		t.Fatal(err)
	}
	if started.Status != "running" || started.ExecutionID == "" {
		t.Fatalf("expected running execution: %#v", started)
	}
	completed := waitForToolCompletion(t, events)
	if completed.Status != "completed" {
		t.Fatalf("tool execution status = %q, error = %q", completed.Status, completed.Error)
	}
	var output echoInput
	if err := json.Unmarshal(completed.Output, &output); err != nil {
		t.Fatal(err)
	}
	if output.Text != "processed: hello" || calls != 1 {
		t.Fatalf("unexpected handler result: output=%#v calls=%d", output, calls)
	}

	replay, err := service.StartToolCall("agent-a", "text.echo", request, pending.ApprovalToken)
	if err != nil {
		t.Fatal(err)
	}
	if replay.Status != "blocked" {
		t.Fatalf("approval token replay should be blocked: %#v", replay)
	}
	totals, err := ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if totals.Requests != 1 || totals.ComputeMillis < 5 {
		t.Fatalf("expected one reserved request and recorded handler compute, got %#v", totals)
	}
	if err := audit.file.Sync(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(audit.file.Name())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "hello") {
		t.Fatal("audit log must not store raw tool input")
	}
	for _, status := range []string{"approval_required", "execution_started", "completed"} {
		if !strings.Contains(string(data), `"status":"`+status+`"`) {
			t.Fatalf("audit log missing %q event: %s", status, string(data))
		}
	}
}

func TestStartToolCallRechecksPermissionAfterApproval(t *testing.T) {
	calls := 0
	service, _, _, _ := newExecutionTestService(t, executionTestDefinition(RiskWrite, 1000),
		func(_ context.Context, input echoInput) (echoInput, error) {
			calls++
			return input, nil
		}, executionpolicy.Default)
	pending, err := service.StartToolCall("agent-a", "text.echo", `{"text":"hello"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status != "approval_required" {
		t.Fatalf("expected approval challenge: %#v", pending)
	}
	if err := service.SetAgentToolPermission("agent-a", "text.echo", false); err != nil {
		t.Fatal(err)
	}
	result, err := service.StartToolCall("agent-a", "text.echo", `{"text":"hello"}`, pending.ApprovalToken)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "blocked" || calls != 0 {
		t.Fatalf("revoked permission must prevent invocation: result=%#v calls=%d", result, calls)
	}
}

func TestStartToolCallRechecksGlobalPolicyAfterApproval(t *testing.T) {
	calls := 0
	currentPolicy := executionpolicy.Default()
	service, _, _, _ := newExecutionTestService(t, executionTestDefinition(RiskWrite, 1000),
		func(_ context.Context, input echoInput) (echoInput, error) {
			calls++
			return input, nil
		}, func() executionpolicy.Policy { return currentPolicy })
	pending, err := service.StartToolCall("agent-a", "text.echo", `{"text":"hello"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status != "approval_required" {
		t.Fatalf("expected approval challenge: %#v", pending)
	}
	currentPolicy.Mode = executionpolicy.ModeManual
	result, err := service.StartToolCall("agent-a", "text.echo", `{"text":"hello"}`, pending.ApprovalToken)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "blocked" || calls != 0 {
		t.Fatalf("manual policy must block the approved invocation: result=%#v calls=%d", result, calls)
	}
}

func TestCancelToolExecutionCancelsHandlerContext(t *testing.T) {
	service, _, _, events := newExecutionTestService(t, executionTestDefinition(RiskReadOnly, 5000),
		func(ctx context.Context, _ echoInput) (echoInput, error) {
			<-ctx.Done()
			return echoInput{}, ctx.Err()
		}, executionpolicy.Default)
	started, err := service.StartToolCall("agent-a", "text.echo", `{"text":"hello"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if started.Status != "running" {
		t.Fatalf("expected running execution: %#v", started)
	}
	if !service.CancelToolExecution(started.ExecutionID) {
		t.Fatal("expected active execution to be cancellable")
	}
	result := waitForToolCompletion(t, events)
	if result.Status != "cancelled" {
		t.Fatalf("execution status = %q, error = %q", result.Status, result.Error)
	}
	if service.CancelToolExecution(started.ExecutionID) {
		t.Fatal("completed execution should not be cancellable")
	}
}

func TestRevokingPermissionCancelsActiveExecution(t *testing.T) {
	handlerStarted := make(chan struct{})
	service, _, _, events := newExecutionTestService(t, executionTestDefinition(RiskReadOnly, 5000),
		func(ctx context.Context, _ echoInput) (echoInput, error) {
			close(handlerStarted)
			<-ctx.Done()
			return echoInput{}, ctx.Err()
		}, executionpolicy.Default)
	started, err := service.StartToolCall("agent-a", "text.echo", `{"text":"hello"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-handlerStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not start")
	}
	if err := service.SetAgentToolPermission("agent-a", "text.echo", false); err != nil {
		t.Fatal(err)
	}
	result := waitForToolCompletion(t, events)
	if result.ExecutionID != started.ExecutionID || result.Status != "cancelled" {
		t.Fatalf("permission revocation did not cancel active execution: %#v", result)
	}
}

func TestToolExecutionTimeoutCancelsHandlerContext(t *testing.T) {
	service, _, _, events := newExecutionTestService(t, executionTestDefinition(RiskReadOnly, 30),
		func(ctx context.Context, _ echoInput) (echoInput, error) {
			<-ctx.Done()
			return echoInput{}, ctx.Err()
		}, executionpolicy.Default)
	started, err := service.StartToolCall("agent-a", "text.echo", `{"text":"hello"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if started.Status != "running" {
		t.Fatalf("expected running execution: %#v", started)
	}
	result := waitForToolCompletion(t, events)
	if result.Status != "timed_out" {
		t.Fatalf("execution status = %q, error = %q", result.Status, result.Error)
	}
}

func TestAuditFailurePreventsHandlerInvocation(t *testing.T) {
	calls := 0
	service, ledger, audit, _ := newExecutionTestService(t, executionTestDefinition(RiskWrite, 1000),
		func(_ context.Context, input echoInput) (echoInput, error) {
			calls++
			return input, nil
		}, executionpolicy.Default)
	pending, err := service.StartToolCall("agent-a", "text.echo", `{"text":"hello"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status != "approval_required" {
		t.Fatalf("expected approval challenge: %#v", pending)
	}
	if err := audit.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartToolCall("agent-a", "text.echo", `{"text":"hello"}`, pending.ApprovalToken); err == nil {
		t.Fatal("expected execution audit failure")
	}
	if calls != 0 {
		t.Fatal("handler must not run when execution-start audit fails")
	}
	totals, err := ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if totals.Requests != 1 {
		t.Fatalf("conservative reservation should remain recorded after audit failure: %#v", totals)
	}
}

func TestToolOutputLimitIsEnforced(t *testing.T) {
	service, _, _, events := newExecutionTestService(t, executionTestDefinition(RiskReadOnly, 1000),
		func(_ context.Context, _ echoInput) (echoInput, error) {
			return echoInput{Text: strings.Repeat("x", maxToolOutputBytes)}, nil
		}, executionpolicy.Default)
	started, err := service.StartToolCall("agent-a", "text.echo", `{"text":"hello"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	result := waitForToolCompletion(t, events)
	if result.ExecutionID != started.ExecutionID || result.Status != "failed" || !strings.Contains(result.Error, "output exceeds") {
		t.Fatalf("expected bounded output failure: %#v", result)
	}
}
