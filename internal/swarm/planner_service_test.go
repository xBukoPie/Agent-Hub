package swarm

import (
	"context"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/agentruntime"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

type plannerProfileRepository map[string]agentruntime.AgentProfile

func (p plannerProfileRepository) Get(id string) (agentruntime.AgentProfile, error) {
	profile, ok := p[id]
	if !ok {
		return agentruntime.AgentProfile{}, agentruntime.ErrAgentProfileNotFound
	}
	return profile, nil
}

func TestGenerateSwarmPlanUsesSelectedCoordinatorAndReturnsValidatedDraft(t *testing.T) {
	profiles := plannerProfileRepository{
		"coordinator": {ID: "coordinator", Name: "Coordinator", ProviderID: "provider-a", ModelID: "model-a"},
		"writer": {ID: "writer", Name: "Writer", Description: "Writes concise reports"},
	}
	called := false
	service := &Service{
		profiles: profiles,
		planGenerator: func(_ context.Context, providerID, modelID string, messages []modelgateway.Message, consent bool) PlanGenerationResult {
			called = true
			if providerID != "provider-a" || modelID != "model-a" {
				t.Fatalf("unexpected coordinator route: %s/%s", providerID, modelID)
			}
			if consent {
				t.Fatal("expected the initial planning request to require no pre-approved consent")
			}
			if len(messages) != 2 || !strings.Contains(messages[1].Content, "Build a report") {
				t.Fatalf("unexpected planning messages: %#v", messages)
			}
			return PlanGenerationResult{
				Status: "generated",
				Text: `{"name":"Report team","description":"Prepare a report","tasks":[{"id":"research","title":"Research","agentId":"writer","prompt":"Collect relevant information.","dependsOn":[]}]}`,
			}
		},
	}

	result, err := service.GenerateSwarmPlan("Build a report", []string{"coordinator", "writer"}, "coordinator", false)
	if err != nil {
		t.Fatalf("GenerateSwarmPlan returned error: %v", err)
	}
	if !called || result.Status != "generated" || result.Plan == nil {
		t.Fatalf("expected a generated plan, got called=%v result=%#v", called, result)
	}
	if result.Plan.Tasks[0].AgentID != "writer" {
		t.Fatalf("unexpected task assignment: %#v", result.Plan.Tasks[0])
	}
}

func TestGenerateSwarmPlanRequiresCoordinatorInSelectedTeam(t *testing.T) {
	service := &Service{
		profiles: plannerProfileRepository{
			"member": {ID: "member", Name: "Member", ProviderID: "provider", ModelID: "model"},
		},
		planGenerator: func(context.Context, string, string, []modelgateway.Message, bool) PlanGenerationResult {
			t.Fatal("planner must not be called when the coordinator is not selected")
			return PlanGenerationResult{}
		},
	}
	if _, err := service.GenerateSwarmPlan("Do work", []string{"member"}, "other", false); err == nil {
		t.Fatal("expected coordinator membership validation to fail")
	}
}

func TestGenerateSwarmPlanRequiresConfiguredCoordinatorModel(t *testing.T) {
	service := &Service{
		profiles: plannerProfileRepository{
			"member": {ID: "member", Name: "Member"},
		},
		planGenerator: func(context.Context, string, string, []modelgateway.Message, bool) PlanGenerationResult {
			t.Fatal("planner must not be called without a configured coordinator model")
			return PlanGenerationResult{}
		},
	}
	if _, err := service.GenerateSwarmPlan("Do work", []string{"member"}, "member", false); err == nil {
		t.Fatal("expected a configured provider/model requirement")
	}
}

func TestGenerateSwarmPlanPropagatesProviderApprovalWithoutPlan(t *testing.T) {
	service := &Service{
		profiles: plannerProfileRepository{
			"coordinator": {ID: "coordinator", Name: "Coordinator", ProviderID: "provider", ModelID: "model"},
		},
		planGenerator: func(_ context.Context, _, _ string, _ []modelgateway.Message, consent bool) PlanGenerationResult {
			if consent {
				t.Fatal("initial call must not imply user consent")
			}
			return PlanGenerationResult{Status: "approval_required", Message: "Explicit provider approval is required."}
		},
	}
	result, err := service.GenerateSwarmPlan("Do work", []string{"coordinator"}, "coordinator", false)
	if err != nil {
		t.Fatalf("GenerateSwarmPlan returned error: %v", err)
	}
	if result.Status != "approval_required" || result.Plan != nil {
		t.Fatalf("expected an approval pause with no generated plan, got %#v", result)
	}
}
