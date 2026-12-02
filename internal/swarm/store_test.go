package swarm

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestStoreSaveListGetAndDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "swarms.json")
	store, err := Open(path)
	if err != nil { t.Fatalf("Open() error = %v", err) }
	definition := validDefinition()
	if _, err := store.Save(definition); err != nil { t.Fatalf("Save() error = %v", err) }
	got, err := store.Get(definition.ID)
	if err != nil { t.Fatalf("Get() error = %v", err) }
	if !reflect.DeepEqual(got, definition) { t.Fatalf("Get() = %#v, want %#v", got, definition) }
	items, err := store.List()
	if err != nil { t.Fatalf("List() error = %v", err) }
	if len(items) != 1 || items[0].ID != definition.ID { t.Fatalf("List() = %#v", items) }
	if err := store.Delete(definition.ID); err != nil { t.Fatalf("Delete() error = %v", err) }
	if _, err := store.Get(definition.ID); err != ErrNotFound { t.Fatalf("Get() error = %v, want ErrNotFound", err) }
}

func TestStoreRejectsMalformedAndUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "swarms.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":1,"definitions":[],"unexpected":true}`), 0o600); err != nil { t.Fatal(err) }
	store, err := Open(path)
	if err == nil || store != nil { t.Fatal("Open() should reject unknown fields") }
}

func TestStoreUsesRestrictiveFilePermissions(t *testing.T) {
	// Windows does not expose Unix permission bits through FileMode.Perm.
	// The store still requests 0600 when creating its temporary file, but
	// this Unix-mode assertion is only meaningful on Unix-like platforms.
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not report Unix file permission bits")
	}

	path := filepath.Join(t.TempDir(), "swarms.json")
	store, err := Open(path)
	if err != nil { t.Fatal(err) }
	if _, err := store.Save(validDefinition()); err != nil { t.Fatal(err) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if info.Mode().Perm() != 0o600 { t.Fatalf("permissions = %o, want 600", info.Mode().Perm()) }
}
