package knowledge

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchProjectKnowledgeReturnsScopedCitedExcerpts(t *testing.T) {
	service, _, projectID, vaultID, root := newIndexTestService(t)
	writeNote(t, root, "allowed/architecture.md", "# Retrieval Architecture\nThe local retrieval engine uses bounded excerpts and source citations.\nIt must preserve Project scopes.")
	writeNote(t, root, "allowed/other.md", "# Other\nThis note mentions retrieval but not the remaining phrase.")
	writeNote(t, root, "private/secret.md", "# Private\nThe local retrieval engine contains secret material.")
	if _, err := service.SetProjectVaultScopes(projectID, vaultID, []string{"allowed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.IndexProjectVault(projectID, vaultID); err != nil {
		t.Fatal(err)
	}

	response, err := service.SearchProjectKnowledge(projectID, "local retrieval citations", 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Results) != 1 {
		t.Fatalf("search returned %d results, want one: %#v", len(response.Results), response.Results)
	}
	result := response.Results[0]
	if result.VaultID != vaultID || result.RelativePath != "allowed/architecture.md" {
		t.Fatalf("search source = %#v", result)
	}
	if result.Heading != "Retrieval Architecture" || result.StartLine != 1 {
		t.Fatalf("search source location = %#v", result)
	}
	if result.Excerpt == "" || len(result.Excerpt) > MaxKnowledgeExcerptBytes {
		t.Fatalf("search excerpt length = %d", len(result.Excerpt))
	}
	if strings.Contains(result.Excerpt, "secret material") {
		t.Fatal("search exposed content outside the saved Project scope")
	}
}

func TestSearchProjectKnowledgeDoesNotReturnStaleSourceContent(t *testing.T) {
	service, _, projectID, vaultID, root := newIndexTestService(t)
	path := filepath.Join(root, "notes", "source.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Original\nneedle phrase"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetProjectVaultScopes(projectID, vaultID, []string{"notes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.IndexProjectVault(projectID, vaultID); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("# Changed\nreplacement content"), 0o600); err != nil {
		t.Fatal(err)
	}
	response, err := service.SearchProjectKnowledge(projectID, "needle phrase", 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Results) != 0 || response.StaleEntries == 0 {
		t.Fatalf("stale index content was returned: %#v", response)
	}
}

func TestSearchProjectKnowledgeSkipsDeletedAndNewlyDisallowedNotes(t *testing.T) {
	service, _, projectID, vaultID, root := newIndexTestService(t)
	writeNote(t, root, "notes/keep.md", "# Keep\nneedle phrase")
	writeNote(t, root, "notes/delete.md", "# Delete\nneedle phrase")
	writeNote(t, root, "private/secret.md", "# Secret\nneedle phrase")
	if _, err := service.SetProjectVaultScopes(projectID, vaultID, []string{"notes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.IndexProjectVault(projectID, vaultID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "notes", "delete.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetProjectVaultScopes(projectID, vaultID, []string{"notes/keep.md"}); err != nil {
		t.Fatal(err)
	}
	// Scope updates invalidate the index entirely; old cached text must not survive.
	response, err := service.SearchProjectKnowledge(projectID, "needle phrase", 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Results) != 0 {
		t.Fatalf("search returned results after scope change invalidated index: %#v", response.Results)
	}
}

func TestSearchProjectKnowledgeValidatesAndBoundsQuery(t *testing.T) {
	service, _, projectID, _, _ := newIndexTestService(t)
	if _, err := service.SearchProjectKnowledge(projectID, "   ", 8); !errors.Is(err, ErrSearchQueryRequired) {
		t.Fatalf("empty query error = %v", err)
	}
	if _, err := service.SearchProjectKnowledge(projectID, "one two three four five six seven eight nine", 8); !errors.Is(err, ErrSearchTooManyTerms) {
		t.Fatalf("too many terms error = %v", err)
	}
	if _, err := service.SearchProjectKnowledge(projectID, string(make([]rune, 257)), 8); !errors.Is(err, ErrSearchQueryTooLong) {
		t.Fatalf("long query error = %v", err)
	}
}

func TestSearchProjectKnowledgeClampsResultLimit(t *testing.T) {
	service, _, projectID, vaultID, root := newIndexTestService(t)
	for i := 0; i < 25; i++ {
		writeNote(t, root, filepath.Join("notes", filepath.Base(filepath.Join("note", string(rune('a'+i))+".md"))), "# Searchable\ncommonterm")
	}
	if _, err := service.SetProjectVaultScopes(projectID, vaultID, []string{"notes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.IndexProjectVault(projectID, vaultID); err != nil {
		t.Fatal(err)
	}
	response, err := service.SearchProjectKnowledge(projectID, "commonterm", 999)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Results) != MaxKnowledgeSearchResults {
		t.Fatalf("result count = %d, want max %d", len(response.Results), MaxKnowledgeSearchResults)
	}
}
