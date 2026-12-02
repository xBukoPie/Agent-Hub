package agentruntime

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerservice"
	"github.com/xBukoPie/Agent-Hub/internal/skillservice"
)

type recordingSkillPreparer struct {
	names []string
}

func (r *recordingSkillPreparer) PrepareAgentSkillContext(agentID string, names []string) (skillservice.AgentSkillContext, error) {
	r.names = append([]string(nil), names...)
	return skillservice.AgentSkillContext{AgentID: agentID, Skills: []skillservice.AgentSkillContextItem{}}, nil
}

func newProfileTaskTestService(t *testing.T, profiles *ProfileStore, runtime *Service) (*ProfileTaskService, *TaskHistoryStore) {
	t.Helper()
	history, err := OpenTaskHistoryStore(filepath.Join(t.TempDir(), "agent-tasks.db"))
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { _ = history.Close() })
	return NewProfileTaskService(profiles, runtime, history), history
}

func TestProfileTaskServiceUsesSavedProfileConfiguration(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	_, err := store.Save(AgentProfile{
		ID: "researcher", Name: "Research Agent",
		Instructions: "Be evidence-led.", ProviderID: "saved-provider",
		ModelID: "saved-model", SkillNames: []string{"research"},
	})
	if err != nil {
		t.Fatal(err)
	}

	skillSource := &recordingSkillPreparer{}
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
	service, history := newProfileTaskTestService(t, store, runtime)

	result, err := service.RunProfileTask(ProfileTaskInput{
		TaskID: "profile-task-1", AgentID: "researcher", Task: "Compare options.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !providerCalled || result.Status != "generated" || result.AgentName != "Research Agent" {
		t.Fatalf("unexpected profile task result: %#v", result)
	}
	if len(skillSource.names) != 1 || skillSource.names[0] != "research" {
		t.Fatalf("saved skill assignments were not used: %#v", skillSource.names)
	}
	saved, err := history.Get("profile-task-1")
	if err != nil { t.Fatal(err) }
	if saved.Status != "completed" || saved.Output != "result" {
		t.Fatalf("profile task was not saved in history: %#v", saved)
	}
}

func TestProfileTaskServiceAllowsProviderAndModelOverrides(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	_, err := store.Save(AgentProfile{ID: "writer", Name: "Writer", ProviderID: "default-provider", ModelID: "default-model"})
	if err != nil {
		t.Fatal(err)
	}

	runtime := New(&fakeSkills{}, func(_ context.Context, providerID, modelID string, _ []modelgateway.Message, _ bool, _ func(string)) providerservice.ChatGenerationResult {
		if providerID != "override-provider" || modelID != "override-model" {
			t.Fatalf("explicit overrides ignored: %s/%s", providerID, modelID)
		}
		return providerservice.ChatGenerationResult{Status: "generated", Text: "ok"}
	}, nil)
	service, history := newProfileTaskTestService(t, store, runtime)
	_ = history
	_, err = service.RunProfileTask(ProfileTaskInput{
		TaskID: "override-task", AgentID: "writer", Task: "Write a summary.",
		ProviderID: "override-provider", ModelID: "override-model",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestProfileTaskServiceRequiresResolvedModelAndExistingProfile(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	_, err := store.Save(AgentProfile{ID: "unconfigured", Name: "Unconfigured"})
	if err != nil {
		t.Fatal(err)
	}
	runtime := New(&fakeSkills{}, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		t.Fatal("provider must not be called")
		return providerservice.ChatGenerationResult{}
	}, nil)
	service, history := newProfileTaskTestService(t, store, runtime)
	_ = history

	_, err = service.RunProfileTask(ProfileTaskInput{TaskID: "missing-model", AgentID: "unconfigured", Task: "Do work."})
	if !errors.Is(err, ErrProfileModelRequired) {
		t.Fatalf("expected model configuration error, got %v", err)
	}
	_, err = service.RunProfileTask(ProfileTaskInput{TaskID: "missing-agent", AgentID: "missing", Task: "Do work.", ProviderID: "p", ModelID: "m"})
	if !errors.Is(err, ErrAgentProfileNotFound) {
		t.Fatalf("expected missing profile error, got %v", err)
	}
}

func TestProfileTaskServiceUsesOnlySavedSkillAssignments(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	_, err := store.Save(AgentProfile{ID: "minimal", Name: "Minimal", ProviderID: "p", ModelID: "m"})
	if err != nil {
		t.Fatal(err)
	}
	skillSource := &recordingSkillPreparer{}
	runtime := New(skillSource, func(context.Context, string, string, []modelgateway.Message, bool, func(string)) providerservice.ChatGenerationResult {
		return providerservice.ChatGenerationResult{Status: "generated", Text: "ok"}
	}, nil)
	service, history := newProfileTaskTestService(t, store, runtime)
	_ = history
	_, err = service.RunProfileTask(ProfileTaskInput{TaskID: "no-skills", AgentID: "minimal", Task: "Do work."})
	if err != nil {
		t.Fatal(err)
	}
	if len(skillSource.names) != 0 {
		t.Fatalf("expected no skills from the empty saved assignment, got %#v", skillSource.names)
	}
}
