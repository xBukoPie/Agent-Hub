package conversationstore

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xBukoPie/Agent-Hub/internal/modelrouter"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("conversation not found")

type Attachment struct {
	Name string `json:"name"`
	MIMEType string `json:"mimeType"`
	DataURL string `json:"dataUrl"`
}

// MediaAssetReference contains metadata and a local asset ID, never media bytes.
type MediaAssetReference struct {
	ID string `json:"id"`
	Name string `json:"name"`
	MIMEType string `json:"mimeType"`
	Kind string `json:"kind"`
	SizeBytes int64 `json:"sizeBytes"`
	SHA256 string `json:"sha256"`
	CreatedAt time.Time `json:"createdAt"`
}

type Message struct {
	ID string `json:"id"`
	Role string `json:"role"`
	Content string `json:"content"`
	Attachments []Attachment `json:"attachments,omitempty"`
	MediaAssets []MediaAssetReference `json:"mediaAssets,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	ProviderID string `json:"providerId,omitempty"`
	ModelID string `json:"modelId,omitempty"`
	InputTokens int `json:"inputTokens,omitempty"`
	OutputTokens int `json:"outputTokens,omitempty"`
}

type Conversation struct {
	ID string `json:"id"`
	Title string `json:"title"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	ProviderID string `json:"providerId,omitempty"`
	ModelID string `json:"modelId,omitempty"`
	RoutingPreference modelrouter.Preference `json:"routingPreference,omitempty"`
	Messages []Message `json:"messages"`
}

type Summary struct {
	ID string `json:"id"`
	Title string `json:"title"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	ProviderID string `json:"providerId,omitempty"`
	ModelID string `json:"modelId,omitempty"`
	RoutingPreference modelrouter.Preference `json:"routingPreference,omitempty"`
}

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("conversation database path is required")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create conversation directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open conversation database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	fail := func(err error) (*Store, error) {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fail(fmt.Errorf("enable conversation foreign keys: %w", err))
	}
	if _, err := db.Exec(`PRAGMA journal_mode = WAL`); err != nil {
		return fail(fmt.Errorf("enable conversation write-ahead log: %w", err))
	}
	if _, err := db.Exec(`PRAGMA synchronous = FULL`); err != nil {
		return fail(fmt.Errorf("configure conversation durability: %w", err))
	}
	statements := []string{
		`CREATE TABLE IF NOT EXISTS conversations (
			id TEXT PRIMARY KEY, title TEXT NOT NULL, created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL, provider_id TEXT NOT NULL DEFAULT '',
			model_id TEXT NOT NULL DEFAULT '',
			routing_preference TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_conversations_updated ON conversations(updated_at DESC)`,
		`CREATE TABLE IF NOT EXISTS messages (
			id TEXT PRIMARY KEY, conversation_id TEXT NOT NULL,
			role TEXT NOT NULL CHECK(role IN ('user','assistant','system')),
			content TEXT NOT NULL, created_at TEXT NOT NULL,
			provider_id TEXT NOT NULL DEFAULT '', model_id TEXT NOT NULL DEFAULT '',
			input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
			attachments_json TEXT NOT NULL DEFAULT '[]',
			media_assets_json TEXT NOT NULL DEFAULT '[]',
			FOREIGN KEY(conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_conversation ON messages(conversation_id, created_at)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return fail(fmt.Errorf("initialize conversation database: %w", err))
		}
	}
	if err := ensureRoutingPreferenceColumn(db); err != nil {
		return fail(fmt.Errorf("migrate conversation routing preference: %w", err))
	}
	if err := ensureMessageAttachmentsColumn(db); err != nil {
		return fail(fmt.Errorf("migrate message attachments: %w", err))
	}
	if err := ensureMessageMediaAssetsColumn(db); err != nil {
		return fail(fmt.Errorf("migrate message media assets: %w", err))
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fail(fmt.Errorf("restrict conversation database permissions: %w", err))
	}
	return &Store{db: db}, nil
}


func ensureRoutingPreferenceColumn(db *sql.DB) error {
	rows, err := db.Query("PRAGMA table_info(conversations)")
	if err != nil { return err }
	defer rows.Close()
	found := false
	for rows.Next() {
		var cid int
		var name, dataType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil { return err }
		if name == "routing_preference" { found = true }
	}
	if err := rows.Err(); err != nil { return err }
	if err := rows.Close(); err != nil { return err }
	if !found {
		_, err = db.Exec("ALTER TABLE conversations ADD COLUMN routing_preference TEXT NOT NULL DEFAULT ''")
	}
	return err
}

func ensureMessageAttachmentsColumn(db *sql.DB) error {
	rows, err := db.Query("PRAGMA table_info(messages)")
	if err != nil { return err }
	found := false
	for rows.Next() {
		var cid int
		var name, dataType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil { _ = rows.Close(); return err }
		if name == "attachments_json" { found = true }
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }
	if !found { _, err = db.Exec("ALTER TABLE messages ADD COLUMN attachments_json TEXT NOT NULL DEFAULT '[]'") }
	return err
}


func ensureMessageMediaAssetsColumn(db *sql.DB) error {
	rows, err := db.Query("PRAGMA table_info(messages)")
	if err != nil { return err }
	found := false
	for rows.Next() {
		var cid int
		var name, dataType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil { _ = rows.Close(); return err }
		if name == "media_assets_json" { found = true }
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }
	if !found { _, err = db.Exec("ALTER TABLE messages ADD COLUMN media_assets_json TEXT NOT NULL DEFAULT '[]'") }
	return err
}

// SetRoutingPreference stores a conversation-level override. An empty value
// clears the override and restores inheritance from the global setting.
func (s *Store) SetRoutingPreference(id string, preference modelrouter.Preference) (Conversation, error) {
	id = strings.TrimSpace(id)
	if id == "" { return Conversation{}, ErrNotFound }
	if preference != "" {
		if err := modelrouter.ValidatePreference(preference); err != nil { return Conversation{}, err }
	}
	updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := s.db.Exec("UPDATE conversations SET routing_preference = ?, updated_at = ? WHERE id = ?", string(preference), updatedAt, id)
	if err != nil { return Conversation{}, fmt.Errorf("update conversation routing preference: %w", err) }
	count, err := result.RowsAffected()
	if err != nil { return Conversation{}, err }
	if count == 0 { return Conversation{}, ErrNotFound }
	return s.Get(id)
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) List(limit int) ([]Summary, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT id,title,created_at,updated_at,provider_id,model_id,routing_preference
		FROM conversations ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list conversations: %w", err)
	}
	defer rows.Close()
	result := make([]Summary, 0)
	for rows.Next() {
		var item Summary
		var created, updated string
		if err := rows.Scan(&item.ID, &item.Title, &created, &updated, &item.ProviderID, &item.ModelID, &item.RoutingPreference); err != nil {
			return nil, err
		}
		item.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil { return nil, err }
		item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
		if err != nil { return nil, err }
		result = append(result, item)
	}
	return result, rows.Err()
}

