package toolregistry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/skills"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

const (
	approvalLifetime             = 5 * time.Minute
	maxPendingApprovals          = 256
	maxActiveToolExecutions      = 16
	maxRetainedToolExecutions    = 100
	maxExecutionErrorMessageSize = 4096
)

type ToolExecutionResult struct {
	ExecutionID    string          `json:"executionId,omitempty"`
	Status         string          `json:"status"`
	ApprovalToken  string          `json:"approvalToken,omitempty"`
	Reasons        []string        `json:"reasons,omitempty"`
	Output         json.RawMessage `json:"output,omitempty"`
	Error          string          `json:"error,omitempty"`
	AccountingError string         `json:"accountingError,omitempty"`
	AuditError     string          `json:"auditError,omitempty"`
	StartedAt      time.Time       `json:"startedAt,omitempty"`
	CompletedAt    time.Time       `json:"completedAt,omitempty"`
	DurationMillis int64           `json:"durationMillis,omitempty"`
}

type approvalChallenge struct {
	AgentID      string
	ToolID       string
	InputSHA256  string
	ExpiresAt    time.Time
}

type executionJob struct {
	result         ToolExecutionResult
	tool           registeredTool
	agentID        string
	input          json.RawMessage
	inputSHA256    string
	approvalGranted bool
	ctx            context.Context
	cancel         context.CancelFunc
	finished       bool
}

