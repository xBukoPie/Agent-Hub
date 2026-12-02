package builtintools

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/toolregistry"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func TestEvaluateArithmeticExpressions(t *testing.T) {
	tests := []struct {
		expression string
		want       float64
	}{
		{"2 + 3 * 4", 14},
		{"(2 + 3) * 4", 20},
		{"-8 / 2 + +3", -1},
		{"7 / 2", 3.5},
		{"((1.5 + 2.5) * 3) - 4", 8},
		{"  12.  / .5 ", 24},
	}
	for _, test := range tests {
		t.Run(test.expression, func(t *testing.T) {
			got, err := evaluate(context.Background(), test.expression)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got-test.want) > 1e-12 {
				t.Fatalf("evaluate(%q) = %v, want %v", test.expression, got, test.want)
			}
		})
	}
}

func TestEvaluateRejectsInvalidExpressions(t *testing.T) {
	tests := []string{
		"",
		"1 / 0",
		"1 +",
		"(1 + 2",
		"1 + 2)",
		"1 ** 2",
		"1; os.execute()",
		"NaN",
		"1e999",
		strings.Repeat("1", maxExpressionLength+1),
		strings.Repeat("(", 65) + "1" + strings.Repeat(")", 65),
	}
	for _, expression := range tests {
		t.Run(expression, func(t *testing.T) {
			if _, err := evaluate(context.Background(), expression); err == nil {
				t.Fatalf("evaluate(%q) unexpectedly succeeded", expression)
			}
		})
	}
}

func TestEvaluateHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := evaluate(ctx, "1 + 2"); err == nil {
		t.Fatal("expected cancelled evaluation to fail")
	}
}

func TestRegisterExposesOnlyBoundedReadOnlyCalculator(t *testing.T) {
	registry := toolregistry.NewRegistry()
	if err := Register(registry); err != nil {
		t.Fatal(err)
	}
	definitions := registry.Definitions()
	if len(definitions) != 1 {
		t.Fatalf("registered %d tools, want 1", len(definitions))
	}
	definition := definitions[0]
	if definition.ID != "utility.calculator" || definition.Risk != toolregistry.RiskReadOnly {
		t.Fatalf("unexpected tool definition: %#v", definition)
	}
	if definition.ExternalService || definition.ExternalData || definition.RequiresApproval {
		t.Fatalf("local calculator must not declare external access or forced approval: %#v", definition)
	}
	if definition.TimeoutMillis != 1000 || definition.EstimatedCost == nil ||
		definition.EstimatedCost.Amount != 0 || definition.EstimatedCost.Unit != "USD" {
		t.Fatalf("unexpected calculator limits: %#v", definition)
	}
	if err := Register(registry); err == nil {
		t.Fatal("duplicate registration should fail")
	}
}

func TestCalculatorRunsThroughPermissionAndUsageGuards(t *testing.T) {
	registry := toolregistry.NewRegistry()
	if err := Register(registry); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	permissions, err := toolregistry.OpenPermissionStore(filepath.Join(dir, "permissions.json"))
	if err != nil {
		t.Fatal(err)
	}
	audit, err := toolregistry.OpenAuditStore(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	ledger := usageledger.New()
	service := toolregistry.NewService(registry, permissions, ledger, audit, executionpolicy.Default)
	t.Cleanup(func() { _ = service.ServiceShutdown() })

	blocked, err := service.StartToolCall("agent-a", "utility.calculator", `{"expression":"6 * 7"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Status != "blocked" {
		t.Fatalf("calculator must be denied before an explicit agent grant: %#v", blocked)
	}
	if err := service.SetAgentToolPermission("agent-a", "utility.calculator", true); err != nil {
		t.Fatal(err)
	}
	started, err := service.StartToolCall("agent-a", "utility.calculator", `{"expression":"6 * 7"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if started.Status != "running" {
		t.Fatalf("expected calculator execution to start: %#v", started)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		result, getErr := service.GetToolExecution(started.ExecutionID)
		if getErr != nil {
			t.Fatal(getErr)
		}
		if result.Status != "running" {
			if result.Status != "completed" {
				t.Fatalf("calculator execution failed: %#v", result)
			}
			var output calculatorOutput
			if err := json.Unmarshal(result.Output, &output); err != nil {
				t.Fatal(err)
			}
			if output.Result != 42 {
				t.Fatalf("calculator result = %v, want 42", output.Result)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("calculator execution did not complete before timeout")
}
