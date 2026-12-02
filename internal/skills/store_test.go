package skills

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestStoreRegistryRoundTrip(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "skills"))
	skill := testSkill("research", ScopeGlobal, "")
	skill.Root = filepath.Join(t.TempDir(), "global", "research")
	skill.Source = "local"
	skill.InstalledAt = time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

	if err := store.SaveRegistry(Registry{Skills: []InstalledSkill{skill}}); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != RegistrySchemaVersion || len(got.Skills) != 1 {
		t.Fatalf("unexpected registry: %#v", got)
	}
	if got.Skills[0].Metadata.Name != "research" || got.Skills[0].Root != skill.Root || !got.Skills[0].InstalledAt.Equal(skill.InstalledAt) {
		t.Fatalf("registry did not round-trip: %#v", got.Skills[0])
	}
}

func TestStoreMissingDocumentsReturnEmptyDefaults(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "skills"))
	registry, err := store.LoadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if registry.SchemaVersion != RegistrySchemaVersion || len(registry.Skills) != 0 {
		t.Fatalf("unexpected empty registry: %#v", registry)
	}
	assignments, err := store.LoadAssignments()
	if err != nil {
		t.Fatal(err)
	}
	if len(assignments) != 0 {
		t.Fatalf("expected no assignments, got %#v", assignments)
	}
}

func TestStoreAssignmentsRoundTripAndUpdatePreservesOtherAgents(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "skills"))
	initial := []AgentAssignments{
		{AgentID: "agent-a", GlobalEnabled: map[string]bool{"research": false}},
		{AgentID: "agent-b", LocalEnabled: map[string]bool{"game-dev": true}},
	}
	if err := store.SaveAssignments(initial); err != nil {
		t.Fatal(err)
	}
	updated, err := store.UpdateAssignments("agent-a", func(value *AgentAssignments) error {
		value.LocalEnabled = map[string]bool{"writing": false}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.AgentID != "agent-a" || updated.GlobalEnabled["research"] || updated.LocalEnabled["writing"] {
		t.Fatalf("unexpected updated assignment: %#v", updated)
	}
	got, err := store.LoadAssignments()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].AgentID != "agent-a" || got[1].AgentID != "agent-b" {
		t.Fatalf("other agent assignments were not preserved: %#v", got)
	}
	if !got[1].LocalEnabled["game-dev"] {
		t.Fatalf("agent-b local skill setting was lost: %#v", got[1])
	}
}

func TestStoreConcurrentAssignmentUpdatesAreSerialized(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "skills"))
	const count = 12
	var wait sync.WaitGroup
	errorsSeen := make(chan error, count)
	for i := 0; i < count; i++ {
		agentID := "agent-" + string(rune('a'+i))
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, err := store.UpdateAssignments(agentID, func(value *AgentAssignments) error {
				value.GlobalEnabled = map[string]bool{"research": false}
				return nil
			})
			if err != nil {
				errorsSeen <- err
			}
		}()
	}
	wait.Wait()
	close(errorsSeen)
	for err := range errorsSeen {
		t.Error(err)
	}
	got, err := store.LoadAssignments()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != count {
		t.Fatalf("concurrent updates retained %d agents, want %d: %#v", len(got), count, got)
	}
}

func TestStoreRejectsMalformedAndFutureDocuments(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	if err := os.WriteFile(store.RegistryPath(), []byte(`{"schemaVersion":99,"skills":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadRegistry(); !errors.Is(err, ErrInvalidRegistry) {
		t.Fatalf("expected unsupported registry version error, got %v", err)
	}
	if err := os.WriteFile(store.RegistryPath(), []byte(`{"skills":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadRegistry(); !errors.Is(err, ErrInvalidRegistry) {
		t.Fatalf("expected missing registry schema version error, got %v", err)
	}
	if err := os.WriteFile(store.AssignmentsPath(), []byte(`{"schemaVersion":1,"assignments":[],"unexpected":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadAssignments(); err == nil {
		t.Fatal("expected unknown assignments field to be rejected")
	}
	if err := os.WriteFile(store.AssignmentsPath(), []byte(`{"assignments":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadAssignments(); !errors.Is(err, ErrInvalidAssignments) {
		t.Fatalf("expected missing assignments schema version error, got %v", err)
	}
}

func TestStoreRejectsDuplicateRegistryEntriesAndInvalidAssignments(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "skills"))
	skill := testSkill("research", ScopeGlobal, "")
	skill.Root = filepath.Join(t.TempDir(), "research")
	if err := store.SaveRegistry(Registry{Skills: []InstalledSkill{skill, skill}}); !errors.Is(err, ErrInvalidRegistry) {
		t.Fatalf("expected duplicate registry entry error, got %v", err)
	}
	if err := store.SaveAssignments([]AgentAssignments{
		{AgentID: "agent-a"},
		{AgentID: "agent-a"},
	}); !errors.Is(err, ErrInvalidAssignments) {
		t.Fatalf("expected duplicate agent assignment error, got %v", err)
	}
}

func TestStoreWriteFailureDoesNotCreateRegistry(t *testing.T) {
	root := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(root, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStore(root)
	skill := testSkill("research", ScopeGlobal, "")
	skill.Root = filepath.Join(t.TempDir(), "research")
	if err := store.SaveRegistry(Registry{Skills: []InstalledSkill{skill}}); err == nil {
		t.Fatal("expected write failure when skill data root is a file")
	}
}
