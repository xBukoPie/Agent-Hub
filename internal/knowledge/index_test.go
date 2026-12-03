package knowledge

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/projectstore"
	"github.com/xBukoPie/Agent-Hub/internal/vaultstore"
)

func newIndexTestService(t *testing.T) (*Service, *AssociationStore, string, string, string) {
	t.Helper()
	base := t.TempDir()
	projects, err := projectstore.Open(filepath.Join(base, "projects.db"))
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { _ = projects.Close() })
	vaults, err := vaultstore.Open(filepath.Join(base, "vaults.db"))
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { _ = vaults.Close() })
	associations, err := OpenAssociationStore(filepath.Join(base, "knowledge.db"))
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { _ = associations.Close() })
	project, err := projects.Create("Index test", "")
	if err != nil { t.Fatal(err) }
	root := filepath.Join(base, "vault")
	if err := os.Mkdir(root, 0o700); err != nil { t.Fatal(err) }
	vault, err := vaults.Register("Test Vault", root)
	if err != nil { t.Fatal(err) }
	service := NewService(associations, projects, vaults)
	if _, err := service.AssociateVaultWithProject(project.ID, vault.ID); err != nil { t.Fatal(err) }
	return service, associations, project.ID, vault.ID, root
}

func TestIndexProjectVaultBuildsAndIncrementallyRefreshes(t *testing.T) {
	service, store, projectID, vaultID, root := newIndexTestService(t)
	writeNote(t, root, "allowed/one.md", "# One\noriginal")
	writeNote(t, root, "allowed/two.md", "# Two")
	writeNote(t, root, "private/secret.md", "private")
	if _, err := service.SetProjectVaultScopes(projectID, vaultID, []string{"allowed"}); err != nil { t.Fatal(err) }

	first, err := service.IndexProjectVault(projectID, vaultID)
	if err != nil { t.Fatal(err) }
	if first.Added != 2 || first.IndexedFiles != 2 || first.Removed != 0 {
		t.Fatalf("initial index result = %#v; want 2 added scoped files", first)
	}
	status, err := service.GetProjectVaultIndexStatus(projectID, vaultID)
	if err != nil { t.Fatal(err) }
	if status.IndexedFiles != 2 || status.LastRefreshedAt == nil {
		t.Fatalf("initial index status = %#v", status)
	}

	second, err := service.IndexProjectVault(projectID, vaultID)
	if err != nil { t.Fatal(err) }
	if second.Unchanged != 2 || second.Added != 0 || second.Updated != 0 || second.Removed != 0 {
		t.Fatalf("unchanged refresh result = %#v", second)
	}

	writeNote(t, root, "allowed/one.md", "# One\nupdated content")
	writeNote(t, root, "allowed/three.md", "# Three")
	if err := os.Remove(filepath.Join(root, "allowed", "two.md")); err != nil { t.Fatal(err) }
	third, err := service.IndexProjectVault(projectID, vaultID)
	if err != nil { t.Fatal(err) }
	if third.Updated != 1 || third.Added != 1 || third.Removed != 1 || third.IndexedFiles != 2 {
		t.Fatalf("incremental refresh result = %#v", third)
	}

	var indexedPaths int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM knowledge_index_files WHERE project_id=? AND vault_id=?", projectID, vaultID).Scan(&indexedPaths); err != nil { t.Fatal(err) }
	if indexedPaths != 2 { t.Fatalf("indexed paths = %d, want 2", indexedPaths) }
	var privateCount int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM knowledge_index_files WHERE project_id=? AND vault_id=? AND relative_path LIKE 'private/%'", projectID, vaultID).Scan(&privateCount); err != nil { t.Fatal(err) }
	if privateCount != 0 { t.Fatalf("private notes indexed: %d", privateCount) }

	source, err := os.ReadFile(filepath.Join(root, "allowed", "one.md"))
	if err != nil { t.Fatal(err) }
	if string(source) != "# One\nupdated content" { t.Fatalf("indexing modified source note: %q", source) }
}

func TestChangingScopesInvalidatesDerivedIndex(t *testing.T) {
	service, store, projectID, vaultID, root := newIndexTestService(t)
	writeNote(t, root, "notes/one.md", "one")
	writeNote(t, root, "notes/two.md", "two")
	if _, err := service.SetProjectVaultScopes(projectID, vaultID, []string{"notes"}); err != nil { t.Fatal(err) }
	if _, err := service.IndexProjectVault(projectID, vaultID); err != nil { t.Fatal(err) }
	if _, err := service.SetProjectVaultScopes(projectID, vaultID, []string{"notes/one.md"}); err != nil { t.Fatal(err) }

	status, err := service.GetProjectVaultIndexStatus(projectID, vaultID)
	if err != nil { t.Fatal(err) }
	if status.IndexedFiles != 0 || status.LastRefreshedAt != nil {
		t.Fatalf("scope change retained stale index status: %#v", status)
	}
	var count int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM knowledge_index_files WHERE project_id=? AND vault_id=?", projectID, vaultID).Scan(&count); err != nil { t.Fatal(err) }
	if count != 0 { t.Fatalf("scope change retained %d indexed files", count) }
}

func TestIndexRequiresExplicitScopes(t *testing.T) {
	service, _, projectID, vaultID, root := newIndexTestService(t)
	writeNote(t, root, "note.md", "note")
	if _, err := service.IndexProjectVault(projectID, vaultID); !errors.Is(err, ErrIndexNoScopes) {
		t.Fatalf("empty-scope index error = %v, want ErrIndexNoScopes", err)
	}
}

func TestIndexFailureDoesNotReplacePreviousSnapshot(t *testing.T) {
	service, _, projectID, vaultID, root := newIndexTestService(t)
	path := filepath.Join(root, "note.md")
	if err := os.WriteFile(path, []byte("valid note"), 0o600); err != nil { t.Fatal(err) }
	if _, err := service.SetProjectVaultScopes(projectID, vaultID, []string{"."}); err != nil { t.Fatal(err) }
	if _, err := service.IndexProjectVault(projectID, vaultID); err != nil { t.Fatal(err) }
	before, err := service.GetProjectVaultIndexStatus(projectID, vaultID)
	if err != nil { t.Fatal(err) }

	if err := os.WriteFile(path, []byte{0xff, 0xfe, 0xfd}, 0o600); err != nil { t.Fatal(err) }
	if _, err := service.IndexProjectVault(projectID, vaultID); !errors.Is(err, ErrIndexInvalidUTF8) {
		t.Fatalf("invalid UTF-8 index error = %v, want ErrIndexInvalidUTF8", err)
	}
	after, err := service.GetProjectVaultIndexStatus(projectID, vaultID)
	if err != nil { t.Fatal(err) }
	if after.IndexedFiles != before.IndexedFiles || after.LastRefreshedAt == nil || !after.LastRefreshedAt.Equal(*before.LastRefreshedAt) {
		t.Fatalf("failed refresh replaced prior index status: before=%#v after=%#v", before, after)
	}
}
