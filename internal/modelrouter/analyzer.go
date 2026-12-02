package modelrouter

import (
	"errors"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

const (
	defaultAnalysisOutputTokens  = 1024
	contextSafetyReserveTokens = 128
)

// RequestAnalysis contains conservative requirements derived only from the
// request structure. It does not guess modality or task difficulty from prose.
type RequestAnalysis struct {
	Requirements          Requirements
	EstimatedInputTokens  int
	RequiredContextWindow int
	UsesToolCalling       bool
}

// AnalyzeRequest estimates text-token demand, detects image attachments, and
// identifies explicit tool use. The estimate is not a provider tokenizer. Unknown
// model context limits remain eligible; known undersized limits are rejected.
func AnalyzeRequest(messages []modelgateway.Message, tools []modelgateway.ToolDefinition, outputTokens int) (RequestAnalysis, error) {
	if len(messages) == 0 {
		return RequestAnalysis{}, errors.New("at least one message is required for request analysis")
	}
	if outputTokens <= 0 {
		outputTokens = defaultAnalysisOutputTokens
	}

	totalBytes := 0
	imageCount := 0
	usesTools := len(tools) > 0
	for _, message := range messages {
		totalBytes += len(message.Content) + len(message.Name) + len(message.ToolCallID)
		imageCount += len(message.Attachments)
		for _, call := range message.ToolCalls {
			totalBytes += len(call.ID) + len(call.Type) + len(call.Function.Name) + len(call.Function.Arguments)
			usesTools = true
		}
		if message.Role == modelgateway.RoleTool {
			usesTools = true
		}
	}
	for _, tool := range tools {
		totalBytes += len(tool.Type) + len(tool.Function.Name) + len(tool.Function.Description) + len(tool.Function.Parameters)
	}
	estimated := (totalBytes + 3) / 4
	// Reserve a conservative fixed allowance per image. Provider-specific
	// image tokenization varies, but image-bearing requests must not be
	// analyzed as text-only or receive a zero-cost context estimate.
	estimated += imageCount * 2048
	estimated += len(messages) * 4
	if estimated < 1 {
		estimated = 1
	}
	requiredContext := estimated + outputTokens + contextSafetyReserveTokens

	requirements := Requirements{
		MinimumContextWindow: requiredContext,
		MinimumOutputTokens: outputTokens,
		RequireToolCalling: usesTools,
		RequireImageInput: imageCount > 0,
	}
	return RequestAnalysis{
		Requirements: requirements,
		EstimatedInputTokens: estimated,
		RequiredContextWindow: requiredContext,
		UsesToolCalling: usesTools,
	}, nil
}

