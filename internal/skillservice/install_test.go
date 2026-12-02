package skillservice

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

func makeImportFixture(t *testing.T, parent, name string) string {
	t.Helper()
	root := filepath.Join(parent, name)
	if err := os.MkdirAll(filepath.Join(root, "references"), 0o700); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: " + name + "\ndescription: Imported skill fixture.\n---\nRead-only instructions.\n"
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "references", "guide.md"), []byte("Supporting reference.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Scripts are copied as inert package files; installation never executes them.
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "example.sh"), []byte("#!/bin/sh\necho inert\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestInstallSkillFromDirectoryGlobalAndAgentLocal(t *testing.T) {
	storeRoot := t.TempDir()
	sourceRoot := t.TempDir()
	globalSource := makeImportFixture(t, sourceRoot, "research")
	localSource := makeImportFixture(t, sourceRoot, "game-dev")
	service := startTestService(t, storeRoot)

	global, err := service.InstallSkillFromDirectory(globalSource, skills.ScopeGlobal, "")
	if err != nil {
		t.Fatal(err)
	}
	if global.Scope != skills.ScopeGlobal || global.AgentID != "" || global.Trust != skills.TrustUnreviewed || global.Checksum != "" {
		t.Fatalf("unexpected global installation: %#v", global)
	}
	if _, err := os.Stat(filepath.Join(global.Root, "scripts", "example.sh")); err != nil {
		t.Fatalf("script resource should be copied but remain inert: %v", err)
	}

	local, err := service.InstallSkillFromDirectory(localSource, skills.ScopeAgent, "agent-a")
	if err != nil {
		t.Fatal(err)
	}
	if local.Scope != skills.ScopeAgent || local.AgentID != "agent-a" || local.Trust != skills.TrustUnreviewed {
		t.Fatalf("unexpected local installation: %#v", local)
	}
	if _, err := service.InstallSkillFromDirectory(localSource, skills.ScopeAgent, "agent-b"); err != nil {
		t.Fatalf("same skill name should be allowed for a different agent: %v", err)
	}

	installed, err := service.ListInstalledSkills()
	if err != nil {
		t.Fatal(err)
	}
	if len(installed) != 3 {
		t.Fatalf("expected three installed packages, got %d", len(installed))
	}
}

func TestInstallSkillRequiresReviewAndRejectsDuplicate(t *testing.T) {
	storeRoot := t.TempDir()
	sourceRoot := t.TempDir()
	source := makeImportFixture(t, sourceRoot, "research")
	service := startTestService(t, storeRoot)
	if _, err := service.InstallSkillFromDirectory(source, skills.ScopeGlobal, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := service.InstallSkillFromDirectory(source, skills.ScopeGlobal, ""); err == nil {
		t.Fatal("expected duplicate global installation to be rejected")
	}
	preview, err := service.PreviewSkillInstructions("agent-a", skills.ScopeGlobal, "research")
	if err != nil {
		t.Fatal(err)
	}
	if preview.Trust != skills.TrustUnreviewed {
		t.Fatalf("new imports must require review, got trust %q", preview.Trust)
	}
	if _, err := service.LoadSkillInstructions("agent-a", skills.ScopeGlobal, "research"); err == nil {
		t.Fatal("new import must not activate before review")
	}
}

func TestInstallSkillRejectsUnsafeOrInvalidSources(t *testing.T) {
	storeRoot := t.TempDir()
	sourceRoot := t.TempDir()
	valid := makeImportFixture(t, sourceRoot, "valid-skill")
	service := startTestService(t, storeRoot)

	if _, err := service.InstallSkillFromDirectory(valid, skills.ScopeAgent, "../outside"); err == nil {
		t.Fatal("expected invalid agent ID to be rejected")
	}
	if _, err := service.InstallSkillFromDirectory(valid, skills.ScopeGlobal, "agent-a"); err == nil {
		t.Fatal("global installation must not accept an agent ID")
	}
	insideStoreSource := makeImportFixture(t, storeRoot, "inside-store")
	if _, err := service.InstallSkillFromDirectory(insideStoreSource, skills.ScopeGlobal, ""); err == nil {
		t.Fatal("managed skill store must not be accepted as an import source")
	}
	if _, err := service.InstallSkillFromDirectory(filepath.Join(sourceRoot, "missing"), skills.ScopeGlobal, ""); err == nil {
		t.Fatal("missing source must be rejected")
	}

	bad := filepath.Join(sourceRoot, "bad-skill")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "SKILL.md"), []byte("not valid frontmatter"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.InstallSkillFromDirectory(bad, skills.ScopeGlobal, ""); err == nil {
		t.Fatal("invalid skill package must be rejected")
	}
}

func TestInstallSkillRejectsSymlinkResources(t *testing.T) {
	storeRoot := t.TempDir()
	sourceRoot := t.TempDir()
	source := makeImportFixture(t, sourceRoot, "linked-skill")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(source, "references", "outside.txt")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	service := startTestService(t, storeRoot)
	if _, err := service.InstallSkillFromDirectory(source, skills.ScopeGlobal, ""); err == nil {
		t.Fatal("symlink resource must be rejected")
	}
	if _, err := os.Stat(filepath.Join(storeRoot, "global", "linked-skill")); !os.IsNotExist(err) {
		t.Fatalf("failed installation must not leave a target directory, stat error: %v", err)
	}
}
