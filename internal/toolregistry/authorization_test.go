package toolregistry

import (
	"testing"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func testToolDefinition() Definition {
	return Definition{
		ID: "text.echo", Name: "Echo", Description: "Returns supplied text.",
		InputSchema: []byte(`{"type":"object"}`), Risk: RiskReadOnly, TimeoutMillis: 1000,
	}
}

func TestAuthorizationRequiresAgentGrantAndApproval(t *testing.T) {
	policy := executionpolicy.Default()
	ledger := usageledger.New()
	definition := testToolDefinition()

	decision, err := EvaluateAuthorization(policy, ledger, definition, false, false, time.Now())
	if err != nil { t.Fatal(err) }
	if decision.Status != "blocked" || decision.Allowed {
		t.Fatalf("missing per-agent grant should block: %#v", decision)
	}

	decision, err = EvaluateAuthorization(policy, ledger, definition, true, false, time.Now())
	if err != nil { t.Fatal(err) }
	if decision.Status != "approval_required" || decision.Allowed {
		t.Fatalf("unknown tool cost should require approval under default policy: %#v", decision)
	}

	decision, err = EvaluateAuthorization(policy, ledger, definition, true, true, time.Now())
	if err != nil { t.Fatal(err) }
	if decision.Status != "authorized" || !decision.Allowed {
		t.Fatalf("explicit approval should authorize preflight: %#v", decision)
	}
}

func TestAuthorizationRequiresApprovalForWriteTools(t *testing.T) {
	definition := testToolDefinition()
	definition.Risk = RiskWrite
	definition.EstimatedCost = &executionpolicy.CostLimit{Amount: 0, Unit: "USD"}
	policy := executionpolicy.Default()
	policy.RequireApprovalForUnknownCost = false

	decision, err := EvaluateAuthorization(policy, usageledger.New(), definition, true, false, time.Now())
	if err != nil { t.Fatal(err) }
	if decision.Status != "approval_required" || decision.Allowed {
		t.Fatalf("write tool should require approval: %#v", decision)
	}
}

func TestAuthorizationRequiresApprovalForDestructiveTools(t *testing.T) {
	definition := testToolDefinition()
	definition.Risk = RiskDestructive
	definition.EstimatedCost = &executionpolicy.CostLimit{Amount: 0, Unit: "USD"}
	policy := executionpolicy.Default()
	policy.RequireApprovalForUnknownCost = false

	decision, err := EvaluateAuthorization(policy, usageledger.New(), definition, true, false, time.Now())
	if err != nil { t.Fatal(err) }
	if decision.Status != "approval_required" || decision.Allowed {
		t.Fatalf("destructive tool should require approval: %#v", decision)
	}
}

func TestAuthorizationRespectsManualModeAndRequestBudget(t *testing.T) {
	definition := testToolDefinition()
	definition.EstimatedCost = &executionpolicy.CostLimit{Amount: 0, Unit: "USD"}
	policy := executionpolicy.Default()
	policy.RequireApprovalForUnknownCost = false
	policy.Mode = executionpolicy.ModeManual

	decision, err := EvaluateAuthorization(policy, usageledger.New(), definition, true, true, time.Now())
	if err != nil { t.Fatal(err) }
	if decision.Status != "blocked" {
		t.Fatalf("manual mode must block agent-initiated tool calls: %#v", decision)
	}

	policy = executionpolicy.Default()
	policy.RequireApprovalForUnknownCost = false
	policy.BudgetWindow = executionpolicy.WindowLifetime
	policy.MaxRequests = 1
	ledger := usageledger.New()
	now := time.Now()
	if err := ledger.Append(usageledger.Record{
		ID: "existing-tool-call", OccurredAt: now, ProviderID: "tool:text.echo",
		Operation: "tool:text.echo", Source: usageledger.SourceEstimate, Requests: 1,
	}); err != nil { t.Fatal(err) }
	decision, err = EvaluateAuthorization(policy, ledger, definition, true, true, now.Add(time.Second))
	if err != nil { t.Fatal(err) }
	if decision.Status != "blocked" || !containsReason(decision.Reasons, "request-budget-exceeded") {
		t.Fatalf("request budget should block the next tool call: %#v", decision)
	}
}

func TestAuthorizationBlocksDisabledExternalServices(t *testing.T) {
	definition := testToolDefinition()
	definition.ExternalService = true
	definition.EstimatedCost = &executionpolicy.CostLimit{Amount: 0, Unit: "USD"}
	policy := executionpolicy.Default()
	policy.AllowExternalProviders = false
	policy.RequireApprovalForUnknownCost = false

	decision, err := EvaluateAuthorization(policy, usageledger.New(), definition, true, true, time.Now())
	if err != nil { t.Fatal(err) }
	if decision.Status != "blocked" || !containsReason(decision.Reasons, "external-providers-disabled") {
		t.Fatalf("disabled external service should be blocked: %#v", decision)
	}
}

func containsReason(reasons []string, target string) bool {
	for _, reason := range reasons {
		if reason == target { return true }
	}
	return false
}
