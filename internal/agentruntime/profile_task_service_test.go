package agentruntime

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerservice"
)

func TestProfileTaskServiceUsesSavedProfileConfiguration(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	_, err := store.Save(AgentProfile{
		ID: "researcher", Name: "Research Agent",
		Instructions: "Be evidence-led.", ProviderID: "saved-provider",
		ModelID: "saved-model", SkillNames: []string{"research"},
	})
	if err != nil { t.Fatal(err) }

	skillSource := &fakeSkills{}
	providerCalled := false
	runtime := New(skillSource, func(_ context.Context, providerID, modelID string, messages []modelgateway.Message, _ bool, _ func(string)) providerservice.ChatGenerationResult {
		providerCalled = true
		if providerID != "saved-provider" || modelID != "saved-model" {
			t.Fatalf("saved provider/model not applied: %s/%s", providerID, modelID)
		}
		if !strings.Contains(messages[1].Content, "Be evidence-led.") {
			t.Fatal("saved agent instructions were not included")
		}
		return providerservice.ChatGenerationResult{Status: "generated", Text: "result"}
	}, nil)
	service := NewProfileTaskService(store, runtime)

	result, err := service.RunProfileTask(ProfileTaskInput{
		TaskID: "profile-task-1", AgentID: "researcher", Task: "Compare options.",
	})
	if err != nil { t.Fatal(err) }
	if !providerCalled || result.Status != "generated" || result.AgentName != "Research Agent" {
		t.Fatalf("unexpected profile task result: %#v", result)
	}
	if skillSource.calls != 1 { t.Fatalf("expected saved skill assignments to be prepared, got %d calls", skillSource.calls) }
}

func TestProfileTaskServiceAllowsProviderAndModelOverrides(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	_, err := store.Save(AgentProfile{ID: "writer", Name: "Writer", ProviderID: "default-provider", ModelID: "default-model"})
	if err != nil { t.Fatal(err) }

	runtime := New(&fakeSkills{}, func(_ context.Context, providerID, modelID string, _ []modelgateway.Message, _ bool, _ func(string)) providerservice.ChatGenerationResult {
		if providerID != "override-provider" || modelID != "override-model" {
			t.Fatalf("explicit overrides ignored: %s/%s", providerID, modelID)
		}
		return providerservice.ChatGenerationResult{Status: "generated", Text: "ok"}
	}, nil)
	service := NewProfileTaskService(store, runtime)
	_, err = service.RunProfileTask(ProfileTaskInput{
		TaskID: "override-task", AgentID: "writer", Task: "Write a summary.",
		ProviderID: "override-provider", ModelID: "override-model",
	})
	if err != nil { t.Fatal(err) }
}

func TestProfileTaskServiceRequiresResolvedModelAndExistingProfile(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	_, err := store.Save(AgentProfile{ID: "unconfigured", Name: "Unconfigured"})
	if err != nil { t.Fatal(err) }
	runtime := New(&fakeSkills{}, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		t.Fatal("provider must not be called")
		return providerservice.ChatGenerationResult{}
	}, nil)
	service := NewProfileTaskService(store, runtime)

	_, err = service.RunProfileTask(ProfileTaskInput{TaskID: "missing-model", AgentID: "unconfigured", Task: "Do work."})
	if !errors.Is(err, ErrProfileModelRequired) { t.Fatalf("expected model configuration error, got %v", err) }
	_, err = service.RunProfileTask(ProfileTaskInput{TaskID: "missing-agent", AgentID: "missing", Task: "Do work.", ProviderID: "p", ModelID: "m"})
	if !errors.Is(err, ErrAgentProfileNotFound) { t.Fatalf("expected missing profile error, got %v", err) }
}

type recordingSkillPreparer struct { names []string }\n\nfunc (r *recordingSkillPreparer) PrepareAgentSkillContext(agentID string, names []string) (skillservice.AgentSkillContext, error) {\n\tr.names = append([]string(nil), names...)\n\treturn skillservice.AgentSkillContext{AgentID: agentID, Skills: []skillservice.AgentSkillContextItem{}}, nil\n}\n\nfunc TestProfileTaskServiceUsesOnlySavedSkillAssignments(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	_, err := store.Save(AgentProfile{ID: "minimal", Name: "Minimal", ProviderID: "p", ModelID: "m"})
	if err != nil { t.Fatal(err) }
	skillSource := &fakeSkills{}
	runtime := New(skillSource, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		return providerservice.ChatGenerationResult{Status: "generated", Text: "ok"}
	}, nil)
	service := NewProfileTaskService(store, runtime)
	_, err = service.RunProfileTask(ProfileTaskInput{TaskID: "no-skills", AgentID: "minimal", Task: "Do work."})
	if err != nil { t.Fatal(err) }
	if skillSource.calls != 1 || len(skillSource.context.Skills) != 0 {
		t.Fatal("caller must not be able to inject skills outside the saved profile")
	}
}
