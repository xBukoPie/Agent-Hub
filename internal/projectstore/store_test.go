package projectstore

import (
	"errors"
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "projects.db"))
	if err != nil { t.Fatal(err) }
	t.Cleanup(func(){ _ = store.Close() })
	return store
}

func TestProjectLifecycleAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	if err != nil { t.Fatal(err) }
	project, err := store.Create("  Agent Hub  ", "  Application workspace  ")
	if err != nil { t.Fatal(err) }
	if project.Name != "Agent Hub" || project.Description != "Application workspace" { t.Fatalf("unexpected project: %#v", project) }
	if _, err := store.Update(project.ID, "Agent Hub v2", "Updated"); err != nil { t.Fatal(err) }
	if _, err := store.Archive(project.ID); err != nil { t.Fatal(err) }
	active, err := store.List(false)
	if err != nil { t.Fatal(err) }
	if len(active) != 0 { t.Fatalf("archived project appeared in active list: %#v", active) }
	all, err := store.List(true)
	if err != nil { t.Fatal(err) }
	if len(all) != 1 || all[0].ArchivedAt == nil { t.Fatalf("archived project missing from complete list: %#v", all) }
	if err := store.Close(); err != nil { t.Fatal(err) }

	reopened, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	restored, err := reopened.Restore(project.ID)
	if err != nil { t.Fatal(err) }
	if restored.ArchivedAt != nil || restored.Name != "Agent Hub v2" { t.Fatalf("restore lost project data: %#v", restored) }
}

func TestProjectValidationAndDeleteRequiresArchive(t *testing.T) {
	store := openTestStore(t)
	if _, err := store.Create(" ", ""); err == nil { t.Fatal("expected empty name to fail") }
	if _, err := store.Create("valid", string(make([]byte, 2001))); err == nil { t.Fatal("expected oversized description to fail") }
	project, err := store.Create("valid", "")
	if err != nil { t.Fatal(err) }
	if err := store.Delete(project.ID); !errors.Is(err, ErrMustBeArchived) { t.Fatalf("expected archive guard, got %v", err) }
	if _, err := store.Archive(project.ID); err != nil { t.Fatal(err) }
	if err := store.RemoveConversation(project.ID, "conversation-1"); err == nil { t.Fatal("expected archived project associations to be immutable") }
	if err := store.Delete(project.ID); err != nil { t.Fatal(err) }
	if _, err := store.Get(project.ID); !errors.Is(err, ErrNotFound) { t.Fatalf("expected not found after delete, got %v", err) }
}

func TestProjectAssociationsPersistAndCascadeOnlyTheirRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	if err != nil { t.Fatal(err) }
	project, err := store.Create("Research", "")
	if err != nil { t.Fatal(err) }
	if err := store.AddConversation(project.ID, "conversation-1"); err != nil { t.Fatal(err) }
	if err := store.AddMediaAsset(project.ID, "asset-1"); err != nil { t.Fatal(err) }
	if err := store.AddConversation(project.ID, "conversation-1"); err != nil { t.Fatal(err) }
	associations, err := store.Associations(project.ID)
	if err != nil { t.Fatal(err) }
	if len(associations.ConversationIDs) != 1 || len(associations.MediaAssetIDs) != 1 { t.Fatalf("unexpected associations: %#v", associations) }
	if _, err := store.Archive(project.ID); err != nil { t.Fatal(err) }
	if err := store.Delete(project.ID); err != nil { t.Fatal(err) }
	if err := store.Close(); err != nil { t.Fatal(err) }
	reopened, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	if _, err := reopened.Associations(project.ID); !errors.Is(err, ErrNotFound) { t.Fatalf("expected association owner to be deleted, got %v", err) }
}

