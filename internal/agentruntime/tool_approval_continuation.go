package agentruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/toolregistry"
)

type pendingToolTask struct {
	input RunTaskInput
	messages []modelgateway.Message
	modelTools []modelgateway.ToolDefinition
	byFunction map[string]toolregistry.Definition
	currentCall modelgateway.ToolCall
	approvalToken string
	remainingCalls []modelgateway.ToolCall
	round int
	totalCalls int
	seenCallIDs map[string]struct{}
	result toolLoopResult
	skills []SkillActivation
	startedAt time.Time
	busy bool
}

func cloneModelMessages(messages []modelgateway.Message) []modelgateway.Message {
	out := make([]modelgateway.Message, len(messages))
	copy(out, messages)
	for i := range out {
		out[i].ToolCalls = append([]modelgateway.ToolCall(nil), messages[i].ToolCalls...)
	}
	return out
}

func cloneToolDefinitions(items map[string]toolregistry.Definition) map[string]toolregistry.Definition {
	out := make(map[string]toolregistry.Definition, len(items))
	for key, value := range items { out[key] = value }
	return out
}

func cloneCallIDs(items map[string]struct{}) map[string]struct{} {
	out := make(map[string]struct{}, len(items))
	for key := range items { out[key] = struct{}{} }
	return out
}

func cloneToolLoopResult(value toolLoopResult) toolLoopResult {
	value.ToolExecutions = append([]ToolExecutionSummary(nil), value.ToolExecutions...)
	return value
}

func (s *Service) savePendingToolTask(taskID string, pending *pendingToolTask) bool {
	if s == nil || pending == nil { return false }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed { return false }
	if s.pendingToolTasks == nil { s.pendingToolTasks = make(map[string]*pendingToolTask) }
	if _, exists := s.pendingToolTasks[taskID]; exists { return false }
	s.pendingToolTasks[taskID] = pending
	return true
}

// ResumeToolTask consumes the in-memory approval continuation. The approval
// token remains private to the backend and the registry validates its expiry,
// exact payload binding, current permissions, and current execution policy.
func (s *Service) ResumeToolTask(taskID string) (TaskResult, error) {
	if s == nil { return TaskResult{}, errors.New("agent runtime is unavailable") }
	taskID = strings.TrimSpace(taskID)
	s.mu.Lock()
	pending := s.pendingToolTasks[taskID]
	if pending == nil || pending.busy {
		s.mu.Unlock()
		return TaskResult{}, errors.New("no resumable tool approval exists for this task")
	}
	if s.closed || s.tools == nil || s.generateTools == nil {
		s.mu.Unlock()
		return TaskResult{}, errors.New("agent runtime is unavailable")
	}
	if _, active := s.active[taskID]; active {
		s.mu.Unlock()
		return TaskResult{}, ErrTaskAlreadyRunning
	}
	pending.busy = true
	ctx, cancel := context.WithTimeout(context.Background(), taskTimeout)
	s.active[taskID] = cancel
	s.wg.Add(1)
	toolsService, generate := s.tools, s.generateTools
	s.mu.Unlock()

	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.active, taskID)
		if current := s.pendingToolTasks[taskID]; current != nil { current.busy = false }
		s.mu.Unlock()
		s.wg.Done()
	}()

	state := pending
	execution, err := toolsService.StartToolCall(state.input.AgentID, state.byFunction[state.currentCall.Function.Name].ID, strings.TrimSpace(state.currentCall.Function.Arguments), state.approvalToken)
	if err != nil {
		return s.finishPendingToolTask(taskID, state, "failed", "The approved tool call could not be started: "+err.Error()), nil
	}
	if execution.Status != "running" || execution.ExecutionID == "" {
		message := "The pending tool call was blocked when approval was revalidated."
		if len(execution.Reasons) > 0 { message += " " + strings.Join(execution.Reasons, ", ") }
		return s.finishPendingToolTask(taskID, state, "blocked", message), nil
	}
	completed, waitErr := waitForToolExecution(ctx, toolsService, execution.ExecutionID)
	if waitErr != nil {
		return s.finishPendingToolTask(taskID, state, "cancelled", waitErr.Error()), nil
	}
	if completed.Status != "completed" || completed.AccountingError != "" || completed.AuditError != "" {
		message := "The approved tool call did not complete cleanly."
		if completed.Error != "" { message += " " + completed.Error }
		return s.finishPendingToolTask(taskID, state, "failed", message), nil
	}
	completedSummary := ToolExecutionSummary{
		ToolID: state.byFunction[state.currentCall.Function.Name].ID,
		ExecutionID: completed.ExecutionID,
		Status: completed.Status,
		DurationMillis: completed.DurationMillis,
	}
	if len(state.result.ToolExecutions) > 0 {
		state.result.ToolExecutions = append(state.result.ToolExecutions[:len(state.result.ToolExecutions)-1], completedSummary)
	} else {
		state.result.ToolExecutions = append(state.result.ToolExecutions, completedSummary)
	}
	output := strings.TrimSpace(string(completed.Output))
	if output == "" { output = "{}" }
	state.messages = append(state.messages, modelgateway.Message{
		Role: modelgateway.RoleTool,
		Name: state.currentCall.Function.Name,
		ToolCallID: state.currentCall.ID,
		Content: output,
	})
	// The original approval has now been consumed. Remove its pending marker
	// before any later provider round so a provider-consent response cannot be
	// mistaken for another approval of the already executed tool.
	s.mu.Lock()
	delete(s.pendingToolTasks, taskID)
	s.mu.Unlock()

	// Continue any other calls returned in the same assistant turn. Each call
	// is independently re-authorized; another approval pauses at that exact call.
	if result, paused := s.executeContinuationCalls(ctx, state, state.remainingCalls, toolsService); paused {
		return s.taskResultFromLoop(state, result), nil
	} else if result.Status != "" {
		return s.taskResultFromLoop(state, result), nil
	}
	return s.resumeModelRounds(ctx, state, toolsService, generate)
}

