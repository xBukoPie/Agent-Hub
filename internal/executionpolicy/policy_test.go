package executionpolicy

import "testing"

func TestResolveUsesStrictestModeAndLimits(t *testing.T) {
	global := Default()
	global.MaxTokens = 10000
	global.MaxRequests = 20
	project := Default()
	project.Mode = ModeApproval
	project.MaxTokens = 4000
	task := Default()
	task.MaxRequests = 2

	got, err := Resolve(global, &project, &task)
	if err != nil { t.Fatal(err) }
	if got.Mode != ModeApproval { t.Fatalf("mode = %q, want approval", got.Mode) }
	if got.MaxTokens != 4000 { t.Fatalf("max tokens = %d, want 4000", got.MaxTokens) }
	if got.MaxRequests != 2 { t.Fatalf("max requests = %d, want 2", got.MaxRequests) }
}

func TestResolveCannotRelaxGlobalRestrictions(t *testing.T) {
	global := Default()
	global.Mode = ModeApproval
	global.AllowExternalProviders = false
	global.RequireApprovalForUnknownCost = true

	project := Default()
	project.Mode = ModeAutomatic
	project.AllowExternalProviders = true
	project.RequireApprovalForUnknownCost = false

	got, err := Resolve(global, &project, nil)
	if err != nil { t.Fatal(err) }
	if got.Mode != ModeApproval { t.Fatalf("mode = %q, want approval", got.Mode) }
	if got.AllowExternalProviders { t.Fatal("project must not relax global external-provider restriction") }
	if !got.RequireApprovalForUnknownCost { t.Fatal("project must not disable global unknown-cost approval") }
}

func TestResolveRejectsInvalidPolicy(t *testing.T) {
	global := Default()
	project := Default()
	project.MaxTokens = -1
	if _, err := Resolve(global, &project, nil); err == nil {
		t.Fatal("expected invalid policy to be rejected")
	}
}