// Exists checks for a conversation without loading its messages or attachments.
func (s *Store) Exists(id string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, nil
	}
	var found int
	err := s.db.QueryRow("SELECT 1 FROM conversations WHERE id = ?", id).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check conversation existence: %w", err)
	}
	return true, nil
}

func (s *Store) Get(id string) (Conversation, error) {
	id = strings.TrimSpace(id)
	if id == "" { return Conversation{}, ErrNotFound }
	var item Conversation
	var created, updated string
	err := s.db.QueryRow(`SELECT id,title,created_at,updated_at,provider_id,model_id,routing_preference
		FROM conversations WHERE id = ?`, id).Scan(&item.ID, &item.Title, &created, &updated, &item.ProviderID, &item.ModelID, &item.RoutingPreference)
	if errors.Is(err, sql.ErrNoRows) { return Conversation{}, ErrNotFound }
	if err != nil { return Conversation{}, fmt.Errorf("load conversation: %w", err) }
	item.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil { return Conversation{}, err }
	item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	if err != nil { return Conversation{}, err }
	rows, err := s.db.Query(`SELECT id,role,content,created_at,provider_id,model_id,input_tokens,output_tokens,attachments_json,media_assets_json
		FROM messages WHERE conversation_id = ? ORDER BY rowid ASC`, id)
	if err != nil { return Conversation{}, fmt.Errorf("load conversation messages: %w", err) }
	defer rows.Close()
	item.Messages = make([]Message, 0)
	for rows.Next() {
		var message Message
		var at, attachmentsJSON, mediaAssetsJSON string
		if err := rows.Scan(&message.ID,&message.Role,&message.Content,&at,&message.ProviderID,&message.ModelID,&message.InputTokens,&message.OutputTokens,&attachmentsJSON,&mediaAssetsJSON); err != nil {
			return Conversation{}, err
		}
		if err := json.Unmarshal([]byte(attachmentsJSON), &message.Attachments); err != nil { return Conversation{}, fmt.Errorf("decode message attachments: %w", err) }
		if err := json.Unmarshal([]byte(mediaAssetsJSON), &message.MediaAssets); err != nil { return Conversation{}, fmt.Errorf("decode message media asset references: %w", err) }
		message.CreatedAt, err = time.Parse(time.RFC3339Nano, at)
		if err != nil { return Conversation{}, err }
		item.Messages = append(item.Messages, message)
	}
	return item, rows.Err()
}

