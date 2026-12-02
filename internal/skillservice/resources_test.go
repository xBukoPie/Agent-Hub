package skillservice

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

func reviewedResourceSkill(t *testing.T, root string) *Service {
	t.Helper()
	writeSkill(t, root, "global", "", "research", "Research information.")
	resourceDir := filepath.Join(root, "global", "research", "references")
	if err := os.MkdirAll(resourceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resourceDir, "guide.md"), []byte("Reference guide."), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "global", "research", "asset.png"), []byte("valid UTF-8 payload in a binary .bin file"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := startTestService(t, root)
	preview, err := service.PreviewSkillInstructions("agent-a", skills.ScopeGlobal, "research")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.MarkSkillReviewed("agent-a", skills.ScopeGlobal, "research", preview.Checksum); err != nil {
		t.Fatal(err)
	}
	return service
}

func TestListSkillResourcesRequiresReviewAndAssignment(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "global", "", "research", "Research information.")
	service := startTestService(t, root)
	if _, err := service.ListSkillResources("agent-a", skills.ScopeGlobal, "research"); !errors.Is(err, ErrSkillNotReviewed) {
		t.Fatalf("expected review requirement, got %v", err)
	}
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
	if _, err := service.ListSkillResources("agent-a", skills.ScopeGlobal, "research"); err == nil {
		t.Fatal("disabled skill must not expose resources")
	}
}

func TestListAndReadReviewedSkillResources(t *testing.T) {
	root := t.TempDir()
	service := reviewedResourceSkill(t, root)
	resources, err := service.ListSkillResources("agent-a", skills.ScopeGlobal, "research")
	if err != nil {
		t.Fatal(err)
	}
	if len(resources) != 2 || resources[0].Path != "asset.png" || resources[1].Path != "references/guide.md" {
		t.Fatalf("unexpected resource list: %#v", resources)
	}
	textResource, err := service.ReadSkillResource("agent-a", skills.ScopeGlobal, "research", "references/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if textResource.Encoding != "utf-8" || textResource.Content != "Reference guide." || textResource.Checksum == "" {
		t.Fatalf("unexpected text resource: %#v", textResource)
	}
	binaryResource, err := service.ReadSkillResource("agent-a", skills.ScopeGlobal, "research", "asset.png")
	if err != nil {
		t.Fatal(err)
	}
	if binaryResource.Encoding != "base64" || binaryResource.Content != base64.StdEncoding.EncodeToString([]byte("valid UTF-8 payload in a binary .bin file")) {
		t.Fatalf("unexpected binary resource: %#v", binaryResource)
	}
}

func TestResourceReadRejectsChangedPackageAndResetsTrust(t *testing.T) {
	root := t.TempDir()
	service := reviewedResourceSkill(t, root)
	resourcePath := filepath.Join(root, "global", "research", "references", "guide.md")
	if err := os.WriteFile(resourcePath, []byte("modified content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReadSkillResource("agent-a", skills.ScopeGlobal, "research", "references/guide.md"); !errors.Is(err, ErrSkillPackageChanged) {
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

func TestReadSkillResourceRejectsPathTraversal(t *testing.T) {
	root := t.TempDir()
	service := reviewedResourceSkill(t, root)
	if _, err := service.ReadSkillResource("agent-a", skills.ScopeGlobal, "research", "../outside.txt"); err == nil {
		t.Fatal("expected path traversal to be rejected")
	}
}