func TestConversationProjectContextPersistsSwitchesAndClearsOnArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	store, err := Open(path)
	if err != nil { t.Fatal(err) }
	first, err := store.Create("First Project", "")
	if err != nil { t.Fatal(err) }
	second, err := store.Create("Second Project", "")
	if err != nil { t.Fatal(err) }

	if err := store.SetConversationProjectContext(first.ID, "conversation-1"); err != nil { t.Fatal(err) }
	if err := store.SetConversationProjectContext(second.ID, "conversation-1"); err != nil { t.Fatal(err) }
	selected, err := store.ConversationProjectContext("conversation-1")
	if err != nil { t.Fatal(err) }
	if selected != second.ID { t.Fatalf("context = %q, want %q", selected, second.ID) }

	associations, err := store.Associations(first.ID)
	if err != nil { t.Fatal(err) }
	if len(associations.ConversationIDs) != 1 || associations.ConversationIDs[0] != "conversation-1" {
		t.Fatalf("switching context removed the previous Project association: %#v", associations)
	}

	if _, err := store.Archive(second.ID); err != nil { t.Fatal(err) }
	selected, err = store.ConversationProjectContext("conversation-1")
	if err != nil { t.Fatal(err) }
	if selected != "" { t.Fatalf("archived Project remained active Chat context: %q", selected) }
	associations, err = store.Associations(second.ID)
	if err != nil { t.Fatal(err) }
	if len(associations.ConversationIDs) != 1 { t.Fatalf("archiving removed the Project's conversation reference: %#v", associations) }

	if err := store.SetConversationProjectContext("", "conversation-1"); err != nil { t.Fatal(err) }
	if err := store.Close(); err != nil { t.Fatal(err) }
	reopened, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	selected, err = reopened.ConversationProjectContext("conversation-1")
	if err != nil { t.Fatal(err) }
	if selected != "" { t.Fatalf("cleared context was not persistent: %q", selected) }
}

func TestRemoveDeletedSourceReferencesAcrossProjects(t *testing.T) {
	store := openTestStore(t)
	first, err := store.Create("First", "")
	if err != nil { t.Fatal(err) }
	second, err := store.Create("Second", "")
	if err != nil { t.Fatal(err) }
	for _, project := range []Project{first, second} {
		if err := store.SetConversationProjectContext(project.ID, "conversation-gone"); err != nil { t.Fatal(err) }
		if err := store.AddMediaAsset(project.ID, "asset-gone"); err != nil { t.Fatal(err) }
	}
	if err := store.RemoveConversationReferences("conversation-gone"); err != nil { t.Fatal(err) }
	if err := store.RemoveMediaAssetReferences("asset-gone"); err != nil { t.Fatal(err) }
	for _, project := range []Project{first, second} {
		associations, err := store.Associations(project.ID)
		if err != nil { t.Fatal(err) }
		if len(associations.ConversationIDs) != 0 || len(associations.MediaAssetIDs) != 0 {
			t.Fatalf("stale references remain for Project %q: %#v", project.ID, associations)
		}
	}
	selected, err := store.ConversationProjectContext("conversation-gone")
	if err != nil { t.Fatal(err) }
	if selected != "" { t.Fatalf("deleted conversation retained active context %q", selected) }
}

func TestRemoveExecutionReferencesAcrossProjects(t *testing.T) {
	store := openTestStore(t)
	first, err := store.Create("First", "")
	if err != nil { t.Fatal(err) }
	second, err := store.Create("Second", "")
	if err != nil { t.Fatal(err) }
	for _, project := range []Project{first, second} {
		if err := store.AddAgentTask(project.ID, "task-gone"); err != nil { t.Fatal(err) }
		if err := store.AddSwarmRun(project.ID, "run-gone"); err != nil { t.Fatal(err) }
	}

	removedTasks, err := store.RemoveAgentTaskReferences("task-gone")
	if err != nil { t.Fatal(err) }
	if removedTasks != 2 { t.Fatalf("removed Agent Task links = %d, want 2", removedTasks) }
	removedRuns, err := store.RemoveSwarmRunReferences("run-gone")
	if err != nil { t.Fatal(err) }
	if removedRuns != 2 { t.Fatalf("removed Swarm Run links = %d, want 2", removedRuns) }

	for _, project := range []Project{first, second} {
		associations, err := store.ExecutionAssociations(project.ID)
		if err != nil { t.Fatal(err) }
		if len(associations.AgentTaskIDs) != 0 || len(associations.SwarmRunIDs) != 0 {
			t.Fatalf("stale execution references remain for Project %q: %#v", project.ID, associations)
		}
	}
}