// SaveExchange stores a completed user/assistant exchange atomically. A failed
// provider call is not written as a completed conversation turn.
func (s *Store) SaveExchange(conversationID, providerID, modelID, userText, assistantText string, inputTokens, outputTokens int, now time.Time) (Conversation, error) {
	return s.SaveExchangeWithAttachments(conversationID, providerID, modelID, userText, assistantText, nil, inputTokens, outputTokens, now)
}

func (s *Store) SaveExchangeWithAttachments(conversationID, providerID, modelID, userText, assistantText string, attachments []Attachment, inputTokens, outputTokens int, now time.Time) (Conversation, error) {
	return s.SaveExchangeWithMediaAssets(conversationID, providerID, modelID, userText, assistantText, attachments, nil, inputTokens, outputTokens, now)
}

// SaveExchangeWithMediaAssets persists media references atomically; original
// media bytes remain exclusively in the separate local media asset store.
func (s *Store) SaveExchangeWithMediaAssets(conversationID, providerID, modelID, userText, assistantText string, attachments []Attachment, mediaAssets []MediaAssetReference, inputTokens, outputTokens int, now time.Time) (Conversation, error) {
	userText = strings.TrimSpace(userText)
	if (userText == "" && len(attachments) == 0 && len(mediaAssets) == 0) || strings.TrimSpace(assistantText) == "" {
		return Conversation{}, errors.New("a user message with text or attachments and an assistant response are required")
	}
	if err := validateMediaAssetReferences(mediaAssets); err != nil { return Conversation{}, err }
	if len(userText) > 1_000_000 || len(assistantText) > 2_000_000 {
		return Conversation{}, errors.New("conversation message exceeds the supported size")
	}
	if now.IsZero() { now = time.Now().UTC() } else { now = now.UTC() }
	if conversationID == "" {
		var err error
		conversationID, err = newID()
		if err != nil { return Conversation{}, err }
	}
	userID, err := newID()
	if err != nil { return Conversation{}, err }
	assistantID, err := newID()
	if err != nil { return Conversation{}, err }
	attachmentsJSON, err := json.Marshal(attachments)
	if err != nil { return Conversation{}, fmt.Errorf("encode message attachments: %w", err) }
	mediaAssetsJSON, err := json.Marshal(mediaAssets)
	if err != nil { return Conversation{}, fmt.Errorf("encode message media asset references: %w", err) }
	stamp := now.Format(time.RFC3339Nano)
	title := makeTitle(userText)
	if title == "" && len(attachments) > 0 { title = "Image message" }
	if title == "" && len(mediaAssets) > 0 { title = "Media message" }
	tx, err := s.db.Begin()
	if err != nil { return Conversation{}, err }
	defer tx.Rollback()
	var exists int
	err = tx.QueryRow(`SELECT 1 FROM conversations WHERE id = ?`, conversationID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.Exec(`INSERT INTO conversations(id,title,created_at,updated_at,provider_id,model_id)
			VALUES(?,?,?,?,?,?)`, conversationID,title,stamp,stamp,providerID,modelID)
	} else if err == nil {
		_, err = tx.Exec(`UPDATE conversations SET updated_at=?,provider_id=?,model_id=? WHERE id=?`,stamp,providerID,modelID,conversationID)
	}
	if err != nil { return Conversation{}, fmt.Errorf("save conversation metadata: %w", err) }
	_, err = tx.Exec(`INSERT INTO messages(id,conversation_id,role,content,created_at,provider_id,model_id,input_tokens,output_tokens,attachments_json,media_assets_json)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`,userID,conversationID,"user",userText,stamp,providerID,modelID,0,0,string(attachmentsJSON),string(mediaAssetsJSON))
	if err != nil { return Conversation{}, fmt.Errorf("save user message: %w", err) }
	_, err = tx.Exec(`INSERT INTO messages(id,conversation_id,role,content,created_at,provider_id,model_id,input_tokens,output_tokens,attachments_json,media_assets_json)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`,assistantID,conversationID,"assistant",assistantText,stamp,providerID,modelID,inputTokens,outputTokens,"[]","[]")
	if err != nil { return Conversation{}, fmt.Errorf("save assistant message: %w", err) }
	if err := tx.Commit(); err != nil { return Conversation{}, fmt.Errorf("commit conversation exchange: %w", err) }
	return s.Get(conversationID)
}

