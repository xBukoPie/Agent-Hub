package knowledge

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNormalizeScopeAndRelativePath(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "notes\\research", want: "notes/research"},
		{input: "notes/./research", want: "notes/research"},
		{input: ".", want: "."},
	}
	for _, test := range tests {
		got, err := NormalizeScope(test.input)
		if err != nil {
			t.Fatalf("NormalizeScope(%q): %v", test.input, err)
		}
		if got != test.want {
			t.Fatalf("NormalizeScope(%q) = %q, want %q", test.input, got, test.want)
		}
	}

	for _, invalid := range []string{"", "../outside", "notes/../../outside", "/absolute", "C:/outside", "notes:stream.md"} {
		if _, err := NormalizeScope(invalid); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("NormalizeScope(%q) error = %v, want ErrInvalidPath", invalid, err)
		}
	}
	if _, err := NormalizeRelativePath("."); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("root path should not be accepted as a note path: %v", err)
	}
}

func TestListMarkdownHonorsExplicitScopes(t *testing.T) {
	root := t.TempDir()
	writeNote(t, root, "research/one.md", "# one")
	writeNote(t, root, "research/nested/two.MD", "# two")
	writeNote(t, root, "private/secret.md", "# secret")
	writeNote(t, root, "research/readme.txt", "not Markdown")

	files, err := ListMarkdown(root, []string{"research"})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("listed %d files, want 2: %#v", len(files), files)
	}
	if files[0].RelativePath != "research/nested/two.MD" || files[1].RelativePath != "research/one.md" {
		t.Fatalf("unexpected Markdown paths: %#v", files)
	}

	one, err := ListMarkdown(root, []string{"research/one.md"})
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 1 || one[0].RelativePath != "research/one.md" {
		t.Fatalf("single-note scope returned unexpected files: %#v", one)
	}

	all, err := ListMarkdown(root, []string{"."})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("explicit root scope returned %d files, want 3", len(all))
	}
}

func TestEmptyScopesGrantNoAccess(t *testing.T) {
	root := t.TempDir()
	writeNote(t, root, "note.md", "# note")

	if _, err := ListMarkdown(root, nil); !errors.Is(err, ErrScopeDenied) {
		t.Fatalf("ListMarkdown error = %v, want ErrScopeDenied", err)
	}
	if _, err := ReadMarkdown(root, "note.md", []string{}); !errors.Is(err, ErrScopeDenied) {
		t.Fatalf("ReadMarkdown error = %v, want ErrScopeDenied", err)
	}
}

func TestReadMarkdownChecksScopeAndPath(t *testing.T) {
	root := t.TempDir()
	writeNote(t, root, "allowed/note.md", "# allowed")
	writeNote(t, root, "private/note.md", "# private")

	content, err := ReadMarkdown(root, "allowed/note.md", []string{"allowed"})
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "# allowed" {
		t.Fatalf("unexpected note content: %q", content)
	}

	if _, err := ReadMarkdown(root, "private/note.md", []string{"allowed"}); !errors.Is(err, ErrScopeDenied) {
		t.Fatalf("out-of-scope read error = %v, want ErrScopeDenied", err)
	}
	if _, err := ReadMarkdown(root, "../private/note.md", []string{"."}); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("traversal read error = %v, want ErrInvalidPath", err)
	}
	if _, err := ReadMarkdown(root, "allowed/note.txt", []string{"."}); !errors.Is(err, ErrNotMarkdown) {
		t.Fatalf("non-Markdown read error = %v, want ErrNotMarkdown", err)
	}
}

func TestReadMarkdownEnforcesSizeLimit(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "large.md")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", int(MaxMarkdownBytes+1))), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadMarkdown(root, "large.md", []string{"."}); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("oversized note error = %v, want ErrFileTooLarge", err)
	}
}

func TestVaultSymlinksCannotEscapeRegisteredRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation may require elevated Windows privileges")
	}
	root := t.TempDir()
	outside := t.TempDir()
	writeNote(t, root, "inside.md", "# inside")
	writeNote(t, outside, "outside.md", "# outside")

	if err := os.Symlink(filepath.Join(outside, "outside.md"), filepath.Join(root, "external.md")); err != nil {
		t.Skipf("file symlink unavailable: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "external-dir")); err != nil {
		t.Skipf("directory symlink unavailable: %v", err)
	}

	files, err := ListMarkdown(root, []string{"."})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].RelativePath != "inside.md" {
		t.Fatalf("Vault listing exposed an external symlink: %#v", files)
	}
	if _, err := ReadMarkdown(root, "external.md", []string{"."}); !errors.Is(err, ErrScopeDenied) {
		t.Fatalf("external symlink read error = %v, want ErrScopeDenied", err)
	}
}

func TestScopeMatchingUsesWindowsCaseInsensitivePaths(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows paths are case-insensitive")
	}
	if !scopeAllows("Research/Notes/Plan.md", []string{"research/notes"}) {
		t.Fatal("scope matching should ignore path casing on Windows")
	}
	if !directoryMayContainScope("RESEARCH", []string{"research/notes"}) {
		t.Fatal("directory traversal should match scopes regardless of casing on Windows")
	}
}

func writeNote(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
