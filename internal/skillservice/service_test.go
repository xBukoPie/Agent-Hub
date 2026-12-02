package skillservice

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

func writeSkill(t *testing.T, root, scope, agentID, name, description string) {
	t.Helper()
	packageRoot := filepath.Join(root, scope)
	if agentID != "" {
		packageRoot = filepath.Join(packageRoot, agentID)
	}
	packageRoot = filepath.Join(packageRoot, name)
	if err := os.MkdirAll(packageRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: " + name + "\ndescription: " + description + "\n---\nInstructions remain unloaded.\n"
	if err := os.WriteFile(filepath.Join(packageRoot, "SKILL.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func startTestService(t *testing.T, root string) *Service {
	t.Helper()
	service := New(root, nil)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	return service
}

func TestServiceDiscoversAndPersistsSkills(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	writeSkill(t, root, "agents", "agent-a", "game-dev", "Build game features.")

	service := startTestService(t, root)
	got, err := service.ListInstalledSkills()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Scope != skills.ScopeGlobal || got[1].Scope != skills.ScopeAgent {
		t.Fatalf("unexpected discovered skills: %#v", got)
	}
	registry, err := skills.NewStore(root).LoadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if len(registry.Skills) != 2 {
		t.Fatalf("expected registry persistence, got %#v", registry)
	}
}

func TestServiceAgentSkillAssignments(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	writeSkill(t, root, "global", "", "writing", "Write clearly.")
	writeSkill(t, root, "agents", "agent-a", "game-dev", "Build game features.")

	service := startTestService(t, root)
	if _, err := service.SetGlobalSkillEnabled("agent-a", "writing", false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetAgentSkillEnabled("agent-a", "game-dev", false); err != nil {
		t.Fatal(err)
	}
	assignments, err := service.GetAgentSkillAssignments("agent-a")
	if err != nil {
		t.Fatal(err)
	}
	if assignments.GlobalEnabled["writing"] || assignments.LocalEnabled["game-dev"] {
		t.Fatalf("assignment state was not persisted: %#v", assignments)
	}
	effective, err := service.GetAgentSkills("agent-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(effective) != 1 || effective[0].Metadata.Name != "research" {
		t.Fatalf("unexpected effective skills: %#v", effective)
	}
}

func TestServiceRejectsAssignmentToMissingOrBlockedSkill(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	if _, err := service.SetGlobalSkillEnabled("agent-a", "missing", false); err == nil {
		t.Fatal("expected missing skill to be rejected")
	}
	if _, err := service.SetAgentSkillEnabled("agent-a", "research", false); err == nil {
		t.Fatal("expected wrong-scope skill to be rejected")
	}
}

func TestServiceTrustReconciliationFailsClosedWithoutPackageChecksum(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	_ = startTestService(t, root)
	registryStore := skills.NewStore(root)
	registry, err := registryStore.LoadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	registry.Skills[0].Trust = skills.TrustReviewed
	if err := registryStore.SaveRegistry(registry); err != nil {
		t.Fatal(err)
	}

	// Metadata-only discovery cannot prove the package body is unchanged.
	service := startTestService(t, root)
	got, err := service.ListInstalledSkills()
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Trust != skills.TrustUnreviewed {
		t.Fatalf("expected unverified reviewed package to return to unreviewed, got %q", got[0].Trust)
	}

	registry, err = registryStore.LoadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	registry.Skills[0].Trust = skills.TrustBlocked
	if err := registryStore.SaveRegistry(registry); err != nil {
		t.Fatal(err)
	}
	changedSkill := "---\nname: research\ndescription: Updated package metadata.\n---\nUpdated instructions.\n"
	if err := os.WriteFile(filepath.Join(root, "global", "research", "SKILL.md"), []byte(changedSkill), 0o600); err != nil {
		t.Fatal(err)
	}
	service = startTestService(t, root)
	got, err = service.ListInstalledSkills()
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Trust != skills.TrustBlocked {
		t.Fatalf("expected blocked state to remain fail-closed, got %q", got[0].Trust)
	}
}

func TestServicePreservesChecksumBackedReviewAcrossRestart(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	preview, err := service.PreviewSkillInstructions("agent-a", skills.ScopeGlobal, "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.MarkSkillReviewed("agent-a", skills.ScopeGlobal, "research", preview.Checksum); err != nil {
		t.Fatal(err)
	}

	restarted := startTestService(t, root)
	installed, err := restarted.ListInstalledSkills()
	if err != nil {
		t.Fatal(err)
	}
	if len(installed) != 1 || installed[0].Trust != skills.TrustReviewed || installed[0].Checksum != preview.Checksum {
		t.Fatalf("checksum-backed review was not preserved: %#v", installed)
	}
	if _, err := restarted.LoadSkillInstructions("agent-a", skills.ScopeGlobal, "research"); err != nil {
		t.Fatalf("unchanged reviewed package should activate after restart: %v", err)
	}
}

func TestServiceStartupKeepsApplicationAvailableWhenSkillTreeIsUnsafe(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "global"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "global", "linked-skill")
	if err := os.Symlink(filepath.Dir(root), link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	service := New(root, nil)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatalf("skill subsystem failure should not prevent app startup: %v", err)
	}
	if _, err := service.ListInstalledSkills(); err == nil {
		t.Fatal("unsafe skill tree must not expose partial discovery results")
	}
	if _, err := service.RefreshSkills(); err == nil {
		t.Fatal("explicit refresh must report the unsafe skill tree")
	}
}
