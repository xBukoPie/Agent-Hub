package agentruntime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestProfileStorePersistsAndSortsProfiles(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "nested", "agents.json"))
	first, err := store.Save(AgentProfile{ID:"code-architect",Name:"Code Architect",SkillNames:[]string{"go-review"}})
	if err != nil { t.Fatal(err) }
	second, err := store.Save(AgentProfile{ID:"researcher",Name:"Researcher"})
	if err != nil { t.Fatal(err) }
	if first.CreatedAt.IsZero() || first.UpdatedAt.IsZero() { t.Fatal("timestamps were not assigned") }
	profiles, err := store.List()
	if err != nil { t.Fatal(err) }
	if len(profiles) != 2 || profiles[0].ID != first.ID || profiles[1].ID != second.ID {
		t.Fatalf("profiles were not sorted alphabetically by name: %#v", profiles)
	}
	reloaded, err := NewProfileStore(store.path).Get(first.ID)
	if err != nil { t.Fatal(err) }
	if reloaded.Name != first.Name || len(reloaded.SkillNames) != 1 || reloaded.SkillNames[0] != "go-review" {
		t.Fatalf("profile did not persist correctly: %#v", reloaded)
	}
}

func TestProfileStoreUpdatePreservesCreationTime(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	created, err := store.Save(AgentProfile{ID:"analyst",Name:"Analyst"})
	if err != nil { t.Fatal(err) }
	updated, err := store.Save(AgentProfile{ID:"analyst",Name:"Senior Analyst",Instructions:"Be evidence-led."})
	if err != nil { t.Fatal(err) }
	if !updated.CreatedAt.Equal(created.CreatedAt) { t.Fatal("update changed creation timestamp") }
	if updated.UpdatedAt.Before(created.UpdatedAt) { t.Fatal("update timestamp moved backwards") }
}

func TestProfileStoreRejectsInvalidAndDuplicateSkillAssignments(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	_, err := store.Save(AgentProfile{ID:"bad id",Name:"Invalid"})
	if !errors.Is(err, ErrInvalidAgentProfile) { t.Fatalf("expected invalid profile error, got %v", err) }
	_, err = store.Save(AgentProfile{ID:"analyst",Name:"Analyst",SkillNames:[]string{"research","research"}})
	if !errors.Is(err, ErrInvalidAgentProfile) { t.Fatalf("expected duplicate skill rejection, got %v", err) }
}

func TestProfileStoreDeleteIsScoped(t *testing.T) {
	store := NewProfileStore(filepath.Join(t.TempDir(), "agents.json"))
	_, err := store.Save(AgentProfile{ID:"first",Name:"First"})
	if err != nil { t.Fatal(err) }
	_, err = store.Save(AgentProfile{ID:"second",Name:"Second"})
	if err != nil { t.Fatal(err) }
	if err := store.Delete("first"); err != nil { t.Fatal(err) }
	profiles, err := store.List()
	if err != nil { t.Fatal(err) }
	if len(profiles) != 1 || profiles[0].ID != "second" { t.Fatalf("delete affected wrong profiles: %#v", profiles) }
	if err := store.Delete("missing"); !errors.Is(err, ErrAgentProfileNotFound) { t.Fatalf("expected not found, got %v", err) }
}

func TestProfileStoreFailsClosedOnMalformedDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":1,"profiles":[`), 0o600); err != nil { t.Fatal(err) }
	store := NewProfileStore(path)
	if _, err := store.List(); err == nil { t.Fatal("expected malformed document error") }
	if _, err := store.Save(AgentProfile{ID:"analyst",Name:"Analyst",CreatedAt:time.Now(),UpdatedAt:time.Now()}); err == nil {
		t.Fatal("save should not overwrite malformed profile history")
	}
}

func TestProfileServiceExposesCRUD(t *testing.T) {
	service := NewProfileService(NewProfileStore(filepath.Join(t.TempDir(), "agents.json")))
	if err := service.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	saved, err := service.SaveAgentProfile(AgentProfile{ID:"writer",Name:"Writer"})
	if err != nil { t.Fatal(err) }
	loaded, err := service.GetAgentProfile("writer")
	if err != nil || loaded.ID != saved.ID { t.Fatalf("get failed: %#v %v", loaded, err) }
	if err := service.DeleteAgentProfile("writer"); err != nil { t.Fatal(err) }
	if _, err := service.GetAgentProfile("writer"); !errors.Is(err, ErrAgentProfileNotFound) { t.Fatalf("expected deleted profile, got %v", err) }
}
