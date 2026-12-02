package toolregistry

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPermissionStoreDefaultsToDenyAndPersistsPerAgentGrants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool-permissions.json")
	store, err := OpenPermissionStore(path)
	if err != nil { t.Fatal(err) }
	allowed, err := store.Allowed("agent-a", "text.echo")
	if err != nil { t.Fatal(err) }
	if allowed { t.Fatal("tools must be denied by default") }
	if err := store.SetAllowed("agent-a", "text.echo", true); err != nil { t.Fatal(err) }
	allowed, err = store.Allowed("agent-a", "text.echo")
	if err != nil || !allowed { t.Fatalf("expected agent-a grant, got %v, %v", allowed, err) }
	allowed, err = store.Allowed("agent-b", "text.echo")
	if err != nil || allowed { t.Fatalf("agent-a grant leaked to agent-b: %v, %v", allowed, err) }

	reopened, err := OpenPermissionStore(path)
	if err != nil { t.Fatal(err) }
	allowed, err = reopened.Allowed("agent-a", "text.echo")
	if err != nil || !allowed { t.Fatalf("grant did not persist: %v, %v", allowed, err) }
	if err := reopened.SetAllowed("agent-a", "text.echo", false); err != nil { t.Fatal(err) }
	allowed, err = reopened.Allowed("agent-a", "text.echo")
	if err != nil || allowed { t.Fatalf("revoked grant remains active: %v, %v", allowed, err) }
}

func TestPermissionStoreRejectsMalformedOrUnsupportedDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool-permissions.json")
	if err := os.WriteFile(path, []byte(`{"version":99,"agents":{}}`), 0o600); err != nil { t.Fatal(err) }
	if _, err := OpenPermissionStore(path); err == nil {
		t.Fatal("unsupported permission schema should fail closed")
	}
	if !errors.Is(os.ErrNotExist, os.ErrNotExist) { t.Fatal("unreachable") }
}
