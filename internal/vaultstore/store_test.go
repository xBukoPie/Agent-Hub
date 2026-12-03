package vaultstore

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRegisterAndListVault(t *testing.T) {
	root := t.TempDir()
	store, err := Open(filepath.Join(t.TempDir(), "vaults.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	vault, err := store.Register("Research", root)
	if err != nil { t.Fatal(err) }
	if vault.Name != "Research" || vault.Status != StatusAvailable || vault.ID == "" { t.Fatalf("unexpected vault: %#v", vault) }
	registeredRoot, err := os.Stat(vault.RootPath)
	if err != nil { t.Fatalf("stat registered root %q: %v", vault.RootPath, err) }
	expectedRoot, err := os.Stat(root)
	if err != nil { t.Fatalf("stat supplied root %q: %v", root, err) }
	if !os.SameFile(registeredRoot, expectedRoot) {
		t.Fatalf("registered root %q does not identify supplied directory %q", vault.RootPath, root)
	}
	items, err := store.List()
	if err != nil { t.Fatal(err) }
	if len(items) != 1 || items[0].ID != vault.ID { t.Fatalf("unexpected list: %#v", items) }
}

func TestRegisterDefaultsNameAndRejectsInvalidRoots(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "vaults.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	root := t.TempDir()
	vault, err := store.Register("", root)
	if err != nil { t.Fatal(err) }
	if vault.Name != filepath.Base(root) { t.Fatalf("name = %q", vault.Name) }
	if _, err := store.Register("Missing", filepath.Join(root, "does-not-exist")); !errors.Is(err, ErrInvalidRoot) { t.Fatalf("expected invalid root, got %v", err) }
	file := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(file, []byte("# note"), 0o600); err != nil { t.Fatal(err) }
	if _, err := store.Register("File", file); !errors.Is(err, ErrInvalidRoot) { t.Fatalf("expected non-directory rejection, got %v", err) }
}

func TestRegisterRejectsDuplicateCanonicalRoot(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "vaults.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	root := t.TempDir()
	if _, err := store.Register("First", root); err != nil { t.Fatal(err) }
	if _, err := store.Register("Second", root); !errors.Is(err, ErrDuplicateRoot) { t.Fatalf("expected duplicate root, got %v", err) }
}

func TestVerifyDetectsMissingRoot(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "notes")
	if err := os.Mkdir(root, 0o700); err != nil { t.Fatal(err) }
	note := filepath.Join(root, "keep.md")
	if err := os.WriteFile(note, []byte("# keep"), 0o600); err != nil { t.Fatal(err) }

	store, err := Open(filepath.Join(t.TempDir(), "vaults.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	vault, err := store.Register("Notes", root)
	if err != nil { t.Fatal(err) }

	if err := os.RemoveAll(root); err != nil { t.Fatal(err) }
	verified, err := store.Verify(vault.ID)
	if err != nil { t.Fatal(err) }
	if verified.Status != StatusMissing { t.Fatalf("status = %q, want %q", verified.Status, StatusMissing) }

	if err := store.Unregister(vault.ID); err != nil { t.Fatal(err) }
	if _, err := store.Get(vault.ID); !errors.Is(err, ErrNotFound) { t.Fatalf("expected not found, got %v", err) }
}

func TestRegisterCanonicalizesSymlink(t *testing.T) {
	if runtime.GOOS == "windows" { t.Skip("symlink creation may require elevated Windows privileges") }
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "vault-link")
	if err := os.Symlink(target, link); err != nil { t.Skipf("symlink unavailable: %v", err) }
	store, err := Open(filepath.Join(t.TempDir(), "vaults.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	vault, err := store.Register("Linked", link)
	if err != nil { t.Fatal(err) }
	if vault.RootPath != target { t.Fatalf("stored root = %q, want resolved target %q", vault.RootPath, target) }
}

func TestUnregisterLeavesVaultDirectoryUntouched(t *testing.T) {
	root := t.TempDir()
	note := filepath.Join(root, "existing.md")
	original := []byte("# user-owned note")
	if err := os.WriteFile(note, original, 0o600); err != nil { t.Fatal(err) }

	store, err := Open(filepath.Join(t.TempDir(), "vaults.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	vault, err := store.Register("Keep", root)
	if err != nil { t.Fatal(err) }
	if err := store.Unregister(vault.ID); err != nil { t.Fatal(err) }

	got, err := os.ReadFile(note)
	if err != nil { t.Fatalf("unregister removed the source note: %v", err) }
	if string(got) != string(original) { t.Fatalf("source note changed: %q", got) }
}

func TestDistinctCaseSensitiveDirectoriesRemainDistinctOnNonWindows(t *testing.T) {
	if runtime.GOOS == "windows" { t.Skip("Windows directory paths are case-insensitive") }
	parent := t.TempDir()
	upper := filepath.Join(parent, "Notes")
	lower := filepath.Join(parent, "notes")
	if err := os.Mkdir(upper, 0o700); err != nil { t.Fatal(err) }
	if err := os.Mkdir(lower, 0o700); err != nil { t.Fatal(err) }

	store, err := Open(filepath.Join(t.TempDir(), "vaults.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	if _, err := store.Register("Upper", upper); err != nil { t.Fatal(err) }
	if _, err := store.Register("Lower", lower); err != nil { t.Fatalf("case-distinct directory should remain registrable: %v", err) }
}
