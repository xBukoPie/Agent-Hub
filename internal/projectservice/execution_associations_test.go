package projectservice

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/conversationstore"
	"github.com/xBukoPie/Agent-Hub/internal/mediaasset"
	"github.com/xBukoPie/Agent-Hub/internal/projectstore"
)

func TestProjectExecutionAssociationsAreExplicitAndMetadataOnly(t *testing.T) {
	root := t.TempDir()
	conversations, err := conversationstore.Open(filepath.Join(root, "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer conversations.Close()
	assets, err := mediaasset.Open(filepath.Join(root, "media"), 1024*1024)
	if err != nil { t.Fatal(err) }
	projects, err := projectstore.Open(filepath.Join(root, "projects.db"))
	if err != nil { t.Fatal(err) }
	defer projects.Close()

	taskIDs := map[string]bool{"task-1": true, "task-2": true}
	runIDs := map[string]bool{"run-1": true}
	service := New(projects, conversations, assets)
	service.SetExecutionReferenceValidators(
		func(id string) error { if !taskIDs[id] { return errors.New("not found") }; return nil },
		func(id string) error { if !runIDs[id] { return errors.New("not found") }; return nil },
	)
	first, err := service.CreateProject("First", "")
	if err != nil { t.Fatal(err) }
	second, err := service.CreateProject("Second", "")
	if err != nil { t.Fatal(err) }

	if err := service.AddAgentTaskToProject(first.ID, "missing"); err == nil { t.Fatal("unknown Agent Task was accepted") }
	if err := service.AddSwarmRunToProject(first.ID, "missing"); err == nil { t.Fatal("unknown Swarm Run was accepted") }
	if err := service.AddAgentTaskToProject(first.ID, "task-1"); err != nil { t.Fatal(err) }
	if err := service.AddAgentTaskToProject(first.ID, "task-2"); err != nil { t.Fatal(err) }
	if err := service.AddAgentTaskToProject(second.ID, "task-1"); err != nil { t.Fatal(err) }
	if err := service.AddSwarmRunToProject(first.ID, "run-1"); err != nil { t.Fatal(err) }

	got, err := service.GetProjectExecutionAssociations(first.ID)
	if err != nil { t.Fatal(err) }
	if len(got.AgentTaskIDs) != 2 || got.AgentTaskIDs[0] != "task-1" || got.AgentTaskIDs[1] != "task-2" {
		t.Fatalf("unexpected Agent Task links: %#v", got.AgentTaskIDs)
	}
	if len(got.SwarmRunIDs) != 1 || got.SwarmRunIDs[0] != "run-1" {
		t.Fatalf("unexpected Swarm Run links: %#v", got.SwarmRunIDs)
	}
	other, err := service.GetProjectExecutionAssociations(second.ID)
	if err != nil { t.Fatal(err) }
	if len(other.AgentTaskIDs) != 1 || other.AgentTaskIDs[0] != "task-1" {
		t.Fatalf("many-to-many task link was not preserved: %#v", other.AgentTaskIDs)
	}

	if _, err := service.ArchiveProject(first.ID); err != nil { t.Fatal(err) }
	if err := service.AddAgentTaskToProject(first.ID, "task-1"); err == nil { t.Fatal("archived Project accepted a new task association") }
	if err := service.RemoveAgentTaskFromProject(first.ID, "task-1"); err == nil { t.Fatal("archived Project allowed association mutation") }
	if err := service.DeleteProject(first.ID); err != nil { t.Fatal(err) }

	// Removing a Project must remove only its link rows, not the task/run records.
	if _, err := service.GetProjectExecutionAssociations(first.ID); err == nil { t.Fatal("deleted Project unexpectedly remained") }
	if _, err := projects.Get(second.ID); err != nil { t.Fatalf("unrelated Project was deleted: %v", err) }
}

func TestReconcileDanglingExecutionReferencesAcrossProjects(t *testing.T) {
	root := t.TempDir()
	conversations, err := conversationstore.Open(filepath.Join(root, "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer conversations.Close()
	assets, err := mediaasset.Open(filepath.Join(root, "media"), 1024*1024)
	if err != nil { t.Fatal(err) }
	projects, err := projectstore.Open(filepath.Join(root, "projects.db"))
	if err != nil { t.Fatal(err) }
	defer projects.Close()

	taskExists := map[string]bool{"task-stale": true, "task-live": true}
	runExists := map[string]bool{"run-stale": true, "run-live": true}
	service := New(projects, conversations, assets)
	service.SetExecutionReferenceValidators(
		func(id string) error { if !taskExists[id] { return errors.New("not found") }; return nil },
		func(id string) error { if !runExists[id] { return errors.New("not found") }; return nil },
	)
	service.SetExecutionReferenceCheckers(
		func(id string) (bool, error) { return taskExists[id], nil },
		func(id string) (bool, error) { return runExists[id], nil },
	)
	first, err := service.CreateProject("First", "")
	if err != nil { t.Fatal(err) }
	second, err := service.CreateProject("Second", "")
	if err != nil { t.Fatal(err) }
	for _, project := range []projectstore.Project{first, second} {
		if err := service.AddAgentTaskToProject(project.ID, "task-stale"); err != nil { t.Fatal(err) }
		if err := service.AddSwarmRunToProject(project.ID, "run-stale"); err != nil { t.Fatal(err) }
	}
	if err := service.AddAgentTaskToProject(first.ID, "task-live"); err != nil { t.Fatal(err) }
	if err := service.AddSwarmRunToProject(second.ID, "run-live"); err != nil { t.Fatal(err) }

	taskExists["task-stale"] = false
	runExists["run-stale"] = false
	removedTasks, removedRuns, err := service.ReconcileDanglingExecutionReferences()
	if err != nil { t.Fatal(err) }
	if removedTasks != 2 || removedRuns != 2 {
		t.Fatalf("removed links = (%d,%d), want (2,2)", removedTasks, removedRuns)
	}
	firstLinks, err := service.GetProjectExecutionAssociations(first.ID)
	if err != nil { t.Fatal(err) }
	if len(firstLinks.AgentTaskIDs) != 1 || firstLinks.AgentTaskIDs[0] != "task-live" || len(firstLinks.SwarmRunIDs) != 0 {
		t.Fatalf("unexpected first Project links after reconciliation: %#v", firstLinks)
	}
	secondLinks, err := service.GetProjectExecutionAssociations(second.ID)
	if err != nil { t.Fatal(err) }
	if len(secondLinks.AgentTaskIDs) != 0 || len(secondLinks.SwarmRunIDs) != 1 || secondLinks.SwarmRunIDs[0] != "run-live" {
		t.Fatalf("unexpected second Project links after reconciliation: %#v", secondLinks)
	}
}

func TestExecutionAssociationReadDoesNotDeleteOnSourceCheckError(t *testing.T) {
	root := t.TempDir()
	conversations, err := conversationstore.Open(filepath.Join(root, "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer conversations.Close()
	assets, err := mediaasset.Open(filepath.Join(root, "media"), 1024*1024)
	if err != nil { t.Fatal(err) }
	projects, err := projectstore.Open(filepath.Join(root, "projects.db"))
	if err != nil { t.Fatal(err) }
	defer projects.Close()

	service := New(projects, conversations, assets)
	service.SetExecutionReferenceValidators(func(string) error { return nil }, func(string) error { return nil })
	project, err := service.CreateProject("Research", "")
	if err != nil { t.Fatal(err) }
	if err := service.AddAgentTaskToProject(project.ID, "task-1"); err != nil { t.Fatal(err) }
	service.SetExecutionReferenceCheckers(
		func(string) (bool, error) { return false, errors.New("task database unavailable") },
		func(string) (bool, error) { return true, nil },
	)
	if _, err := service.GetProjectExecutionAssociations(project.ID); err == nil {
		t.Fatal("source lookup failure should be returned")
	}
	associations, err := projects.ExecutionAssociations(project.ID)
	if err != nil { t.Fatal(err) }
	if len(associations.AgentTaskIDs) != 1 || associations.AgentTaskIDs[0] != "task-1" {
		t.Fatalf("source lookup failure incorrectly deleted the reference: %#v", associations)
	}
}