func (s *Service) StartToolCall(agentID, toolID, inputJSON, approvalToken string) (ToolExecutionResult, error) {
	if s == nil || s.registry == nil || s.permissions == nil || s.ledger == nil || s.audit == nil || s.policy == nil {
		return ToolExecutionResult{}, errors.New("tool execution service is unavailable")
	}
	agentID = strings.TrimSpace(agentID)
	if err := validateToolAgentID(agentID); err != nil {
		return ToolExecutionResult{}, err
	}
	tool, ok := s.registry.get(toolID)
	if !ok {
		return ToolExecutionResult{}, fmt.Errorf("tool %q is not registered", toolID)
	}
	input := json.RawMessage(inputJSON)
	if err := s.registry.validateInput(toolID, input); err != nil {
		return ToolExecutionResult{}, err
	}
	inputHash := sha256.Sum256(input)
	inputHashText := hex.EncodeToString(inputHash[:])
	now := time.Now().UTC()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ToolExecutionResult{}, errors.New("tool execution service is shutting down")
	}
	currentTool, stillRegistered := s.registry.get(toolID)
	if !stillRegistered {
		s.mu.Unlock()
		return ToolExecutionResult{}, fmt.Errorf("tool %q is no longer registered", toolID)
	}
	tool = currentTool
	if err := tool.validate(input); err != nil {
		s.mu.Unlock()
		return ToolExecutionResult{}, fmt.Errorf("validate tool input: %w", err)
	}
	if s.approvals == nil {
		s.approvals = make(map[string]approvalChallenge)
	}
	if s.jobs == nil {
		s.jobs = make(map[string]*executionJob)
	}
	s.pruneApprovalsLocked(now)
	if s.activeExecutionCountLocked() >= maxActiveToolExecutions {
		result := ToolExecutionResult{Status: "blocked", Reasons: []string{"active-tool-execution-limit-reached"}}
		auditErr := s.appendAuditLocked(agentID, toolID, "", inputHashText, result.Status, result.Reasons, 0)
		s.mu.Unlock()
		if auditErr != nil {
			return result, fmt.Errorf("active execution limit blocked the call and audit failed: %w", auditErr)
		}
		return result, nil
	}

	permitted, err := s.permissions.Allowed(agentID, toolID)
	if err != nil {
		s.mu.Unlock()
		return ToolExecutionResult{}, err
	}

	approvalGranted := false
	if approvalToken != "" {
		challenge, exists := s.approvals[approvalToken]
		if !exists || !now.Before(challenge.ExpiresAt) ||
			challenge.AgentID != agentID || challenge.ToolID != toolID ||
			challenge.InputSHA256 != inputHashText {
			result := ToolExecutionResult{Status: "blocked", Reasons: []string{"approval-token-invalid-expired-or-mismatched"}}
			auditErr := s.appendAuditLocked(agentID, toolID, "", inputHashText, result.Status, result.Reasons, 0)
			s.mu.Unlock()
			if auditErr != nil {
				return result, fmt.Errorf("invalid approval token blocked the call and audit failed: %w", auditErr)
			}
			return result, nil
		}
		approvalGranted = true
	}

	policy := s.policy()
	decision, err := EvaluateAuthorization(policy, s.ledger, tool.definition, permitted, approvalGranted, now)
	if err != nil {
		s.mu.Unlock()
		return ToolExecutionResult{}, err
	}
	if decision.Blocked {
		result := ToolExecutionResult{Status: "blocked", Reasons: append([]string(nil), decision.Reasons...)}
		if auditErr := s.appendAuditLocked(agentID, toolID, "", inputHashText, result.Status, result.Reasons, 0); auditErr != nil {
			s.mu.Unlock()
			return result, fmt.Errorf("tool call blocked and audit failed: %w", auditErr)
		}
		s.mu.Unlock()
		return result, nil
	}
	if decision.ApprovalRequired && !approvalGranted {
		result, issueErr := s.issueApprovalLocked(agentID, toolID, inputHashText, decision.Reasons, now)
		s.mu.Unlock()
		return result, issueErr
	}
	if err := s.pruneJobsLocked(); err != nil {
		s.mu.Unlock()
		return ToolExecutionResult{}, err
	}

	executionID, err := newAuditID()
	if err != nil {
		s.mu.Unlock()
		return ToolExecutionResult{}, err
	}
	start, end, err := toolUsageWindow(policy.BudgetWindow, now)
	if err != nil {
		s.mu.Unlock()
		return ToolExecutionResult{}, err
	}
	proposed := usageledger.Record{
		ID: "tool-estimate-" + executionID,
		OccurredAt: now,
		ProviderID: "tool:" + toolID,
		Operation: "tool:" + toolID,
		Source: usageledger.SourceEstimate,
		Requests: 1,
		ExternalProvider: tool.definition.ExternalService,
		ExternalData: tool.definition.ExternalData,
	}
	if tool.definition.EstimatedCost != nil {
		proposed.Cost = &usageledger.Cost{
			Amount: tool.definition.EstimatedCost.Amount,
			Unit: tool.definition.EstimatedCost.Unit,
		}
	}
	// Re-resolve immediately before reserving. The ledger performs the
	// budget check and durable reservation atomically under its own lock.
	policy = s.policy()
	start, end, err = toolUsageWindow(policy.BudgetWindow, now)
	if err != nil {
		s.mu.Unlock()
		return ToolExecutionResult{}, err
	}
	reservation, err := s.ledger.ReserveEstimate(policy, start, end, proposed, approvalGranted)
	if err != nil {
		s.mu.Unlock()
		return ToolExecutionResult{}, fmt.Errorf("reserve tool usage: %w", err)
	}
	if reservation.Blocked {
		result := ToolExecutionResult{Status: "blocked", Reasons: append([]string(nil), reservation.Reasons...)}
		if auditErr := s.appendAuditLocked(agentID, toolID, "", inputHashText, result.Status, result.Reasons, 0); auditErr != nil {
			s.mu.Unlock()
			return result, fmt.Errorf("tool call blocked and audit failed: %w", auditErr)
		}
		s.mu.Unlock()
		return result, nil
	}
	if reservation.ApprovalRequired && !approvalGranted {
		result, issueErr := s.issueApprovalLocked(agentID, toolID, inputHashText, reservation.Reasons, now)
		s.mu.Unlock()
		return result, issueErr
	}
	if approvalToken != "" {
		delete(s.approvals, approvalToken)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(tool.definition.TimeoutMillis)*time.Millisecond)
	result := ToolExecutionResult{
		ExecutionID: executionID,
		Status: "running",
		StartedAt: now,
	}
	if err := s.appendAuditLocked(agentID, toolID, executionID, inputHashText, "execution_started", nil, 0); err != nil {
		cancel()
		s.mu.Unlock()
		return ToolExecutionResult{}, fmt.Errorf("tool usage was reserved but execution audit could not be written; handler was not invoked: %w", err)
	}
	job := &executionJob{
		result: result,
		tool: tool,
		agentID: agentID,
		input: append(json.RawMessage(nil), input...),
		inputSHA256: inputHashText,
		approvalGranted: approvalGranted,
		ctx: ctx,
		cancel: cancel,
	}
	s.jobs[executionID] = job
	s.jobOrder = append(s.jobOrder, executionID)
	s.wg.Add(1)
	emit := s.emit
	s.mu.Unlock()

	if emit != nil {
		emit("tool:execution:updated", result)
	}
	go s.runToolExecution(executionID, job)
	return result, nil
}

