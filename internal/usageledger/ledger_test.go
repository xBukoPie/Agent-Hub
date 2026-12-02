package usageledger

import (
	"errors"
	"os"
	"fmt"
	"sync"
	"path/filepath"
	"testing"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
)

func TestAppendAndSnapshotSeparateUsageUnits(t *testing.T) {
	ledger := New()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	record := Record{
		ID: "estimate-1", OccurredAt: now, ProviderID: "provider-a",
		ModelID: "model-a", Operation: "text-generation", Source: SourceEstimate,
		Requests: 1, InputTokens: 100, OutputTokens: 50,
		AudioSeconds: 2.5, Credits: 3, CreditUnit: "provider-a:credits",
		Cost: &Cost{Amount: 0.02, Unit: "USD"},
	}
	if err := ledger.Append(record); err != nil { t.Fatal(err) }
	totals, err := ledger.Snapshot(now.Add(-time.Minute), now.Add(time.Minute))
	if err != nil { t.Fatal(err) }
	if totals.InputTokens != 100 || totals.OutputTokens != 50 || totals.Requests != 1 {
		t.Fatalf("unexpected token/request totals: %#v", totals)
	}
	if totals.Costs["USD"] != 0.02 || totals.Credits["provider-a:credits"] != 3 {
		t.Fatalf("unexpected monetary totals: %#v", totals)
	}
}

func TestActualRecordSupersedesEstimate(t *testing.T) {
	ledger := New()
	now := time.Now().UTC()
	if err := ledger.Append(Record{
		ID: "estimate-1", OccurredAt: now, ProviderID: "p", Operation: "generate",
		Source: SourceEstimate, Requests: 1, InputTokens: 100,
	}); err != nil { t.Fatal(err) }
	if err := ledger.Append(Record{
		ID: "actual-1", SupersedesID: "estimate-1", OccurredAt: now.Add(time.Second),
		ProviderID: "p", Operation: "generate", Source: SourceActual,
		Requests: 1, InputTokens: 80, OutputTokens: 20,
	}); err != nil { t.Fatal(err) }
	totals, err := ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.InputTokens != 80 || totals.OutputTokens != 20 || totals.Requests != 1 {
		t.Fatalf("estimate was double-counted: %#v", totals)
	}
}

func TestEvaluateBlocksWhenTokenBudgetExceeded(t *testing.T) {
	ledger := New()
	now := time.Now().UTC()
	if err := ledger.Append(Record{
		ID: "prior", OccurredAt: now, ProviderID: "p", Operation: "prior",
		Source: SourceActual, Requests: 1, InputTokens: 700,
	}); err != nil { t.Fatal(err) }
	policy := executionpolicy.Default()
	policy.MaxTokens = 1000
	decision, err := ledger.Evaluate(policy, time.Time{}, time.Time{}, Record{
		ID: "proposal", OccurredAt: now.Add(time.Second), ProviderID: "p",
		Operation: "next", Source: SourceEstimate, Requests: 1, InputTokens: 200,
	})
	if err != nil { t.Fatal(err) }
	if decision.Allowed { t.Fatal("expected token budget to block proposal") }
}

func TestEvaluateRequiresApprovalForUnknownCost(t *testing.T) {
	ledger := New()
	policy := executionpolicy.Default()
	decision, err := ledger.Evaluate(policy, time.Time{}, time.Time{}, Record{
		ID: "proposal", OccurredAt: time.Now().UTC(), ProviderID: "p",
		Operation: "image-generation", Source: SourceEstimate, Requests: 1,
	})
	if err != nil { t.Fatal(err) }
	if !decision.ApprovalRequired { t.Fatal("expected approval for unknown cost") }
	if decision.Allowed { t.Fatal("proposal must not be executable before approval") }
}

func TestEvaluateRejectsIncompatibleCostUnit(t *testing.T) {
	ledger := New()
	policy := executionpolicy.Default()
	policy.MaxEstimatedCost = &executionpolicy.CostLimit{Amount: 1, Unit: "USD"}
	_, err := ledger.Evaluate(policy, time.Time{}, time.Time{}, Record{
		ID: "proposal", OccurredAt: time.Now().UTC(), ProviderID: "p",
		Operation: "generate", Source: SourceEstimate, Requests: 1,
		Cost: &Cost{Amount: 0.1, Unit: "provider:credits"},
	})
	if !errors.Is(err, ErrIncompatibleCostUnit) { t.Fatalf("error = %v", err) }
}

func TestAppendRejectsDuplicateIDs(t *testing.T) {
	ledger := New()
	record := Record{
		ID: "same", OccurredAt: time.Now().UTC(), ProviderID: "p",
		Operation: "generate", Source: SourceActual,
	}
	if err := ledger.Append(record); err != nil { t.Fatal(err) }
	if err := ledger.Append(record); !errors.Is(err, ErrDuplicateID) {
		t.Fatalf("error = %v, want ErrDuplicateID", err)
	}
}


func TestPersistentLedgerSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.jsonl")
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	ledger, err := Open(path)
	if err != nil { t.Fatal(err) }
	if err := ledger.Append(Record{
		ID: "persisted", OccurredAt: now, ProviderID: "provider-a",
		Operation: "image-generation", Source: SourceActual,
		Requests: 1, Images: 2, Cost: &Cost{Amount: 0.04, Unit: "USD"},
	}); err != nil { t.Fatal(err) }
	if err := ledger.Close(); err != nil { t.Fatal(err) }

	reopened, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	totals, err := reopened.Snapshot(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 1 || totals.Images != 2 || totals.Costs["USD"] != 0.04 {
		t.Fatalf("unexpected persisted totals: %#v", totals)
	}
	if err := reopened.Append(Record{
		ID: "second", OccurredAt: now.Add(time.Second), ProviderID: "provider-a",
		Operation: "text-generation", Source: SourceActual,
	}); err != nil { t.Fatal(err) }
}

func TestPersistentLedgerRejectsCorruptHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "corrupt.jsonl")
	if err := os.WriteFile(path, []byte("{not-json}\\n"), 0o600); err != nil { t.Fatal(err) }
	if _, err := Open(path); err == nil {
		t.Fatal("expected malformed ledger history to fail closed")
	}
}


func TestPersistentLedgerCreatesMissingParentDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "agenthub", "usage.jsonl")
	ledger, err := Open(path)
	if err != nil { t.Fatal(err) }
	if err := ledger.Append(Record{
		ID: "first", OccurredAt: time.Now().UTC(), ProviderID: "provider",
		Operation: "model-test", Source: SourceEstimate, Requests: 1,
	}); err != nil { t.Fatal(err) }
	if err := ledger.Close(); err != nil { t.Fatal(err) }
}


func TestEvaluateManualModeIsBlocked(t *testing.T) {
	ledger := New()
	policy := executionpolicy.Default()
	policy.Mode = executionpolicy.ModeManual
	decision, err := ledger.Evaluate(policy, time.Time{}, time.Time{}, Record{
		ID: "proposal", OccurredAt: time.Now().UTC(), ProviderID: "p",
		Operation: "model-test", Source: SourceEstimate, Requests: 1,
	})
	if err != nil { t.Fatal(err) }
	if decision.Allowed || !decision.Blocked {
		t.Fatalf("manual-mode decision = %#v, want blocked and not allowed", decision)
	}
}

func TestReserveEstimateDoesNotAppendBeforeApproval(t *testing.T) {
	ledger := New()
	policy := executionpolicy.Default()
	proposed := Record{
		ID: "tool-estimate-1", OccurredAt: time.Now().UTC(), ProviderID: "tool:example",
		Operation: "tool:example", Source: SourceEstimate, Requests: 1,
	}
	decision, err := ledger.ReserveEstimate(policy, time.Time{}, time.Time{}, proposed, false)
	if err != nil { t.Fatal(err) }
	if decision.Allowed || !decision.ApprovalRequired {
		t.Fatalf("expected approval-required reservation: %#v", decision)
	}
	totals, err := ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 0 {
		t.Fatalf("unapproved reservation changed usage totals: %#v", totals)
	}
	decision, err = ledger.ReserveEstimate(policy, time.Time{}, time.Time{}, proposed, true)
	if err != nil { t.Fatal(err) }
	if !decision.Allowed { t.Fatalf("approved reservation was not accepted: %#v", decision) }
	totals, err = ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 1 { t.Fatalf("expected one reserved request, got %#v", totals) }
}

func TestConcurrentReservationsCannotExceedRequestBudget(t *testing.T) {
	ledger := New()
	policy := executionpolicy.Default()
	policy.RequireApprovalForUnknownCost = false
	policy.BudgetWindow = executionpolicy.WindowLifetime
	policy.MaxRequests = 1
	const callers = 24
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := 0
	now := time.Now().UTC()
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			decision, err := ledger.ReserveEstimate(policy, time.Time{}, time.Time{}, Record{
				ID: fmt.Sprintf("tool-estimate-%d", index), OccurredAt: now,
				ProviderID: "tool:example", Operation: "tool:example",
				Source: SourceEstimate, Requests: 1, Cost: &Cost{Amount: 0, Unit: "USD"},
			}, true)
			if err != nil { t.Errorf("reserve: %v", err); return }
			if decision.Allowed {
				mu.Lock()
				accepted++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if accepted != 1 { t.Fatalf("accepted %d concurrent reservations; want exactly 1", accepted) }
	totals, err := ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 1 { t.Fatalf("request budget was exceeded: %#v", totals) }
}
