package skillservice

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

func prepareStagedUpdate(t *testing.T, service *Service, root, name string) (skills.InstalledSkill, string) {
	t.Helper()
	currentRoot := filepath.Join(root, "global", name)
	_, _, currentChecksum, err := skills.LoadSkillPackage(currentRoot, name)
	if err != nil { t.Fatal(err) }
	registry, err := service.store.LoadRegistry()
	if err != nil { t.Fatal(err) }
	index := -1
	for i := range registry.Skills {
		if registry.Skills[i].Metadata.Name == name { index = i; break }
	}
	if index < 0 { t.Fatal("installed skill not found") }
	item := registry.Skills[index]
	item.Source = "github:example/research-skill@main"
	item.Revision = "main"
	if err := os.MkdirAll(filepath.Join(item.Root, "references"), 0o700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(item.Root, "references", "guide.md"), []byte("old guide\n"), 0o600); err != nil { t.Fatal(err) }
	_, _, currentChecksum, err = skills.LoadSkillPackage(item.Root, name)
	if err != nil { t.Fatal(err) }

	stageRoot := service.skillUpdateStageRoot(item)
	if err := os.MkdirAll(filepath.Join(stageRoot, "references"), 0o700); err != nil { t.Fatal(err) }
	newSkill := "---\nname: " + name + "\ndescription: Updated skill description.\n---\nUpdated instructions.\n"
	if err := os.WriteFile(filepath.Join(stageRoot, "SKILL.md"), []byte(newSkill), 0o600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(stageRoot, "references", "guide.md"), []byte("new guide\n"), 0o600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(stageRoot, "references", "new.md"), []byte("new reference\n"), 0o600); err != nil { t.Fatal(err) }
	proposedMetadata, _, proposedChecksum, err := skills.LoadSkillPackage(stageRoot, name)
	if err != nil { t.Fatal(err) }
	item.PendingUpdate = &skills.PendingUpdate{
		Metadata: proposedMetadata, BaseChecksum: currentChecksum,
		Checksum: proposedChecksum, Revision: "main",
		StagedAt: time.Now().UTC(),
	}
	registry.Skills[index] = item
	if err := service.store.SaveRegistry(registry); err != nil { t.Fatal(err) }
	service.setRegistry(registry)
	return item, proposedChecksum
}

func TestStagedSkillUpdateCanBeReviewedAndApplied(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	item, checksum := prepareStagedUpdate(t, service, root, "research")

	// The pending update metadata and staged files must survive an app restart.
	service = startTestService(t, root)
	preview, err := service.GetStagedSkillUpdate("agent-a", skills.ScopeGlobal, "research")
	if err != nil { t.Fatal(err) }
	if preview.Checksum != checksum || preview.Revision != "main" || len(preview.Files) != 3 {
		t.Fatalf("unexpected staged update preview: %#v", preview)
	}
	foundNewText := false
	for _, change := range preview.Files {
		if change.Path == "references/new.md" && change.Status == "added" && strings.Contains(change.NewText, "new reference") {
			foundNewText = true
		}
	}
	if !foundNewText { t.Fatalf("new text resources must be visible in the review: %#v", preview.Files) }

	if _, err := service.ApplyStagedSkillUpdate("agent-a", skills.ScopeGlobal, "research", "wrong-checksum"); err == nil {
		t.Fatal("apply must reject a checksum different from the reviewed preview")
	}
	updated, err := service.ApplyStagedSkillUpdate("agent-a", skills.ScopeGlobal, "research", checksum)
	if err != nil { t.Fatal(err) }
	if updated.Trust != skills.TrustUnreviewed || updated.Checksum != "" || updated.PendingUpdate != nil || updated.Revision != "main" || updated.UpdatedAt.IsZero() {
		t.Fatalf("updated skill must return to unreviewed state with revision tracking: %#v", updated)
	}
	data, err := os.ReadFile(filepath.Join(item.Root, "SKILL.md"))
	if err != nil { t.Fatal(err) }
	if !strings.Contains(string(data), "Updated instructions") {
		t.Fatalf("installed package was not replaced: %s", data)
	}
	if _, err := os.Stat(service.skillUpdateStageRoot(item)); !os.IsNotExist(err) {
		t.Fatalf("staged package should be moved into place: %v", err)
	}
}

func TestDiscardStagedSkillUpdateLeavesInstalledPackageUntouched(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	item, _ := prepareStagedUpdate(t, service, root, "research")
	before, err := os.ReadFile(filepath.Join(item.Root, "SKILL.md"))
	if err != nil { t.Fatal(err) }
	if err := service.DiscardStagedSkillUpdate("agent-a", skills.ScopeGlobal, "research"); err != nil { t.Fatal(err) }
	after, err := os.ReadFile(filepath.Join(item.Root, "SKILL.md"))
	if err != nil { t.Fatal(err) }
	if string(before) != string(after) { t.Fatal("discarding a staged update must not modify the installed package") }
	installed, err := service.ListInstalledSkills()
	if err != nil { t.Fatal(err) }
	if installed[0].PendingUpdate != nil { t.Fatalf("pending update was not cleared: %#v", installed[0].PendingUpdate) }
}

func TestApplyStagedSkillUpdateRejectsInstalledPackageChangedAfterStage(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	item, checksum := prepareStagedUpdate(t, service, root, "research")
	if err := os.WriteFile(filepath.Join(item.Root, "SKILL.md"), []byte("---\nname: research\ndescription: Changed locally.\n---\nLocal instructions.\n"), 0o600); err != nil { t.Fatal(err) }
	if _, err := service.ApplyStagedSkillUpdate("agent-a", skills.ScopeGlobal, "research", checksum); err == nil {
		t.Fatal("apply must reject an installed package that changed after staging")
	}
}

func TestParseInstalledGitHubSource(t *testing.T) {
	owner, repository, ref, err := parseInstalledGitHubSource("github:example/research-skill@main")
	if err != nil { t.Fatal(err) }
	if owner != "example" || repository != "research-skill" || ref != "main" {
		t.Fatalf("unexpected parsed source: %s/%s@%s", owner, repository, ref)
	}
	for _, source := range []string{"local", "zip", "github:bad@ref", "github:owner/repo@", "github:../repo@main"} {
		if _, _, _, err := parseInstalledGitHubSource(source); err == nil {
			t.Fatalf("expected invalid source to be rejected: %q", source)
		}
	}
}