func (s *Service) GetToolExecution(executionID string) (ToolExecutionResult, error) {
	if s == nil {
		return ToolExecutionResult{}, errors.New("tool execution service is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	job, exists := s.jobs[executionID]
	if !exists {
		return ToolExecutionResult{}, errors.New("tool execution was not found or has expired from the in-memory result cache")
	}
	return cloneExecutionResult(job.result), nil
}

func (s *Service) CancelToolExecution(executionID string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	job, exists := s.jobs[executionID]
	if !exists || job.finished || job.cancel == nil {
		return false
	}
	job.cancel()
	return true
}

func (s *Service) issueApprovalLocked(agentID, toolID, inputHash string, reasons []string, now time.Time) (ToolExecutionResult, error) {
	if len(s.approvals) >= maxPendingApprovals {
		result := ToolExecutionResult{Status: "blocked", Reasons: []string{"pending-approval-limit-reached"}}
		if err := s.appendAuditLocked(agentID, toolID, "", inputHash, result.Status, result.Reasons, 0); err != nil {
			return result, fmt.Errorf("pending approval limit blocked the call and audit failed: %w", err)
		}
		return result, errors.New("too many pending tool approvals")
	}
	token, err := newApprovalToken()
	if err != nil {
		return ToolExecutionResult{}, err
	}
	s.approvals[token] = approvalChallenge{
		AgentID: agentID,
		ToolID: toolID,
		InputSHA256: inputHash,
		ExpiresAt: now.Add(approvalLifetime),
	}
	result := ToolExecutionResult{
		Status: "approval_required",
		ApprovalToken: token,
		Reasons: append([]string(nil), reasons...),
	}
	if err := s.appendAuditLocked(agentID, toolID, "", inputHash, result.Status, result.Reasons, 0); err != nil {
		delete(s.approvals, token)
		return ToolExecutionResult{Status: "blocked", Reasons: []string{"tool-audit-write-failed"}}, fmt.Errorf("tool approval could not be issued because the audit log failed: %w", err)
	}
	return result, nil
}

func (s *Service) appendAuditLocked(agentID, toolID, executionID, inputHash, status string, reasons []string, durationMillis int64) error {
	id, err := newAuditID()
	if err != nil {
		return err
	}
	return s.audit.Append(AuditRecord{
		ID: id,
		ExecutionID: executionID,
		AgentID: agentID,
		ToolID: toolID,
		InputSHA256: inputHash,
		Status: status,
		Reasons: append([]string(nil), reasons...),
		DurationMillis: durationMillis,
		OccurredAt: time.Now().UTC(),
	})
}

func (s *Service) pruneApprovalsLocked(now time.Time) {
	for token, challenge := range s.approvals {
		if !now.Before(challenge.ExpiresAt) {
			delete(s.approvals, token)
		}
	}
}

func (s *Service) activeExecutionCountLocked() int {
	active := 0
	for _, job := range s.jobs {
		if !job.finished {
			active++
		}
	}
	return active
}

func (s *Service) pruneJobsLocked() error {
	for len(s.jobs) >= maxRetainedToolExecutions {
		removed := false
		for index, executionID := range s.jobOrder {
			job, exists := s.jobs[executionID]
			if exists && job.finished {
				delete(s.jobs, executionID)
				s.jobOrder = append(s.jobOrder[:index], s.jobOrder[index+1:]...)
				removed = true
				break
			}
		}
		if !removed {
			return errors.New("tool execution result cache is full")
		}
	}
	return nil
}

func (s *Service) runToolExecution(executionID string, job *executionJob) {
	defer s.wg.Done()
	started := time.Now()
	status := "completed"
	var output json.RawMessage
	var executionErr error
	invoked := false
	executionStarted := time.Time{}

	if reason := s.recheckBeforeExecution(job); reason != "" {
		status = "blocked"
		executionErr = errors.New(reason)
	} else if err := job.ctx.Err(); err != nil {
		status = statusForContextError(err)
		executionErr = err
	} else {
		invoked = true
		executionStarted = time.Now()
		output, executionErr = job.tool.execute(job.ctx, job.input)
		if ctxErr := job.ctx.Err(); ctxErr != nil {
			status = statusForContextError(ctxErr)
			executionErr = ctxErr
			output = nil
		} else if executionErr != nil {
			status = "failed"
		}
	}

	duration := time.Since(started)
	completedAt := time.Now().UTC()
	accountingError := ""
	actual := usageledger.Record{
		ID: "tool-actual-" + executionID,
		OccurredAt: completedAt,
		ProviderID: "tool:" + job.tool.definition.ID,
		Operation: "tool:" + job.tool.definition.ID,
		Source: usageledger.SourceActual,
		ComputeMillis: duration.Milliseconds(),
	}
	if invoked {
		actual.ComputeMillis = time.Since(executionStarted).Milliseconds()
		if err := s.ledger.Append(actual); err != nil {
			accountingError = err.Error()
		}
	}
	auditError := ""
	reasons := []string{}
	if status == "failed" {
		reasons = append(reasons, "handler-failed")
	} else if status == "timed_out" {
		reasons = append(reasons, "execution-timeout")
	} else if status == "cancelled" {
		reasons = append(reasons, "execution-cancelled")
	} else if status == "blocked" {
		reasons = append(reasons, "execution-policy-changed-before-handler")
	}
	if err := s.appendAuditLockedSafe(job.agentID, job.tool.definition.ID, executionID, job.inputSHA256, status, reasons, duration.Milliseconds()); err != nil {
		auditError = err.Error()
	}

	result := ToolExecutionResult{
		ExecutionID: executionID,
		Status: status,
		Output: append(json.RawMessage(nil), output...),
		StartedAt: job.result.StartedAt,
		CompletedAt: completedAt,
		DurationMillis: duration.Milliseconds(),
		AccountingError: accountingError,
		AuditError: auditError,
	}
	if executionErr != nil {
		result.Error = truncateExecutionError(executionErr.Error())
	}
	s.mu.Lock()
	job.result = result
	job.finished = true
	job.cancel()
	emit := s.emit
	s.mu.Unlock()
	if emit != nil {
		emit("tool:execution:updated", cloneExecutionResult(result))
	}
}

func (s *Service) recheckBeforeExecution(job *executionJob) string {
	if _, exists := s.registry.get(job.tool.definition.ID); !exists { return "tool-unregistered" }
	permitted, err := s.permissions.Allowed(job.agentID, job.tool.definition.ID)
	if err != nil {
		return "permission-check-failed"
	}
	if !permitted {
		return "agent-tool-permission-revoked"
	}
	policy := s.policy()
	if err := policy.Validate(); err != nil {
		return "execution-policy-invalid"
	}
	if policy.Mode == executionpolicy.ModeManual {
		return "manual-selection-required"
	}
	if job.tool.definition.ExternalService && !policy.AllowExternalProviders {
		return "external-providers-disabled"
	}
	if (policy.Mode == executionpolicy.ModeApproval ||
		(job.tool.definition.ExternalData && policy.RequireApprovalForExternalData) ||
		(job.tool.definition.EstimatedCost == nil && (policy.RequireApprovalForUnknownCost || policy.MaxEstimatedCost != nil)) ||
		job.tool.definition.RequiresApproval ||
		job.tool.definition.Risk == RiskWrite ||
		job.tool.definition.Risk == RiskDestructive) && !job.approvalGranted {
		return "execution-now-requires-user-approval"
	}
	start, end, err := toolUsageWindow(policy.BudgetWindow, job.result.StartedAt)
	if err != nil {
		return "usage-window-invalid"
	}
	totals, err := s.ledger.Snapshot(start, end)
	if err != nil {
		return "usage-ledger-unavailable"
	}
	if policy.MaxRequests > 0 && totals.Requests > int64(policy.MaxRequests) {
		return "request-budget-exceeded"
	}
	if policy.MaxTokens > 0 && totals.InputTokens+totals.OutputTokens > int64(policy.MaxTokens) {
		return "token-budget-exceeded"
	}
	if policy.MaxEstimatedCost != nil {
		for unit, amount := range totals.Costs {
			if unit != policy.MaxEstimatedCost.Unit {
				return "incompatible-cost-unit"
			}
			if amount > policy.MaxEstimatedCost.Amount {
				return "cost-budget-exceeded"
			}
		}
	}
	return ""
}

func (s *Service) appendAuditLockedSafe(agentID, toolID, executionID, inputHash, status string, reasons []string, durationMillis int64) error {
	id, err := newAuditID()
	if err != nil {
		return err
	}
	return s.audit.Append(AuditRecord{
		ID: id,
		ExecutionID: executionID,
		AgentID: agentID,
		ToolID: toolID,
		InputSHA256: inputHash,
		Status: status,
		Reasons: append([]string(nil), reasons...),
		DurationMillis: durationMillis,
		OccurredAt: time.Now().UTC(),
	})
}

func statusForContextError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed_out"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return "failed"
}

func newApprovalToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate one-time tool approval token: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func validateToolAgentID(agentID string) error {
	return skills.ValidateAgentID(agentID)
}

func cloneExecutionResult(result ToolExecutionResult) ToolExecutionResult {
	result.Output = append(json.RawMessage(nil), result.Output...)
	result.Reasons = append([]string(nil), result.Reasons...)
	return result
}

func truncateExecutionError(message string) string {
	if len(message) > maxExecutionErrorMessageSize {
		return message[:maxExecutionErrorMessageSize]
	}
	return message
}