func (s *Service) executeContinuationCalls(ctx context.Context, state *pendingToolTask, calls []modelgateway.ToolCall, toolsService ToolExecutionService) (toolLoopResult, bool) {
	for index, call := range calls {
		if err := ctx.Err(); err != nil {
			state.result.Status = "cancelled"
			state.result.Message = "Agent task was cancelled."
			return state.result, false
		}
		if call.Type != "function" || strings.TrimSpace(call.ID) == "" {
			state.result.Status = "blocked"
			state.result.Message = "The model returned a malformed tool-call envelope."
			return state.result, false
		}
		if _, duplicate := state.seenCallIDs[call.ID]; duplicate {
			state.result.Status = "blocked"
			state.result.Message = "The model reused a tool-call ID."
			return state.result, false
		}
		state.seenCallIDs[call.ID] = struct{}{}
		definition, ok := state.byFunction[call.Function.Name]
		if !ok {
			state.result.Status = "blocked"
			state.result.Message = "The model requested a tool that is not permitted for this agent."
			return state.result, false
		}
		arguments := strings.TrimSpace(call.Function.Arguments)
		var object map[string]json.RawMessage
		if len(arguments) == 0 || len(arguments) > maxToolArgumentBytes || json.Unmarshal([]byte(arguments), &object) != nil || object == nil {
			state.result.Status = "blocked"
			state.result.Message = "The model returned invalid or oversized tool arguments."
			return state.result, false
		}
		state.totalCalls++
		if state.totalCalls > maxToolCallsPerTask {
			state.result.Status = "blocked"
			state.result.Message = fmt.Sprintf("The model exceeded the %d-tool-call task limit.", maxToolCallsPerTask)
			return state.result, false
		}
		execution, err := toolsService.StartToolCall(state.input.AgentID, definition.ID, arguments, "")
		if err != nil {
			state.result.Status = "failed"
			state.result.Message = "The tool execution service rejected the call: " + err.Error()
			return state.result, false
		}
		if execution.Status == "approval_required" {
			state.result.ToolExecutions = append(state.result.ToolExecutions, ToolExecutionSummary{ToolID: definition.ID, Status: "approval_required"})
			state.result.Status = "approval_required"
			state.result.Message = "Another tool call is waiting for approval."
			next := &pendingToolTask{
				input: state.input, messages: cloneModelMessages(state.messages),
				modelTools: append([]modelgateway.ToolDefinition(nil), state.modelTools...),
				byFunction: cloneToolDefinitions(state.byFunction), currentCall: call,
				approvalToken: execution.ApprovalToken,
				remainingCalls: append([]modelgateway.ToolCall(nil), calls[index+1:]...),
				round: state.round, totalCalls: state.totalCalls,
				seenCallIDs: cloneCallIDs(state.seenCallIDs), result: cloneToolLoopResult(state.result),
				skills: append([]SkillActivation(nil), state.skills...), startedAt: state.startedAt,
			}
			if execution.ApprovalToken == "" || !s.replacePendingToolTask(state.input.TaskID, next) {
				state.result.Status = "failed"
				state.result.Message = "The runtime could not safely retain the next tool approval."
			}
			return state.result, true
		}
		if execution.Status == "blocked" {
			state.result.Status = "blocked"
			state.result.Message = "The execution policy blocked a requested tool: " + strings.Join(execution.Reasons, ", ")
			return state.result, false
		}
		if execution.Status != "running" || execution.ExecutionID == "" {
			state.result.Status = "failed"
			state.result.Message = "The tool service returned an unexpected execution state."
			return state.result, false
		}
		completed, waitErr := waitForToolExecution(ctx, toolsService, execution.ExecutionID)
		state.result.ToolExecutions = append(state.result.ToolExecutions, ToolExecutionSummary{ToolID: definition.ID, ExecutionID: execution.ExecutionID, Status: completed.Status, DurationMillis: completed.DurationMillis})
		if waitErr != nil {
			state.result.Status = "cancelled"
			state.result.Message = waitErr.Error()
			return state.result, false
		}
		if completed.Status != "completed" || completed.AccountingError != "" || completed.AuditError != "" {
			state.result.Status = "failed"
			state.result.Message = "Tool execution did not complete cleanly."
			return state.result, false
		}
		toolOutput := strings.TrimSpace(string(completed.Output))
		if toolOutput == "" { toolOutput = "{}" }
		state.messages = append(state.messages, modelgateway.Message{Role: modelgateway.RoleTool, Name: call.Function.Name, ToolCallID: call.ID, Content: toolOutput})
	}
	return toolLoopResult{}, false
}

