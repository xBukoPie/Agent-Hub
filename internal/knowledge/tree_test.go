package knowledge

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestListVaultTreeReturnsDirectoriesAndMarkdownOnly(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs", "nested"), 0o700); err != nil { t.Fatal(err) }
	for path, body := range map[string]string{
		"README.md": "# Root",
		"docs/guide.MD": "# Guide",
		"docs/nested/detail.md": "# Detail",
		"docs/data.json": "{}",
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), []byte(body), 0o600); err != nil { t.Fatal(err) }
	}
	entries, err := ListVaultTree(root, ".")
	if err != nil { t.Fatal(err) }
	if len(entries) != 2 { t.Fatalf("root entries = %d, want 2: %#v", len(entries), entries) }
	byName := map[string]VaultTreeEntry{}
	for _, entry := range entries { byName[entry.Name] = entry }
	if byName["docs"].Kind != "directory" { t.Fatalf("docs entry = %#v, want directory", byName["docs"]) }
	if byName["README.md"].Kind != "markdown" { t.Fatalf("README entry = %#v, want Markdown", byName["README.md"]) }

	nested, err := ListVaultTree(root, "docs")
	if err != nil { t.Fatal(err) }
	if len(nested) != 2 { t.Fatalf("docs entries = %d, want 2: %#v", len(nested), nested) }
	nestedByName := map[string]VaultTreeEntry{}
	for _, entry := range nested { nestedByName[entry.Name] = entry }
	if nestedByName["guide.MD"].RelativePath != "docs/guide.MD" || nestedByName["guide.MD"].Kind != "markdown" { t.Fatalf("nested Markdown entry = %#v", nestedByName["guide.MD"]) }
}

func TestListVaultTreeRejectsTraversalAndFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.md"), []byte("note"), 0o600); err != nil { t.Fatal(err) }
	for _, path := range []string{"../outside", "note.md", "/absolute"} {
		if _, err := ListVaultTree(root, path); err == nil { t.Errorf("ListVaultTree(%q) unexpectedly succeeded", path) }
	}
}

func TestListVaultTreeSkipsSymlinkAliases(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation may require elevated Windows privileges")
	}
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "real"), 0o700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte("secret"), 0o600); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside, filepath.Join(root, "outside-link")); err != nil { t.Skipf("directory symlink unavailable: %v", err) }
	entries, err := ListVaultTree(root, ".")
	if err != nil { t.Fatal(err) }
	for _, entry := range entries {
		if entry.Name == "outside-link" {
			t.Fatalf("Vault tree exposed a directory symlink: %#v", entry)
		}
	}
}
