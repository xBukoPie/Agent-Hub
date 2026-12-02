package modelrouter

import (
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

func TestAnalyzeRequestEstimatesContextAndRequiresToolCalling(t *testing.T) {
	messages := []modelgateway.Message{
		{Role: modelgateway.RoleUser, Content: "Please inspect this task."},
		{Role: modelgateway.RoleAssistant, Content: "I will use a tool."},
	}
	tools := []modelgateway.ToolDefinition{{
		Type: "function",
		Function: modelgateway.ToolFunction{
			Name: "read_file",
			Description: "Read a permitted project file",
			Parameters: []byte(`{"type":"object"}`),
		},
	}}

	got, err := AnalyzeRequest(messages, tools, 512)
	if err != nil {
		t.Fatal(err)
	}
	if !got.UsesToolCalling || !got.Requirements.RequireToolCalling {
		t.Fatal("tool-enabled request did not require tool calling")
	}
	if got.EstimatedInputTokens <= 0 || got.RequiredContextWindow <= got.EstimatedInputTokens {
		t.Fatalf("invalid context estimate: %#v", got)
	}
	if got.Requirements.MinimumOutputTokens != 512 {
		t.Fatalf("minimum output requirement = %d, want 512", got.Requirements.MinimumOutputTokens)
	}
	if got.Requirements.MinimumContextWindow != got.RequiredContextWindow {
		t.Fatalf("minimum context requirement = %d, want %d", got.Requirements.MinimumContextWindow, got.RequiredContextWindow)
	}
}

func TestAnalyzeRequestDetectsToolHistoryAndRejectsEmptyMessages(t *testing.T) {
	_, err := AnalyzeRequest(nil, nil, 0)
	if err == nil {
		t.Fatal("expected empty request to be rejected")
	}

	got, err := AnalyzeRequest([]modelgateway.Message{{
		Role: modelgateway.RoleAssistant,
		ToolCalls: []modelgateway.ToolCall{{
			ID: "call-1", Type: "function",
			Function: modelgateway.ToolCallFunction{Name: "read_file", Arguments: `{}`},
		}},
	}}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Requirements.RequireToolCalling {
		t.Fatal("tool-call history did not require tool calling")
	}
}
