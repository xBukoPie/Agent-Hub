package skillservice

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

func TestServicePreviewReviewAndVerifiedActivation(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)

	if _, err := service.LoadSkillInstructions("agent-a", skills.ScopeGlobal, "research"); !errors.Is(err, ErrSkillNotReviewed) {
		t.Fatalf("expected activation to require review, got %v", err)
	}

	preview, err := service.PreviewSkillInstructions("agent-a", skills.ScopeGlobal, "research")
	if err != nil {
		t.Fatal(err)
	}
	if preview.Trust != skills.TrustUnreviewed || preview.Checksum == "" || preview.Instructions == "" {
		t.Fatalf("unexpected preview: %#v", preview)
	}
	reviewed, err := service.MarkSkillReviewed("agent-a", skills.ScopeGlobal, "research", preview.Checksum)
	if err != nil {
		t.Fatal(err)
	}
	if reviewed.Trust != skills.TrustReviewed || reviewed.Checksum != preview.Checksum {
		t.Fatalf("review state was not persisted: %#v", reviewed)
	}

	loaded, err := service.LoadSkillInstructions("agent-a", skills.ScopeGlobal, "research")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Instructions != preview.Instructions || loaded.Checksum != preview.Checksum {
		t.Fatalf("activated instructions differ from reviewed preview: %#v", loaded)
	}
}

func TestServiceRejectsChangedPackageAndResetsTrust(t *testing.T) {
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

	resource := filepath.Join(root, "global", "research", "references.txt")
	if err := os.WriteFile(resource, []byte("changed after review"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.LoadSkillInstructions("agent-a", skills.ScopeGlobal, "research"); !errors.Is(err, ErrSkillPackageChanged) {
		t.Fatalf("expected changed package error, got %v", err)
	}
	installed, err := service.ListInstalledSkills()
	if err != nil {
		t.Fatal(err)
	}
	if installed[0].Trust != skills.TrustUnreviewed || installed[0].Checksum != "" {
		t.Fatalf("changed package was not returned to unreviewed state: %#v", installed[0])
	}
}

func TestServiceActivationRequiresAgentAssignment(t *testing.T) {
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
	if _, err := service.SetGlobalSkillEnabled("agent-a", "research", false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.LoadSkillInstructions("agent-a", skills.ScopeGlobal, "research"); err == nil {
		t.Fatal("disabled global skill must not activate for this agent")
	}
}
