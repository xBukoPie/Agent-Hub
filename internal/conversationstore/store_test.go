package conversationstore

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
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

func TestRenameConversationPersistsTitle(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	saved, err := store.SaveExchange("", "provider-a", "model-a", "Hello", "Hi", 1, 1, time.Now())
	if err != nil { t.Fatal(err) }
	renamed, err := store.Rename(saved.ID, "Project planning")
	if err != nil { t.Fatal(err) }
	if renamed.Title != "Project planning" || len(renamed.Messages) != 2 { t.Fatalf("renamed conversation = %#v", renamed) }
	if _, err := store.Rename(saved.ID, "   "); err == nil { t.Fatal("empty title should be rejected") }
	if _, err := store.Rename(saved.ID, strings.Repeat("x", 121)); err == nil { t.Fatal("overlong title should be rejected") }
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


func TestStorePersistsMediaAssetReferencesWithoutEmbeddingBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conversations.db")
	store, err := Open(path)
	if err != nil { t.Fatal(err) }
	createdAt := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	asset := MediaAssetReference{
		ID: "0123456789abcdef0123456789abcdef",
		Name: "meeting-recording.mp3",
		MIMEType: "audio/mpeg",
		Kind: "audio",
		SizeBytes: 4096,
		SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		CreatedAt: createdAt,
	}
	saved, err := store.SaveExchangeWithMediaAssets("", "provider-a", "audio-model", "Summarize this recording.", "A summary.", nil, []MediaAssetReference{asset}, 10, 20, createdAt)
	if err != nil { t.Fatal(err) }
	if len(saved.Messages) != 2 || len(saved.Messages[0].MediaAssets) != 1 {
		t.Fatalf("saved media references = %#v", saved.Messages)
	}
	got := saved.Messages[0].MediaAssets[0]
	if got != asset { t.Fatalf("saved media reference = %#v, want %#v", got, asset) }
	if len(saved.Messages[0].Attachments) != 0 {
		t.Fatalf("media reference unexpectedly changed image attachments: %#v", saved.Messages[0].Attachments)
	}
	id := saved.ID
	if err := store.Close(); err != nil { t.Fatal(err) }

	reopened, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	loaded, err := reopened.Get(id)
	if err != nil { t.Fatal(err) }
	if len(loaded.Messages[0].MediaAssets) != 1 || loaded.Messages[0].MediaAssets[0] != asset {
		t.Fatalf("reloaded media references = %#v, want %#v", loaded.Messages[0].MediaAssets, asset)
	}
}

func TestStoreMigratesLegacyMessagesAndPreservesImageAttachments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-images.db")
	db, err := sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	_, err = db.Exec(`CREATE TABLE conversations (
		id TEXT PRIMARY KEY, title TEXT NOT NULL, created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL, provider_id TEXT NOT NULL DEFAULT '',
		model_id TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil { t.Fatal(err) }
	_, err = db.Exec(`INSERT INTO conversations(id,title,created_at,updated_at)
		VALUES('legacy-image','Legacy image','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`)
	if err != nil { t.Fatal(err) }
	_, err = db.Exec(`CREATE TABLE messages (
		id TEXT PRIMARY KEY, conversation_id TEXT NOT NULL,
		role TEXT NOT NULL CHECK(role IN ('user','assistant','system')),
		content TEXT NOT NULL, created_at TEXT NOT NULL,
		provider_id TEXT NOT NULL DEFAULT '', model_id TEXT NOT NULL DEFAULT '',
		input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
		attachments_json TEXT NOT NULL DEFAULT '[]',
		FOREIGN KEY(conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
	)`)
	if err != nil { t.Fatal(err) }
	imageJSON := `[{"name":"old.png","mimeType":"image/png","dataUrl":"data:image/png;base64,aGVsbG8="}]`
	_, err = db.Exec(`INSERT INTO messages(id,conversation_id,role,content,created_at,attachments_json)
		VALUES('legacy-user','legacy-image','user','Look at this','2026-01-01T00:00:00Z',?)`, imageJSON)
	if err != nil { t.Fatal(err) }
	if err := db.Close(); err != nil { t.Fatal(err) }

	store, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	loaded, err := store.Get("legacy-image")
	if err != nil { t.Fatal(err) }
	if len(loaded.Messages) != 1 || len(loaded.Messages[0].Attachments) != 1 {
		t.Fatalf("legacy image attachments lost during migration: %#v", loaded.Messages)
	}
	if loaded.Messages[0].Attachments[0].DataURL != "data:image/png;base64,aGVsbG8=" {
		t.Fatalf("legacy image data changed: %#v", loaded.Messages[0].Attachments[0])
	}
	if len(loaded.Messages[0].MediaAssets) != 0 {
		t.Fatalf("legacy message unexpectedly has media references: %#v", loaded.Messages[0].MediaAssets)
	}
}