// Rename updates only the conversation title; message history remains unchanged.
func (s *Store) Rename(id, title string) (Conversation, error) {
	id = strings.TrimSpace(id)
	title = strings.TrimSpace(title)
	if id == "" { return Conversation{}, ErrNotFound }
	if title == "" { return Conversation{}, errors.New("conversation title is required") }
	if utf8.RuneCountInString(title) > 120 { return Conversation{}, errors.New("conversation title must be 120 characters or fewer") }
	result, err := s.db.Exec("UPDATE conversations SET title = ?, updated_at = ? WHERE id = ?", title, time.Now().UTC().Format(time.RFC3339Nano), id)
	if err != nil { return Conversation{}, fmt.Errorf("rename conversation: %w", err) }
	count, err := result.RowsAffected()
	if err != nil { return Conversation{}, err }
	if count == 0 { return Conversation{}, ErrNotFound }
	return s.Get(id)
}

func (s *Store) Delete(id string) error {
	result, err := s.db.Exec(`DELETE FROM conversations WHERE id = ?`, strings.TrimSpace(id))
	if err != nil { return fmt.Errorf("delete conversation: %w", err) }
	count, err := result.RowsAffected()
	if err != nil { return err }
	if count == 0 { return ErrNotFound }
	return nil
}

// HasMediaAssetReference reports whether any saved message retains an asset.
// It intentionally checks persisted references before allowing local deletion.
func (s *Store) HasMediaAssetReference(id string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, errors.New("media asset ID is required")
	}
	rows, err := s.db.Query("SELECT media_assets_json FROM messages")
	if err != nil {
		return false, fmt.Errorf("check media asset references: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var encoded string
		if err := rows.Scan(&encoded); err != nil {
			return false, err
		}
		var references []MediaAssetReference
		if err := json.Unmarshal([]byte(encoded), &references); err != nil {
			return false, fmt.Errorf("decode media asset references: %w", err)
		}
		for _, reference := range references {
			if reference.ID == id {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}


func validateMediaAssetReferences(assets []MediaAssetReference) error {
	seen := make(map[string]struct{}, len(assets))
	for _, asset := range assets {
		if len(asset.ID) != 32 || strings.ToLower(asset.ID) != asset.ID {
			return errors.New("media asset reference has an invalid ID")
		}
		idBytes, err := hex.DecodeString(asset.ID)
		if err != nil || len(idBytes) != 16 { return errors.New("media asset reference has an invalid ID") }
		if _, exists := seen[asset.ID]; exists { return errors.New("media asset references must have unique IDs") }
		seen[asset.ID] = struct{}{}
		if strings.TrimSpace(asset.Name) == "" || strings.TrimSpace(asset.MIMEType) == "" ||
			(asset.Kind != "audio" && asset.Kind != "video") || asset.SizeBytes <= 0 ||
			len(asset.SHA256) != 64 || asset.CreatedAt.IsZero() {
			return errors.New("media asset reference metadata is incomplete")
		}
		digest, err := hex.DecodeString(asset.SHA256)
		if err != nil || len(digest) != 32 { return errors.New("media asset reference has an invalid checksum") }
	}
	return nil
}

func makeTitle(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) > 64 { return string(runes[:61]) + "..." }
	return value
}

func newID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil { return "", fmt.Errorf("generate conversation ID: %w", err) }
	return hex.EncodeToString(bytes[:]), nil
}
