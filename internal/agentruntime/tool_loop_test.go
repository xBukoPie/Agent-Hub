package agentruntime

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/builtintools"
	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerservice"
	"github.com/xBukoPie/Agent-Hub/internal/toolregistry"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func newCalculatorToolService(t *testing.T) *toolregistry.Service {
	t.Helper()
	registry := toolregistry.NewRegistry()
	if err := builtintools.Register(registry); err != nil { t.Fatal(err) }
	dir := t.TempDir()
	permissions, err := toolregistry.OpenPermissionStore(filepath.Join(dir, "permissions.json"))
	if err != nil { t.Fatal(err) }
	audit, err := toolregistry.OpenAuditStore(filepath.Join(dir, "audit.jsonl"))
	if err != nil { t.Fatal(err) }
	service := toolregistry.NewService(registry, permissions, usageledger.New(), audit, executionpolicy.Default)
	t.Cleanup(func(){ _ = service.ServiceShutdown() })
	return service
}

func TestRunTaskExecutesGrantedNativeToolAndContinuesModelTurn(t *testing.T) {
	toolService := newCalculatorToolService(t)
	if err := toolService.SetAgentToolPermission("research-agent", "utility.calculator", true); err != nil { t.Fatal(err) }
	generationCalls := 0
	runtime := New(&fakeSkills{}, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		t.Fatal("text-only generation should not be used when a permitted native tool is available")
		return providerservice.ChatGenerationResult{}
	}, nil)
	runtime.SetToolRuntime(toolService, func(_ context.Context, providerID, modelID string, messages []modelgateway.Message, tools []modelgateway.ToolDefinition, consent bool) providerservice.ChatToolGenerationResult {
		generationCalls++
		if providerID != "provider-a" || modelID != "model-a" || !consent { t.Fatalf("unexpected generation target or consent: %s/%s/%v", providerID, modelID, consent) }
		if len(tools) != 1 || tools[0].Function.Name != "tool_utility_calculator" {
			t.Fatalf("permitted tool schema not supplied: %#v", tools)
		}
		if generationCalls == 1 {
			return providerservice.ChatToolGenerationResult{
				Status: "generated",
				ToolCalls: []modelgateway.ToolCall{{
					ID: "call-1", Type: "function",
					Function: modelgateway.ToolCallFunction{
						Name: "tool_utility_calculator", Arguments: `{"expression":"6 * 7"}`,
					},
				}},
			}
		}
		if len(messages) < 4 || messages[len(messages)-1].Role != modelgateway.RoleTool ||
			messages[len(messages)-1].ToolCallID != "call-1" ||
			!strings.Contains(messages[len(messages)-1].Content, `"result":42`) {
			t.Fatalf("tool result was not returned to the model: %#v", messages)
		}
		return providerservice.ChatToolGenerationResult{Status: "generated", Text: "The result is 42."}
	})
	input := validInput()
	input.Consent = true // This test's fake provider requires explicit generation consent.
	result, err := runtime.RunTask(input)
	if err != nil { t.Fatal(err) }
	if result.Status != "generated" || result.Output != "The result is 42." || generationCalls != 2 {
		t.Fatalf("task result = %#v; generation calls = %d", result, generationCalls)
	}
	if len(result.ToolExecutions) != 1 || result.ToolExecutions[0].ToolID != "utility.calculator" ||
		result.ToolExecutions[0].Status != "completed" {
		t.Fatalf("tool execution trace = %#v", result.ToolExecutions)
	}
}

func TestRunTaskDoesNotAdvertiseToolsWithoutExplicitAgentGrant(t *testing.T) {
	toolService := newCalculatorToolService(t)
	toolGeneratorCalled := false
	textGeneratorCalled := false
	runtime := New(&fakeSkills{}, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		textGeneratorCalled = true
		return providerservice.ChatGenerationResult{Status: "generated", Text: "No tools were available."}
	}, nil)
	runtime.SetToolRuntime(toolService, func(context.Context, string, string, []modelgateway.Message, []modelgateway.ToolDefinition, bool) providerservice.ChatToolGenerationResult {
		toolGeneratorCalled = true
		return providerservice.ChatToolGenerationResult{Status: "generated", Text: "unexpected"}
	})
	result, err := runtime.RunTask(validInput())
	if err != nil { t.Fatal(err) }
	if result.Status != "generated" || !textGeneratorCalled || toolGeneratorCalled {
		t.Fatalf("ungranted tool was advertised: result=%#v text=%v tool=%v", result, textGeneratorCalled, toolGeneratorCalled)
	}
}

