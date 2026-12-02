package skills

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListAndReadSkillResources(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: sample\ndescription: A sample skill.\n---\nInstructions."), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "references"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "references", "guide.md"), []byte("Reference text."), 0o600); err != nil {
		t.Fatal(err)
	}
	resources, err := ListSkillResources(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(resources) != 1 || resources[0].Path != "references/guide.md" || !resources[0].IsText || resources[0].MediaType != "text/markdown; charset=utf-8" {
		t.Fatalf("unexpected resources: %#v", resources)
	}
	data, err := ReadSkillResource(root, "references/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(data.Bytes) != "Reference text." || data.Path != resources[0].Path || !data.IsText {
		t.Fatalf("unexpected resource data: %#v", data)
	}
}

func TestReadSkillResourceRejectsTraversalAndSkillInstructions(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("instructions"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []string{"../secret.txt", "SKILL.md", filepath.ToSlash(outside), "references/../secret.txt", "references\\secret.txt"} {
		if _, err := ReadSkillResource(root, candidate); err == nil {
			t.Errorf("expected unsafe path %q to be rejected", candidate)
		}
	}
}

func TestReadSkillResourceRejectsSymlinkAndOversizedFile(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked.txt")); err == nil {
		if _, err := ReadSkillResource(root, "linked.txt"); err == nil {
			t.Fatal("expected symbolic link to be rejected")
		}
	}
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "linked-dir")); err == nil {
		if _, err := ReadSkillResource(root, "linked-dir/secret.txt"); err == nil {
			t.Fatal("expected symlinked parent directory to be rejected")
		}
	}

	large := filepath.Join(root, "large.bin")
	file, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(maxSkillResourceSize + 1); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	_ = file.Close()
	if _, err := ReadSkillResource(root, "large.bin"); err == nil {
		t.Fatal("expected oversized resource to be rejected")
	}
}

func TestBinaryResourceWithValidUTF8RemainsBinary(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: sample\ndescription: A sample skill.\n---\nInstructions."), 0o600); err != nil {
		t.Fatal(err)
	}
	payload := []byte("plain ASCII bytes stored in a .bin file")
	if err := os.WriteFile(filepath.Join(root, "payload.png"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	resources, err := ListSkillResources(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(resources) != 1 || resources[0].IsText {
		t.Fatalf("binary extension was incorrectly classified as text: %#v", resources)
	}
	data, err := ReadSkillResource(root, "payload.png")
	if err != nil {
		t.Fatal(err)
	}
	if data.IsText {
		t.Fatal("valid UTF-8 bytes in a binary media type must remain binary")
	}
}

func TestMediaTypeForCommonSkillResourcesIsPlatformIndependent(t *testing.T) {
	cases := map[string]string{
		"README.MD":       "text/markdown; charset=utf-8",
		"references.txt":  "text/plain; charset=utf-8",
		"config.yaml":     "application/yaml",
		"example.json":    "application/json",
		"script.ps1":      "text/plain; charset=utf-8",
		"diagram.svg":     "image/svg+xml",
		"archive.unknown": "application/octet-stream",
	}
	for name, expected := range cases {
		if actual := mediaTypeForPath(name, nil); actual != expected {
			t.Errorf("mediaTypeForPath(%q) = %q, want %q", name, actual, expected)
		}
	}
}
