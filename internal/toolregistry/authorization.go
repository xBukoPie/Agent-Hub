package toolregistry

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

type AuthorizationDecision struct {
	Status           string   `json:"status"`
	Allowed          bool     `json:"allowed"`
	ApprovalRequired bool     `json:"approvalRequired"`
	Blocked          bool     `json:"blocked"`
	Reasons          []string `json:"reasons,omitempty"`
}

func EvaluateAuthorization(
	policy executionpolicy.Policy,
	ledger *usageledger.Ledger,
	definition Definition,
	permitted bool,
	approvalGranted bool,
	now time.Time,
) (AuthorizationDecision, error) {
	decision := AuthorizationDecision{Reasons: []string{}}
	if err := policy.Validate(); err != nil {
		return decision, err
	}
	if err := definition.Validate(); err != nil {
		return decision, err
	}
	if ledger == nil {
		return decision, errors.New("usage ledger is unavailable")
	}
	if !permitted {
		return blockedDecision("agent-tool-permission-required"), nil
	}

	start, end, err := toolUsageWindow(policy.BudgetWindow, now)
	if err != nil {
		return decision, err
	}
	proposed := usageledger.Record{
		ID: "tool-preflight-" + definition.ID,
		OccurredAt: now,
		ProviderID: "tool:" + definition.ID,
		Operation: "tool:" + definition.ID,
		Source: usageledger.SourceEstimate,
		Requests: 1,
		ExternalProvider: definition.ExternalService,
		ExternalData: definition.ExternalData,
	}
	if definition.EstimatedCost != nil {
		proposed.Cost = &usageledger.Cost{
			Amount: definition.EstimatedCost.Amount,
			Unit: definition.EstimatedCost.Unit,
		}
	}
	usageDecision, err := ledger.Evaluate(policy, start, end, proposed)
	if err != nil {
		return decision, fmt.Errorf("evaluate tool usage policy: %w", err)
	}
	decision.Blocked = usageDecision.Blocked
	decision.ApprovalRequired = usageDecision.ApprovalRequired ||
		definition.RequiresApproval || definition.Risk == RiskWrite || definition.Risk == RiskDestructive
	decision.Reasons = append(decision.Reasons, usageDecision.Reasons...)
	if definition.RequiresApproval {
		decision.Reasons = append(decision.Reasons, "tool-requires-approval")
	}
	if definition.Risk == RiskWrite {
		decision.Reasons = append(decision.Reasons, "write-tool-approval-required")
	}
	if definition.Risk == RiskDestructive {
		decision.Reasons = append(decision.Reasons, "destructive-tool-approval-required")
	}
	if decision.Blocked {
		decision.Status = "blocked"
		return decision, nil
	}
	if decision.ApprovalRequired && !approvalGranted {
		decision.Status = "approval_required"
		return decision, nil
	}
	decision.Status = "authorized"
	decision.Allowed = true
	return decision, nil
}

func blockedDecision(reason string) AuthorizationDecision {
	return AuthorizationDecision{
		Status: "blocked",
		Blocked: true,
		Reasons: []string{reason},
	}
}

func toolUsageWindow(window executionpolicy.BudgetWindow, now time.Time) (time.Time, time.Time, error) {
	now = now.Local()
	end := now.Add(time.Nanosecond)
	switch window {
	case "", executionpolicy.WindowLifetime:
		return time.Time{}, end, nil
	case executionpolicy.WindowDaily:
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		return start, end, nil
	case executionpolicy.WindowMonthly:
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		return start, end, nil
	default:
		return time.Time{}, time.Time{}, fmt.Errorf("unsupported tool usage window %q", strings.TrimSpace(string(window)))
	}
}
