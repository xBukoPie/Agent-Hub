package conversationstore

import (
	"database/sql"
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

func TestOpenMigratesLegacyConversationTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	_, err = db.Exec(`CREATE TABLE conversations (
		id TEXT PRIMARY KEY, title TEXT NOT NULL, created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL, provider_id TEXT NOT NULL DEFAULT '',
		model_id TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil { t.Fatal(err) }
	_, err = db.Exec(`INSERT INTO conversations(id,title,created_at,updated_at,provider_id,model_id)
		VALUES('legacy','Legacy','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z','','')`)
	if err != nil { t.Fatal(err) }
	_, err = db.Exec(`CREATE TABLE messages (
		id TEXT PRIMARY KEY, conversation_id TEXT NOT NULL,
		role TEXT NOT NULL CHECK(role IN ('user','assistant','system')),
		content TEXT NOT NULL, created_at TEXT NOT NULL,
		provider_id TEXT NOT NULL DEFAULT '', model_id TEXT NOT NULL DEFAULT '',
		input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
		FOREIGN KEY(conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
	)`)
	if err != nil { t.Fatal(err) }
	_, err = db.Exec(`INSERT INTO messages(id,conversation_id,role,content,created_at)
		VALUES('legacy-message','legacy','user','Existing text','2026-01-01T00:00:00Z')`)
	if err != nil { t.Fatal(err) }
	if err := db.Close(); err != nil { t.Fatal(err) }

	store, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	got, err := store.Get("legacy")
	if err != nil { t.Fatal(err) }
	if got.RoutingPreference != "" { t.Fatalf("legacy override = %q, want inherited default", got.RoutingPreference) }
	if len(got.Messages) != 1 || got.Messages[0].Content != "Existing text" || len(got.Messages[0].Attachments) != 0 { t.Fatalf("legacy messages after attachment migration = %#v", got.Messages) }
}


func TestStorePersistsImageAttachments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conversations.db")
	store, err := Open(path)
	if err != nil { t.Fatal(err) }
	attachment := Attachment{Name:"sample.png", MIMEType:"image/png", DataURL:"data:image/png;base64,aGVsbG8="}
	saved, err := store.SaveExchangeWithAttachments("", "provider-a", "vision-model", "", "Image received.", []Attachment{attachment}, 12, 4, time.Now().UTC())
	if err != nil { t.Fatal(err) }
	if len(saved.Messages) != 2 || len(saved.Messages[0].Attachments) != 1 || saved.Messages[0].Attachments[0].DataURL != attachment.DataURL {
		t.Fatalf("saved image attachments = %#v", saved.Messages)
	}
	id := saved.ID
	if err := store.Close(); err != nil { t.Fatal(err) }
	reopened, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	loaded, err := reopened.Get(id)
	if err != nil { t.Fatal(err) }
	if len(loaded.Messages) != 2 || len(loaded.Messages[0].Attachments) != 1 || loaded.Messages[0].Attachments[0].Name != "sample.png" {
		t.Fatalf("reloaded image attachments = %#v", loaded.Messages)
	}
}
