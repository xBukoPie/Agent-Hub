package skills

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseSkillFile(t *testing.T) {
	input := []byte("---\r\nname: code-review\r\ndescription: Review code changes.\r\nlicense: MIT\r\ncompatibility: Works with Go projects.\r\nmetadata:\r\n  author: Agent Hub\r\nallowed-tools: read_file search\r\n---\r\n# Instructions\r\nReview carefully.\r\n")
	metadata, body, err := ParseSkillFile(input, "code-review")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Name != "code-review" || metadata.License != "MIT" {
		t.Fatalf("unexpected metadata: %#v", metadata)
	}
	if !reflect.DeepEqual(metadata.AllowedTools, []string{"read_file", "search"}) {
		t.Fatalf("allowed tools = %v", metadata.AllowedTools)
	}
	if body != "# Instructions\r\nReview carefully.\r\n" {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestParseSkillFileAllowedToolsSequence(t *testing.T) {
	input := []byte("---\nname: research\ndescription: Research carefully.\nallowed-tools:\n  - search\n  - read_file\n---\nBody\n")
	metadata, _, err := ParseSkillFile(input, "research")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(metadata.AllowedTools, []string{"search", "read_file"}) {
		t.Fatalf("allowed tools = %v", metadata.AllowedTools)
	}
}

func TestParseSkillFileRejectsInvalidFrontmatter(t *testing.T) {
	cases := [][]byte{
		[]byte("# no frontmatter"),
		[]byte("---\nname: missing-close\ndescription: Missing close"),
		[]byte("---\nname: MissingUppercase\ndescription: Invalid name\n---\n"),
		[]byte("---\nname: alias-test\ndescription: Alias test\nmetadata: &meta\n  a: b\nother: *meta\n---\n"),
		[]byte("---\nname: duplicate-key\nname: second\ndescription: Invalid duplicate key\n---\n"),
	}
	for _, input := range cases {
		if _, _, err := ParseSkillFile(input, ""); err == nil {
			t.Errorf("expected invalid skill file for %q", input)
		}
	}
	if _, _, err := ParseSkillFile(make([]byte, maxSkillFileSize+1), ""); !errors.Is(err, ErrInvalidSkillFile) {
		t.Fatalf("expected oversized file error, got %v", err)
	}
}

func TestDiscoverInstalledSkillsGlobalAndAgentLocal(t *testing.T) {
	root := t.TempDir()
	writeSkillFixture(t, filepath.Join(root, "global", "research", "SKILL.md"), "research", "Research globally.")
	writeSkillFixture(t, filepath.Join(root, "agents", "agent-a", "game-dev", "SKILL.md"), "game-dev", "Build game features.")
	writeSkillFixture(t, filepath.Join(root, "agents", "agent-b", "private", "SKILL.md"), "private", "Private to agent B.")

	got, err := DiscoverInstalledSkills(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("discovered %d skills, want 3", len(got))
	}
	if got[0].Scope != ScopeGlobal || got[0].Metadata.Name != "research" {
		t.Fatalf("unexpected first skill: %#v", got[0])
	}
	if got[1].Scope != ScopeAgent || got[1].AgentID != "agent-a" {
		t.Fatalf("unexpected second skill: %#v", got[1])
	}
	if got[2].AgentID != "agent-b" || got[2].Trust != TrustUnreviewed {
		t.Fatalf("unexpected third skill: %#v", got[2])
	}
}

func TestDiscoverInstalledSkillsDoesNotReadInstructionBody(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "global", "large-body", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: large-body\ndescription: Metadata should be discovered without reading the body.\n---\n" + strings.Repeat("body ", maxSkillFileSize+1)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := DiscoverInstalledSkills(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Metadata.Name != "large-body" {
		t.Fatalf("metadata-only discovery failed: %#v", got)
	}
}

func TestDiscoverInstalledSkillsMissingRootIsEmpty(t *testing.T) {
	got, err := DiscoverInstalledSkills(filepath.Join(t.TempDir(), "not-created"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty result, got %d", len(got))
	}
}

func TestDiscoverInstalledSkillsRejectsSymlinkPackage(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "outside")
	writeSkillFixture(t, filepath.Join(target, "research", "SKILL.md"), "research", "Outside skill.")
	if err := os.MkdirAll(filepath.Join(root, "global"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "global", "linked")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	_, err := DiscoverInstalledSkills(root)
	if !errors.Is(err, ErrUnsafeSkillPath) {
		t.Fatalf("expected unsafe path error, got %v", err)
	}
}

func writeSkillFixture(t *testing.T, path, name, description string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: " + name + "\ndescription: " + description + "\n---\nInstructions for " + name + ".\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