func (s *Service) replacePendingToolTask(taskID string, pending *pendingToolTask) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed { return false }
	if s.pendingToolTasks == nil { s.pendingToolTasks = make(map[string]*pendingToolTask) }
	s.pendingToolTasks[taskID] = pending
	return true
}

func (s *Service) resumeModelRounds(ctx context.Context, state *pendingToolTask, toolsService ToolExecutionService, generate ToolGenerateFunc) (TaskResult, error) {
	for round := state.round + 1; round < maxToolRounds; round++ {
		generated := generate(ctx, state.input.ProviderID, state.input.ModelID, state.messages, state.modelTools, state.input.Consent)
		state.result.InputTokens += generated.InputTokens
		state.result.OutputTokens += generated.OutputTokens
		if generated.Status != "generated" {
			state.result.Status = generated.Status
			state.result.Message = generated.Message
			state.result.PartialOutput = generated.Text
			if generated.Status == "approval_required" {
				state.result.Status = "blocked"
				state.result.Message = "The provider requires a separate consent step for this continuation. Start a new task with explicit provider consent."
			}
			return s.taskResultFromLoop(state, state.result), nil
		}
		if len(generated.ToolCalls) == 0 {
			if strings.TrimSpace(generated.Text) == "" {
				state.result.Status = "failed"
				state.result.Message = "The model returned an empty final response."
				return s.taskResultFromLoop(state, state.result), nil
			}
			state.result.Status = "generated"
			state.result.Message = generated.Message
			state.result.Output = generated.Text
			state.result.PartialOutput = ""
			if s.emit != nil {
				s.emit("agent:task:stream", map[string]string{"taskId": state.input.TaskID, "chunk": generated.Text})
			}
			return s.taskResultFromLoop(state, state.result), nil
		}
		if state.totalCalls+len(generated.ToolCalls) > maxToolCallsPerTask {
			state.result.Status = "blocked"
			state.result.Message = fmt.Sprintf("The model exceeded the %d-tool-call task limit.", maxToolCallsPerTask)
			return s.taskResultFromLoop(state, state.result), nil
		}
		state.messages = append(state.messages, modelgateway.Message{Role: modelgateway.RoleAssistant, Content: generated.Text, ToolCalls: append([]modelgateway.ToolCall(nil), generated.ToolCalls...)})
		state.round = round
		if result, paused := s.executeContinuationCalls(ctx, state, generated.ToolCalls, toolsService); paused {
			return s.taskResultFromLoop(state, result), nil
		} else if result.Status != "" {
			return s.taskResultFromLoop(state, result), nil
		}
	}
	state.result.Status = "blocked"
	state.result.Message = "The model reached the bounded tool-loop limit."
	return s.taskResultFromLoop(state, state.result), nil
}

