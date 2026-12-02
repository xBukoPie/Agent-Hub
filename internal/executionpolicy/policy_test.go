package executionpolicy

import (
	"errors"
	"testing"
)

func boolPtr(value bool) *bool { return &value }
func modePtr(value Mode) *Mode { return &value }
func intPtr(value int) *int { return &value }

func TestResolveUsesStrictestModeAndLimits(t *testing.T) {
	global := Default()
	global.MaxTokens = 10000
	global.MaxRequests = 20
	project := &PolicyOverride{
		Mode: modePtr(ModeApproval),
		MaxTokens: intPtr(4000),
	}
	task := &PolicyOverride{MaxRequests: intPtr(2)}

	got, err := Resolve(global, project, task)
	if err != nil { t.Fatal(err) }
	if got.Mode != ModeApproval { t.Fatalf("mode = %q, want approval", got.Mode) }
	if got.MaxTokens != 4000 { t.Fatalf("max tokens = %d, want 4000", got.MaxTokens) }
	if got.MaxRequests != 2 { t.Fatalf("max requests = %d, want 2", got.MaxRequests) }
}

func TestResolveIgnoresOmittedBooleanOverrides(t *testing.T) {
	global := Default()
	got, err := Resolve(global, &PolicyOverride{}, nil)
	if err != nil { t.Fatal(err) }
	if !got.AllowExternalProviders { t.Fatal("omitted override unexpectedly disabled external providers") }
	if !got.RequireApprovalForExternalData { t.Fatal("omitted override unexpectedly disabled external-data approval") }
}

func TestResolveCannotRelaxGlobalRestrictions(t *testing.T) {
	global := Default()
	global.Mode = ModeApproval
	global.AllowExternalProviders = false
	global.RequireApprovalForUnknownCost = true
	project := &PolicyOverride{
		Mode: modePtr(ModeAutomatic),
		AllowExternalProviders: boolPtr(true),
		RequireApprovalForUnknownCost: boolPtr(false),
	}

	got, err := Resolve(global, project, nil)
	if err != nil { t.Fatal(err) }
	if got.Mode != ModeApproval { t.Fatalf("mode = %q, want approval", got.Mode) }
	if got.AllowExternalProviders { t.Fatal("project must not relax global external-provider restriction") }
	if !got.RequireApprovalForUnknownCost { t.Fatal("project must not disable global unknown-cost approval") }
}

func TestResolveUsesSmallestSameUnitCostLimit(t *testing.T) {
	global := Default()
	global.MaxEstimatedCost = &CostLimit{Amount: 5, Unit: "USD"}
	project := &PolicyOverride{MaxEstimatedCost: &CostLimit{Amount: 2, Unit: "USD"}}
	got, err := Resolve(global, project, nil)
	if err != nil { t.Fatal(err) }
	if got.MaxEstimatedCost == nil || got.MaxEstimatedCost.Amount != 2 {
		t.Fatalf("cost limit = %#v, want 2 USD", got.MaxEstimatedCost)
	}
}

func TestResolveRejectsIncompatibleCostUnits(t *testing.T) {
	global := Default()
	global.MaxEstimatedCost = &CostLimit{Amount: 5, Unit: "USD"}
	project := &PolicyOverride{MaxEstimatedCost: &CostLimit{Amount: 100, Unit: "provider:credits"}}
	if _, err := Resolve(global, project, nil); !errors.Is(err, ErrIncompatibleCostUnit) {
		t.Fatalf("error = %v, want ErrIncompatibleCostUnit", err)
	}
}

func TestResolveRejectsZeroRequestOverride(t *testing.T) {
	global := Default()
	project := &PolicyOverride{MaxRequests: intPtr(0)}
	if _, err := Resolve(global, project, nil); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("error = %v, want ErrInvalidPolicy", err)
	}
}

func TestResolveRejectsInvalidPolicy(t *testing.T) {
	global := Default()
	project := &PolicyOverride{MaxTokens: intPtr(-1)}
	if _, err := Resolve(global, project, nil); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("error = %v, want ErrInvalidPolicy", err)
	}
}


func TestValidateRejectsUnknownBudgetWindow(t *testing.T) {
	policy := Default()
	policy.BudgetWindow = "weekly"
	if err := policy.Validate(); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("Validate() error = %v, want ErrInvalidPolicy", err)
	}
}
