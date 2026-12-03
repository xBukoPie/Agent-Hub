package knowledge

import (
	"os"
	"path/filepath"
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
	if entries[0].Name != "docs" || entries[0].Kind != "directory" { t.Fatalf("first entry = %#v, want docs directory", entries[0]) }
	if entries[1].Name != "README.md" || entries[1].Kind != "markdown" { t.Fatalf("second entry = %#v, want README.md", entries[1]) }

	nested, err := ListVaultTree(root, "docs")
	if err != nil { t.Fatal(err) }
	if len(nested) != 2 { t.Fatalf("docs entries = %d, want 2: %#v", len(nested), nested) }
	if nested[0].RelativePath != "docs/guide.MD" || nested[0].Kind != "markdown" { t.Fatalf("nested Markdown entry = %#v", nested[0]) }
}

func TestListVaultTreeRejectsTraversalAndFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.md"), []byte("note"), 0o600); err != nil { t.Fatal(err) }
	for _, path := range []string{"../outside", "note.md", "/absolute"} {
		if _, err := ListVaultTree(root, path); err == nil { t.Errorf("ListVaultTree(%q) unexpectedly succeeded", path) }
	}
}
