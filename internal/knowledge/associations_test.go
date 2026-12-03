package knowledge

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/projectstore"
	"github.com/xBukoPie/Agent-Hub/internal/vaultstore"
)

func TestProjectVaultAssociationsPersistScopesAndAllowEmptyScope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "knowledge.db")
	store, err := OpenAssociationStore(path)
	if err != nil {
		t.Fatal(err)
	}
	projectID, vaultID := "project-1", "vault-1"
	association, err := store.Add(projectID, vaultID)
	if err != nil {
		t.Fatal(err)
	}
	if len(association.Scopes) != 0 {
		t.Fatalf("new association scopes = %#v, want empty", association.Scopes)
	}
	if _, err := store.Add(projectID, vaultID); !errors.Is(err, ErrAssociationExists) {
		t.Fatalf("duplicate association error = %v, want ErrAssociationExists", err)
	}
	association, err = store.SetScopes(projectID, vaultID, []string{"notes/research", "notes/research", "single.md"})
	if err != nil {
		t.Fatal(err)
	}
	if len(association.Scopes) != 2 || association.Scopes[0] != "notes/research" || association.Scopes[1] != "single.md" {
		t.Fatalf("unexpected normalized scopes: %#v", association.Scopes)
	}
	if _, err := store.SetScopes(projectID, vaultID, nil); err != nil {
		t.Fatalf("clearing scopes should be allowed: %v", err)
	}
	association, err = store.Get(projectID, vaultID)
	if err != nil {
		t.Fatal(err)
	}
	if len(association.Scopes) != 0 {
		t.Fatalf("cleared scopes = %#v, want empty", association.Scopes)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenAssociationStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	items, err := reopened.ListForProject(projectID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || len(items[0].Scopes) != 0 {
		t.Fatalf("association did not persist: %#v", items)
	}
}

func TestRemovingProjectVaultAssociationDoesNotTouchVaultFiles(t *testing.T) {
	root := t.TempDir()
	note := filepath.Join(root, "keep.md")
	original := []byte("# user data")
	if err := os.WriteFile(note, original, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenAssociationStore(filepath.Join(t.TempDir(), "knowledge.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Add("project-1", "vault-1"); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove("project-1", "vault-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get("project-1", "vault-1"); !errors.Is(err, ErrAssociationNotFound) {
		t.Fatalf("Get after removal error = %v, want ErrAssociationNotFound", err)
	}
	got, err := os.ReadFile(note)
	if err != nil {
		t.Fatalf("association removal affected Vault source: %v", err)
	}
	if string(got) != string(original) {
		t.Fatalf("Vault source changed: %q", got)
	}
}

func TestProjectVaultAssociationServiceEnforcesPersistedScopes(t *testing.T) {
	base := t.TempDir()
	projectDB, err := projectstore.Open(filepath.Join(base, "projects.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer projectDB.Close()
	vaultDB, err := vaultstore.Open(filepath.Join(base, "vaults.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer vaultDB.Close()
	associationDB, err := OpenAssociationStore(filepath.Join(base, "knowledge.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer associationDB.Close()

	project, err := projectDB.Create("Research", "")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "vault")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	writeNote(t, root, "allowed/note.md", "# allowed")
	writeNote(t, root, "private/note.md", "# private")
	vault, err := vaultDB.Register("Notes", root)
	if err != nil {
		t.Fatal(err)
	}

	service := NewService(associationDB, projectDB, vaultDB)
	association, err := service.AssociateVaultWithProject(project.ID, vault.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(association.Scopes) != 0 {
		t.Fatalf("new association unexpectedly grants scope: %#v", association.Scopes)
	}
	if _, err := service.ListProjectMarkdown(project.ID, vault.ID); !errors.Is(err, ErrScopeDenied) {
		t.Fatalf("empty allowlist listing error = %v, want ErrScopeDenied", err)
	}

	if _, err := service.SetProjectVaultScopes(project.ID, vault.ID, []string{"allowed"}); err != nil {
		t.Fatal(err)
	}
	files, err := service.ListProjectMarkdown(project.ID, vault.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].RelativePath != "allowed/note.md" {
		t.Fatalf("Project listing exceeded its scope: %#v", files)
	}
	content, err := service.ReadProjectMarkdown(project.ID, vault.ID, "allowed/note.md")
	if err != nil || content != "# allowed" {
		t.Fatalf("scoped note read = %q, %v", content, err)
	}
	if _, err := service.ReadProjectMarkdown(project.ID, vault.ID, "private/note.md"); !errors.Is(err, ErrScopeDenied) {
		t.Fatalf("out-of-scope note read error = %v, want ErrScopeDenied", err)
	}

	if _, err := projectDB.Archive(project.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.RemoveVaultFromProject(project.ID, vault.ID); err != nil {
		t.Fatalf("detaching a Vault from an archived Project should be allowed: %v", err)
	}
	if linked, err := associationDB.HasVaultAssociations(vault.ID); err != nil || linked {
		t.Fatalf("Vault association should be removed: linked=%v err=%v", linked, err)
	}
}

func TestVaultCanBeSharedAcrossProjectsWithIndependentScopes(t *testing.T) {
	store, err := OpenAssociationStore(filepath.Join(t.TempDir(), "knowledge.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if _, err := store.Add("project-a", "vault-shared"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add("project-b", "vault-shared"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetScopes("project-a", "vault-shared", []string{"alpha"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetScopes("project-b", "vault-shared", []string{"beta"}); err != nil {
		t.Fatal(err)
	}

	projectAItems, err := store.ListForProject("project-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(projectAItems) != 1 || len(projectAItems[0].Scopes) != 1 || projectAItems[0].Scopes[0] != "alpha" {
		t.Fatalf("Project association listing returned unexpected scopes: %#v", projectAItems)
	}

	a, err := store.Get("project-a", "vault-shared")
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.Get("project-b", "vault-shared")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Scopes) != 1 || a.Scopes[0] != "alpha" {
		t.Fatalf("Project A scopes = %#v", a.Scopes)
	}
	if len(b.Scopes) != 1 || b.Scopes[0] != "beta" {
		t.Fatalf("Project B scopes = %#v", b.Scopes)
	}

	projectLinked, err := store.HasProjectAssociations("project-a")
	if err != nil || !projectLinked {
		t.Fatalf("Project association check = %v, %v; want true", projectLinked, err)
	}
	vaultLinked, err := store.HasVaultAssociations("vault-shared")
	if err != nil || !vaultLinked {
		t.Fatalf("Vault association check = %v, %v; want true", vaultLinked, err)
	}

	if err := store.Remove("project-a", "vault-shared"); err != nil {
		t.Fatal(err)
	}
	projectLinked, err = store.HasProjectAssociations("project-a")
	if err != nil || projectLinked {
		t.Fatalf("Project A should no longer have associations: %v, %v", projectLinked, err)
	}
	vaultLinked, err = store.HasVaultAssociations("vault-shared")
	if err != nil || !vaultLinked {
		t.Fatalf("Vault should remain associated with Project B: %v, %v", vaultLinked, err)
	}
}