func TestRunTaskRejectsModelRequestedToolOutsideGrantedCatalog(t *testing.T) {
	toolService := newCalculatorToolService(t)
	if err := toolService.SetAgentToolPermission("research-agent", "utility.calculator", true); err != nil { t.Fatal(err) }
	runtime := New(&fakeSkills{}, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		t.Fatal("text generation should not run after an invalid tool request")
		return providerservice.ChatGenerationResult{}
	}, nil)
	runtime.SetToolRuntime(toolService, func(context.Context, string, string, []modelgateway.Message, []modelgateway.ToolDefinition, bool) providerservice.ChatToolGenerationResult {
		return providerservice.ChatToolGenerationResult{Status: "generated", ToolCalls: []modelgateway.ToolCall{{
			ID: "call-unknown", Type: "function",
			Function: modelgateway.ToolCallFunction{Name: "tool_shell_exec", Arguments: `{"command":"whoami"}`},
		}}}
	})
	result, err := runtime.RunTask(validInput())
	if err != nil { t.Fatal(err) }
	if result.Status != "blocked" || !strings.Contains(result.Message, "not permitted") || len(result.ToolExecutions) != 0 {
		t.Fatalf("unapproved model tool request was not blocked: %#v", result)
	}
}

func TestRunTaskStopsWhenToolRequiresApproval(t *testing.T) {
	policy := executionpolicy.Default()
	policy.Mode = executionpolicy.ModeApproval
	// A calculator is read-only, but approval mode requires explicit approval.
	dir := t.TempDir()
	registry := toolregistry.NewRegistry()
	if err := builtintools.Register(registry); err != nil { t.Fatal(err) }
	permissions, err := toolregistry.OpenPermissionStore(filepath.Join(dir, "permissions.json"))
	if err != nil { t.Fatal(err) }
	if err := permissions.SetAllowed("research-agent", "utility.calculator", true); err != nil { t.Fatal(err) }
	audit, err := toolregistry.OpenAuditStore(filepath.Join(dir, "audit.jsonl"))
	if err != nil { t.Fatal(err) }
	approvedService := toolregistry.NewService(registry, permissions, usageledger.New(), audit, func() executionpolicy.Policy { return policy })
	t.Cleanup(func(){ _ = approvedService.ServiceShutdown() })

	runtime := New(&fakeSkills{}, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		t.Fatal("text-only generation should not run")
		return providerservice.ChatGenerationResult{}
	}, nil)
	runtime.SetToolRuntime(approvedService, func(context.Context, string, string, []modelgateway.Message, []modelgateway.ToolDefinition, bool) providerservice.ChatToolGenerationResult {
		return providerservice.ChatToolGenerationResult{Status: "generated", ToolCalls: []modelgateway.ToolCall{{
			ID: "call-approval", Type: "function",
			Function: modelgateway.ToolCallFunction{Name: "tool_utility_calculator", Arguments: `{"expression":"2 + 2"}`},
		}}}
	})
	result, err := runtime.RunTask(validInput())
	if err != nil { t.Fatal(err) }
	if result.Status != "approval_required" || len(result.ToolExecutions) != 1 ||
		result.ToolExecutions[0].Status != "approval_required" {
		t.Fatalf("approval gate was bypassed: %#v", result)
	}
	if !runtime.RejectPendingToolTask(validInput().TaskID) {
		t.Fatal("expected the pending tool continuation to be rejectable")
	}
	if _, err := runtime.ResumeToolTask(validInput().TaskID); err == nil {
		t.Fatal("a rejected tool continuation must not be resumable")
	}
}