func (s *Service) finishPendingToolTask(taskID string, state *pendingToolTask, status, message string) TaskResult {
	state.result.Status = status
	state.result.Message = message
	s.mu.Lock()
	delete(s.pendingToolTasks, taskID)
	s.mu.Unlock()
	return s.taskResultFromLoop(state, state.result)
}

func (s *Service) taskResultFromLoop(state *pendingToolTask, result toolLoopResult) TaskResult {
	var approval *PendingToolApproval
	s.mu.Lock()
	if result.Status == "approval_required" {
		if pending := s.pendingToolTasks[state.input.TaskID]; pending != nil {
			definition := pending.byFunction[pending.currentCall.Function.Name]
			approval = &PendingToolApproval{
				ToolID: definition.ID, ToolName: definition.Name,
				Description: definition.Description, Arguments: pending.currentCall.Function.Arguments,
			}
		}
	} else {
		delete(s.pendingToolTasks, state.input.TaskID)
	}
	s.mu.Unlock()
	started := state.startedAt
	if started.IsZero() { started = time.Now().UTC() }
	return TaskResult{
		TaskID: state.input.TaskID, AgentID: state.input.AgentID, AgentName: state.input.AgentName,
		ProviderID: state.input.ProviderID, ModelID: state.input.ModelID,
		Status: result.Status, Message: result.Message, Output: result.Output, PartialOutput: result.PartialOutput,
		Skills: append([]SkillActivation(nil), state.skills...), InputTokens: result.InputTokens, OutputTokens: result.OutputTokens,
		StartedAt: started, FinishedAt: time.Now().UTC(), ToolExecutions: result.ToolExecutions, PendingToolApproval: approval,
	}
}

func (s *Service) HasPendingToolApproval(taskID string) bool {
	if s == nil { return false }
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := s.pendingToolTasks[strings.TrimSpace(taskID)]
	return pending != nil && !pending.busy
}

// GetPendingToolApproval exposes only the exact call details needed by the
// approval UI. The private approval token and continuation state stay backend-only.
func (s *Service) GetPendingToolApproval(taskID string) (PendingToolApproval, bool) {
	if s == nil { return PendingToolApproval{}, false }
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := s.pendingToolTasks[strings.TrimSpace(taskID)]
	if pending == nil || pending.busy {
		return PendingToolApproval{}, false
	}
	definition, ok := pending.byFunction[pending.currentCall.Function.Name]
	if !ok {
		return PendingToolApproval{}, false
	}
	return PendingToolApproval{
		ToolID: definition.ID, ToolName: definition.Name,
		Description: definition.Description, Arguments: pending.currentCall.Function.Arguments,
	}, true
}

// RejectPendingToolTask discards the exact in-memory continuation. It never
// invokes the tool handler or sends another model request.
func (s *Service) RejectPendingToolTask(taskID string) bool {
	if s == nil { return false }
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := s.pendingToolTasks[strings.TrimSpace(taskID)]
	if pending == nil || pending.busy { return false }
	delete(s.pendingToolTasks, strings.TrimSpace(taskID))
	return true
}

var _ = time.Now
