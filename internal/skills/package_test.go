package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSkillPackageReturnsInstructionsAndStableChecksum(t *testing.T) {
	root := t.TempDir()
	writeSkillFixture(t, filepath.Join(root, "SKILL.md"), "research", "Research carefully.")
	if err := os.MkdirAll(filepath.Join(root, "references"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "references", "guide.md"), []byte("Reference data."), 0o600); err != nil {
		t.Fatal(err)
	}

	metadata, instructions, checksum, err := LoadSkillPackage(root, "research")
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Name != "research" || !strings.Contains(instructions, "Instructions for research.") {
		t.Fatalf("unexpected loaded skill: %#v, %q", metadata, instructions)
	}
	if len(checksum) != 64 {
		t.Fatalf("expected SHA-256 checksum, got %q", checksum)
	}
	_, _, secondChecksum, err := LoadSkillPackage(root, "research")
	if err != nil {
		t.Fatal(err)
	}
	if checksum != secondChecksum {
		t.Fatalf("checksum changed without package changes: %q != %q", checksum, secondChecksum)
	}
}

func TestLoadSkillPackageChecksumChangesWhenAnyPackageFileChanges(t *testing.T) {
	root := t.TempDir()
	writeSkillFixture(t, filepath.Join(root, "SKILL.md"), "research", "Research carefully.")
	firstMeta, firstBody, firstChecksum, err := LoadSkillPackage(root, "research")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("new resource"), 0o600); err != nil {
		t.Fatal(err)
	}
	secondMeta, secondBody, secondChecksum, err := LoadSkillPackage(root, "research")
	if err != nil {
		t.Fatal(err)
	}
	if firstChecksum == secondChecksum {
		t.Fatal("package checksum did not change after adding a resource")
	}
	if firstMeta.Name != secondMeta.Name || firstBody != secondBody {
		t.Fatal("adding a resource unexpectedly changed SKILL.md content")
	}
}

func TestLoadSkillPackageRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	writeSkillFixture(t, filepath.Join(root, "SKILL.md"), "research", "Research carefully.")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked.txt")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, _, _, err := LoadSkillPackage(root, "research"); err == nil {
		t.Fatal("expected symbolic link to be rejected")
	}
}

func TestLoadSkillPackageRejectsOversizedPackages(t *testing.T) {
	root := t.TempDir()
	writeSkillFixture(t, filepath.Join(root, "SKILL.md"), "research", "Research carefully.")
	if err := os.WriteFile(filepath.Join(root, "large.bin"), make([]byte, maxSkillPackageSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := LoadSkillPackage(root, "research"); err == nil {
		t.Fatal("expected oversized package to be rejected")
	}
}