func TestRunTaskResumesExactPendingToolCallAfterApproval(t *testing.T) {
	policy := executionpolicy.Default()
	policy.Mode = executionpolicy.ModeApproval
	dir := t.TempDir()
	registry := toolregistry.NewRegistry()
	if err := builtintools.Register(registry); err != nil { t.Fatal(err) }
	permissions, err := toolregistry.OpenPermissionStore(filepath.Join(dir, "permissions.json"))
	if err != nil { t.Fatal(err) }
	if err := permissions.SetAllowed("research-agent", "utility.calculator", true); err != nil { t.Fatal(err) }
	audit, err := toolregistry.OpenAuditStore(filepath.Join(dir, "audit.jsonl"))
	if err != nil { t.Fatal(err) }
	toolService := toolregistry.NewService(registry, permissions, usageledger.New(), audit, func() executionpolicy.Policy { return policy })
	t.Cleanup(func(){ _ = toolService.ServiceShutdown() })

	generationCalls := 0
	runtime := New(&fakeSkills{}, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		t.Fatal("text-only generation should not be used")
		return providerservice.ChatGenerationResult{}
	}, nil)
	runtime.SetToolRuntime(toolService, func(_ context.Context, _, _ string, messages []modelgateway.Message, _ []modelgateway.ToolDefinition, consent bool) providerservice.ChatToolGenerationResult {
		generationCalls++
		if !consent { t.Fatal("continuation must preserve the original provider consent") }
		if generationCalls == 1 {
			return providerservice.ChatToolGenerationResult{Status: "generated", ToolCalls: []modelgateway.ToolCall{{
				ID: "approval-call-1", Type: "function",
				Function: modelgateway.ToolCallFunction{Name: "tool_utility_calculator", Arguments: `{"expression":"6 * 7"}`},
			}}}
		}
		if len(messages) == 0 || messages[len(messages)-1].Role != modelgateway.RoleTool ||
			messages[len(messages)-1].ToolCallID != "approval-call-1" ||
			!strings.Contains(messages[len(messages)-1].Content, `"result":42`) {
			t.Fatalf("original model conversation was not resumed with the approved tool result: %#v", messages)
		}
		return providerservice.ChatToolGenerationResult{Status: "generated", Text: "The approved calculation returned 42."}
	})
	input := validInput()
	input.Consent = true
	pending, err := runtime.RunTask(input)
	if err != nil { t.Fatal(err) }
	if pending.Status != "approval_required" || len(pending.ToolExecutions) != 1 {
		t.Fatalf("expected pending approval, got %#v", pending)
	}
	if pending.PendingToolApproval == nil || pending.PendingToolApproval.ToolID != "utility.calculator" ||
		pending.PendingToolApproval.Arguments != `{"expression":"6 * 7"}` {
		t.Fatalf("approval review details were not returned: %#v", pending.PendingToolApproval)
	}
	resumed, err := runtime.ResumeToolTask(input.TaskID)
	if err != nil { t.Fatal(err) }
	if resumed.Status != "generated" || resumed.Output != "The approved calculation returned 42." || generationCalls != 2 {
		t.Fatalf("task did not resume correctly: %#v; generation calls=%d", resumed, generationCalls)
	}
	if len(resumed.ToolExecutions) != 1 || resumed.ToolExecutions[0].Status != "completed" {
		t.Fatalf("approved tool trace was not finalized: %#v", resumed.ToolExecutions)
	}
}


