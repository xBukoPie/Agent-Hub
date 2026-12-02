package conversationstore

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/modelrouter"
)

func TestStorePersistsConversationAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "conversations.db")
	store, err := Open(path)
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	saved, err := store.SaveExchange("", "provider-a", "model-a", "Hello", "Hello there.", 4, 3, now)
	if err != nil { t.Fatal(err) }
	id := saved.ID
	if len(saved.Messages) != 2 || saved.Messages[0].Role != "user" || saved.Messages[1].Role != "assistant" {
		t.Fatalf("saved conversation = %#v", saved)
	}
	if err := store.Close(); err != nil { t.Fatal(err) }

	reopened, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	loaded, err := reopened.Get(id)
	if err != nil { t.Fatal(err) }
	if loaded.Title != "Hello" || len(loaded.Messages) != 2 || loaded.Messages[1].Content != "Hello there." {
		t.Fatalf("reloaded conversation = %#v", loaded)
	}
	list, err := reopened.List(10)
	if err != nil || len(list) != 1 || list[0].ID != id { t.Fatalf("list = %#v, %v", list, err) }
}

func TestDeleteConversationCascadesMessages(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	saved, err := store.SaveExchange("", "provider-a", "model-a", "Hello", "Hi", 1, 1, time.Now())
	if err != nil { t.Fatal(err) }
	if err := store.Delete(saved.ID); err != nil { t.Fatal(err) }
	if _, err := store.Get(saved.ID); !errors.Is(err, ErrNotFound) { t.Fatalf("Get() error = %v", err) }
}

func TestConversationRoutingPreferenceOverridePersistsAndClears(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	saved, err := store.SaveExchange("", "provider-a", "model-a", "Hello", "Hi", 1, 1, time.Now())
	if err != nil { t.Fatal(err) }
	updated, err := store.SetRoutingPreference(saved.ID, modelrouter.PreferenceSpeed)
	if err != nil { t.Fatal(err) }
	if updated.RoutingPreference != modelrouter.PreferenceSpeed { t.Fatalf("override = %q", updated.RoutingPreference) }
	cleared, err := store.SetRoutingPreference(saved.ID, "")
	if err != nil { t.Fatal(err) }
	if cleared.RoutingPreference != "" { t.Fatalf("cleared override = %q", cleared.RoutingPreference) }
}
