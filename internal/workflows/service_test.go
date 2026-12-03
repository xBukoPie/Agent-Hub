package workflows

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/agentruntime"
)

type profileRepo map[string]agentruntime.AgentProfile

func (p profileRepo) Get(id string) (agentruntime.AgentProfile, error) {
	profile, ok := p[id]
	if !ok { return agentruntime.AgentProfile{}, errors.New("profile not found") }
	return profile, nil
}

func TestServiceSaveRequiresExistingProfiles(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "workflows.json"))
	if err != nil { t.Fatal(err) }
	service := NewService(store, profileRepo{
		"researcher": {ID: "researcher", Name: "Researcher"},
		"writer": {ID: "writer", Name: "Writer"},
	})
	if _, err := service.SaveWorkflow(validDefinition()); err != nil {
		t.Fatalf("SaveWorkflow rejected existing profiles: %v", err)
	}
	definition := validDefinition()
	definition.Steps[1].AgentID = "deleted-agent"
	if _, err := service.SaveWorkflow(definition); !errors.Is(err, ErrInvalidWorkflow) {
		t.Fatalf("expected invalid workflow for missing profile, got %v", err)
	}
}

func TestServiceListAndDelete(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "workflows.json"))
	if err != nil { t.Fatal(err) }
	service := NewService(store, profileRepo{"researcher": {ID: "researcher"}, "writer": {ID: "writer"}})
	if _, err := service.SaveWorkflow(validDefinition()); err != nil { t.Fatal(err) }
	items, err := service.ListWorkflows()
	if err != nil || len(items) != 1 { t.Fatalf("ListWorkflows() = %d, %v", len(items), err) }
	if err := service.DeleteWorkflow("daily-review"); err != nil { t.Fatal(err) }
	if _, err := service.GetWorkflow("daily-review"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected deleted workflow, got %v", err)
	}
}