func TestRunTaskCanPauseAndResumeMultipleCallsWithoutReplayingCompletedCalls(t *testing.T) {
	policy := executionpolicy.Default()
	policy.Mode = executionpolicy.ModeApproval
	dir := t.TempDir()
	registry := toolregistry.NewRegistry()
	if err := builtintools.Register(registry); err != nil { t.Fatal(err) }
	permissions, err := toolregistry.OpenPermissionStore(filepath.Join(dir, "permissions.json"))
	if err != nil { t.Fatal(err) }
	if err := permissions.SetAllowed("research-agent", "utility.calculator", true); err != nil { t.Fatal(err) }
	audit, err := toolregistry.OpenAuditStore(filepath.Join(dir, "audit.jsonl"))
	if err != nil { t.Fatal(err) }
	toolService := toolregistry.NewService(registry, permissions, usageledger.New(), audit, func() executionpolicy.Policy { return policy })
	t.Cleanup(func(){ _ = toolService.ServiceShutdown() })

	generationCalls := 0
	runtime := New(&fakeSkills{}, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		t.Fatal("text-only generation should not be used")
		return providerservice.ChatGenerationResult{}
	}, nil)
	runtime.SetToolRuntime(toolService, func(_ context.Context, _, _ string, messages []modelgateway.Message, _ []modelgateway.ToolDefinition, consent bool) providerservice.ChatToolGenerationResult {
		generationCalls++
		if !consent { t.Fatal("provider consent was not preserved") }
		if generationCalls == 1 {
			return providerservice.ChatToolGenerationResult{Status: "generated", ToolCalls: []modelgateway.ToolCall{
				{ID: "batch-call-1", Type: "function", Function: modelgateway.ToolCallFunction{Name: "tool_utility_calculator", Arguments: `{"expression":"1 + 1"}`}},
				{ID: "batch-call-2", Type: "function", Function: modelgateway.ToolCallFunction{Name: "tool_utility_calculator", Arguments: `{"expression":"2 + 2"}`}},
			}}
		}
		toolResults := 0
		for _, message := range messages {
			if message.Role == modelgateway.RoleTool { toolResults++ }
		}
		if toolResults != 2 { t.Fatalf("expected both original tool results exactly once, got %d in %#v", toolResults, messages) }
		return providerservice.ChatToolGenerationResult{Status: "generated", Text: "Both calculations completed."}
	})
	input := validInput()
	input.Consent = true
	firstPause, err := runtime.RunTask(input)
	if err != nil { t.Fatal(err) }
	if firstPause.Status != "approval_required" || firstPause.PendingToolApproval == nil ||
		firstPause.PendingToolApproval.Arguments != `{"expression":"1 + 1"}` {
		t.Fatalf("first call should pause for approval: %#v", firstPause)
	}
	secondPause, err := runtime.ResumeToolTask(input.TaskID)
	if err != nil { t.Fatal(err) }
	if secondPause.Status != "approval_required" || secondPause.PendingToolApproval == nil ||
		secondPause.PendingToolApproval.Arguments != `{"expression":"2 + 2"}` {
		t.Fatalf("second call should pause after the first completed: %#v", secondPause)
	}
	if len(secondPause.ToolExecutions) != 2 || secondPause.ToolExecutions[0].Status != "completed" ||
		secondPause.ToolExecutions[1].Status != "approval_required" {
		t.Fatalf("completed first call was not preserved: %#v", secondPause.ToolExecutions)
	}
	final, err := runtime.ResumeToolTask(input.TaskID)
	if err != nil { t.Fatal(err) }
	if final.Status != "generated" || final.Output != "Both calculations completed." || generationCalls != 2 {
		t.Fatalf("multi-call continuation failed: %#v; model calls=%d", final, generationCalls)
	}
	if len(final.ToolExecutions) != 2 || final.ToolExecutions[0].Status != "completed" ||
		final.ToolExecutions[1].Status != "completed" {
		t.Fatalf("tool execution history contains missing or repeated calls: %#v", final.ToolExecutions)
	}
}

func TestRunTaskAutoSelectsModelWithGrantedToolSupport(t *testing.T) {
	toolService := newCalculatorToolService(t)
	if err := toolService.SetAgentToolPermission("research-agent", "utility.calculator", true); err != nil { t.Fatal(err) }
	selectorCalled := false
	generatorCalled := false
	runtime := New(&fakeSkills{}, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		t.Fatal("text-only generation should not run when a permitted tool is available")
		return providerservice.ChatGenerationResult{}
	}, nil)
	runtime.SetToolRuntime(toolService, func(_ context.Context, providerID, modelID string, _ []modelgateway.Message, tools []modelgateway.ToolDefinition, _ bool) providerservice.ChatToolGenerationResult {
		generatorCalled = true
		if providerID != "routed-provider" || modelID != "tool-model" { t.Fatalf("wrong auto-selected route: %s/%s", providerID, modelID) }
		if len(tools) != 1 || tools[0].Function.Name != "tool_utility_calculator" { t.Fatalf("wrong permitted tools: %#v", tools) }
		return providerservice.ChatToolGenerationResult{Status:"generated", Text:"Task completed with the tool-capable model."}
	})
	runtime.SetAutomaticModelSelector(func(_ context.Context, messages []modelgateway.Message, tools []modelgateway.ToolDefinition, consent bool, pinnedProviderID, pinnedModelID string) providerservice.AutomaticModelSelectionResult {
		selectorCalled = true
		if !consent || len(tools) != 1 || pinnedProviderID != "" || pinnedModelID != "" {
			t.Fatalf("unexpected tool model preflight arguments: consent=%v tools=%d pinned=%s/%s", consent, len(tools), pinnedProviderID, pinnedModelID)
		}
		return providerservice.AutomaticModelSelectionResult{Status:"selected", ProviderID:"routed-provider", ModelID:"tool-model"}
	})
	input := validInput()
	input.Auto = true
	input.Consent = true
	input.ProviderID = ""
	input.ModelID = ""
	result, err := runtime.RunTask(input)
	if err != nil { t.Fatal(err) }
	if result.Status != "generated" || result.ProviderID != "routed-provider" || result.ModelID != "tool-model" || !selectorCalled || !generatorCalled {
		t.Fatalf("automatic tool task did not preserve its selected route: %#v selector=%v generator=%v", result, selectorCalled, generatorCalled)
	}
}
