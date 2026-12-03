package projectstore

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("project not found")
	ErrMustBeArchived = errors.New("project must be archived before permanent deletion")
)

type Project struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Description string `json:"description"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`
}

type Associations struct {
	ConversationIDs []string `json:"conversationIds"`
	MediaAssetIDs []string `json:"mediaAssetIds"`
}

type Store struct { db *sql.DB }

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" { return nil, errors.New("project database path is required") }
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil { return nil, fmt.Errorf("create project database directory: %w", err) }
	db, err := sql.Open("sqlite", path)
	if err != nil { return nil, fmt.Errorf("open project database: %w", err) }
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	fail := func(err error) (*Store, error) { _ = db.Close(); return nil, err }
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil { return fail(fmt.Errorf("enable project foreign keys: %w", err)) }
	if _, err := db.Exec("PRAGMA journal_mode = WAL"); err != nil { return fail(fmt.Errorf("enable project write-ahead log: %w", err)) }
	if _, err := db.Exec("PRAGMA synchronous = FULL"); err != nil { return fail(fmt.Errorf("configure project durability: %w", err)) }
	statements := []string{
		`CREATE TABLE IF NOT EXISTS projects (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL, archived_at TEXT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_projects_updated ON projects(archived_at, updated_at DESC)`,
		`CREATE TABLE IF NOT EXISTS project_conversations (
			project_id TEXT NOT NULL, conversation_id TEXT NOT NULL,
			created_at TEXT NOT NULL, PRIMARY KEY(project_id, conversation_id),
			FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS conversation_project_contexts (
			conversation_id TEXT PRIMARY KEY, project_id TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS project_media_assets (
			project_id TEXT NOT NULL, media_asset_id TEXT NOT NULL,
			created_at TEXT NOT NULL, PRIMARY KEY(project_id, media_asset_id),
			FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
		)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil { return fail(fmt.Errorf("initialize project database: %w", err)) }
	}
	if err := os.Chmod(path, 0o600); err != nil { return fail(fmt.Errorf("restrict project database permissions: %w", err)) }
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil { return nil }
	return s.db.Close()
}

func (s *Store) Create(name, description string) (Project, error) {
	name, description, err := validateProjectFields(name, description)
	if err != nil { return Project{}, err }
	id, err := newID()
	if err != nil { return Project{}, err }
	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339Nano)
	if _, err := s.db.Exec(`INSERT INTO projects(id,name,description,created_at,updated_at) VALUES(?,?,?,?,?)`, id, name, description, stamp, stamp); err != nil {
		return Project{}, fmt.Errorf("create project: %w", err)
	}
	return s.Get(id)
}

func (s *Store) List(includeArchived bool) ([]Project, error) {
	query := `SELECT id,name,description,created_at,updated_at,archived_at FROM projects`
	if !includeArchived { query += " WHERE archived_at IS NULL" }
	query += " ORDER BY updated_at DESC, id ASC"
	rows, err := s.db.Query(query)
	if err != nil { return nil, fmt.Errorf("list projects: %w", err) }
	defer rows.Close()
	items := make([]Project, 0)
	for rows.Next() {
		item, err := scanProject(rows)
		if err != nil { return nil, err }
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) Get(id string) (Project, error) {
	id = strings.TrimSpace(id)
	if id == "" { return Project{}, ErrNotFound }
	row := s.db.QueryRow(`SELECT id,name,description,created_at,updated_at,archived_at FROM projects WHERE id = ?`, id)
	item, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) { return Project{}, ErrNotFound }
	if err != nil { return Project{}, fmt.Errorf("get project: %w", err) }
	return item, nil
}

func (s *Store) Update(id, name, description string) (Project, error) {
	id = strings.TrimSpace(id)
	if id == "" { return Project{}, ErrNotFound }
	name, description, err := validateProjectFields(name, description)
	if err != nil { return Project{}, err }
	result, err := s.db.Exec(`UPDATE projects SET name=?, description=?, updated_at=? WHERE id=?`, name, description, time.Now().UTC().Format(time.RFC3339Nano), id)
	if err != nil { return Project{}, fmt.Errorf("update project: %w", err) }
	count, err := result.RowsAffected()
	if err != nil { return Project{}, err }
	if count == 0 { return Project{}, ErrNotFound }
	return s.Get(id)
}

func (s *Store) Archive(id string) (Project, error) {
	return s.setArchived(id, true)
}

func (s *Store) Restore(id string) (Project, error) {
	return s.setArchived(id, false)
}

func (s *Store) setArchived(id string, archived bool) (Project, error) {
	id = strings.TrimSpace(id)
	if id == "" { return Project{}, ErrNotFound }
	tx, err := s.db.Begin()
	if err != nil { return Project{}, err }
	defer tx.Rollback()
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	var result sql.Result
	if archived {
		result, err = tx.Exec(`UPDATE projects SET archived_at=COALESCE(archived_at,?), updated_at=? WHERE id=?`, stamp, stamp, id)
		if err == nil {
			// Archived Projects are no longer eligible as active Chat context.
			_, err = tx.Exec("DELETE FROM conversation_project_contexts WHERE project_id=?", id)
		}
	} else {
		result, err = tx.Exec(`UPDATE projects SET archived_at=NULL, updated_at=? WHERE id=?`, stamp, id)
	}
	if err != nil { return Project{}, fmt.Errorf("change project archive state: %w", err) }
	count, err := result.RowsAffected()
	if err != nil { return Project{}, err }
	if count == 0 { return Project{}, ErrNotFound }
	if err := tx.Commit(); err != nil { return Project{}, err }
	return s.Get(id)
}

// Delete permanently removes an archived project and its association rows.
// It never deletes conversations, media assets, or their underlying data.
func (s *Store) Delete(id string) error {
	id = strings.TrimSpace(id)
	if id == "" { return ErrNotFound }
	tx, err := s.db.Begin()
	if err != nil { return err }
	defer tx.Rollback()
	var archived sql.NullString
	if err := tx.QueryRow("SELECT archived_at FROM projects WHERE id=?", id).Scan(&archived); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil { return err }
	if !archived.Valid { return ErrMustBeArchived }
	if _, err := tx.Exec("DELETE FROM projects WHERE id=?", id); err != nil { return fmt.Errorf("delete project: %w", err) }
	return tx.Commit()
}

func (s *Store) AddConversation(projectID, conversationID string) error {
	return s.addAssociation("project_conversations", "conversation_id", projectID, conversationID)
}

// SetConversationProjectContext stores one active Project context per conversation.
// Conversation membership remains many-to-many; changing context does not unlink older associations.
func (s *Store) SetConversationProjectContext(projectID, conversationID string) error {
	projectID, conversationID = strings.TrimSpace(projectID), strings.TrimSpace(conversationID)
	if conversationID == "" { return errors.New("conversation ID is required") }
	tx, err := s.db.Begin()
	if err != nil { return err }
	defer tx.Rollback()
	if projectID == "" {
		if _, err := tx.Exec("DELETE FROM conversation_project_contexts WHERE conversation_id=?", conversationID); err != nil { return err }
		return tx.Commit()
	}
	var archived sql.NullString
	if err := tx.QueryRow("SELECT archived_at FROM projects WHERE id=?", projectID).Scan(&archived); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil { return err }
	if archived.Valid { return errors.New("restore the project before selecting it as Chat context") }
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.Exec(`INSERT INTO project_conversations(project_id,conversation_id,created_at) VALUES(?,?,?) ON CONFLICT(project_id,conversation_id) DO NOTHING`, projectID, conversationID, stamp); err != nil {
		return fmt.Errorf("associate conversation with Project: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO conversation_project_contexts(conversation_id,project_id,updated_at) VALUES(?,?,?) ON CONFLICT(conversation_id) DO UPDATE SET project_id=excluded.project_id,updated_at=excluded.updated_at`, conversationID, projectID, stamp); err != nil {
		return fmt.Errorf("save conversation Project context: %w", err)
	}
	return tx.Commit()
}

func (s *Store) ConversationProjectContext(conversationID string) (string, error) {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" { return "", errors.New("conversation ID is required") }
	var projectID string
	err := s.db.QueryRow("SELECT project_id FROM conversation_project_contexts WHERE conversation_id=?", conversationID).Scan(&projectID)
	if errors.Is(err, sql.ErrNoRows) { return "", nil }
	if err != nil { return "", fmt.Errorf("load conversation Project context: %w", err) }
	return projectID, nil
}

// RemoveConversationReferences removes all Project links and active context for a deleted conversation.
func (s *Store) RemoveConversationReferences(conversationID string) error {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" { return errors.New("conversation ID is required") }
	tx, err := s.db.Begin()
	if err != nil { return err }
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM conversation_project_contexts WHERE conversation_id=?", conversationID); err != nil {
		return fmt.Errorf("remove deleted conversation Project context: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM project_conversations WHERE conversation_id=?", conversationID); err != nil {
		return fmt.Errorf("remove deleted conversation Project links: %w", err)
	}
	return tx.Commit()
}

// RemoveMediaAssetReferences removes all Project links for a deleted media asset.
func (s *Store) RemoveMediaAssetReferences(assetID string) error {
	assetID = strings.TrimSpace(assetID)
	if assetID == "" { return errors.New("media asset ID is required") }
	if _, err := s.db.Exec("DELETE FROM project_media_assets WHERE media_asset_id=?", assetID); err != nil {
		return fmt.Errorf("remove deleted media asset Project links: %w", err)
	}
	return nil
}

func (s *Store) RemoveConversation(projectID, conversationID string) error {
	projectID, conversationID = strings.TrimSpace(projectID), strings.TrimSpace(conversationID)
	if projectID == "" || conversationID == "" { return errors.New("project and conversation IDs are required") }
	if _, err := s.Get(projectID); err != nil { return err }
	var archived int
	if err := s.db.QueryRow("SELECT CASE WHEN archived_at IS NULL THEN 0 ELSE 1 END FROM projects WHERE id=?", projectID).Scan(&archived); err != nil { return err }
	if archived != 0 { return errors.New("restore the project before changing its associations") }
	tx, err := s.db.Begin()
	if err != nil { return err }
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM conversation_project_contexts WHERE conversation_id=? AND project_id=?", conversationID, projectID); err != nil { return err }
	if _, err := tx.Exec("DELETE FROM project_conversations WHERE project_id=? AND conversation_id=?", projectID, conversationID); err != nil { return err }
	return tx.Commit()
}

func (s *Store) AddMediaAsset(projectID, assetID string) error {
	return s.addAssociation("project_media_assets", "media_asset_id", projectID, assetID)
}

func (s *Store) RemoveMediaAsset(projectID, assetID string) error {
	return s.removeAssociation("project_media_assets", "media_asset_id", projectID, assetID)
}

func (s *Store) addAssociation(table, column, projectID, targetID string) error {
	projectID, targetID = strings.TrimSpace(projectID), strings.TrimSpace(targetID)
	if projectID == "" || targetID == "" { return errors.New("project and associated record IDs are required") }
	if _, err := s.Get(projectID); err != nil { return err }
	var archived int
	if err := s.db.QueryRow("SELECT CASE WHEN archived_at IS NULL THEN 0 ELSE 1 END FROM projects WHERE id=?", projectID).Scan(&archived); err != nil { return err }
	if archived != 0 { return errors.New("restore the project before changing its associations") }
	query := fmt.Sprintf("INSERT INTO %s(project_id,%s,created_at) VALUES(?,?,?) ON CONFLICT(project_id,%s) DO NOTHING", table, column, column)
	_, err := s.db.Exec(query, projectID, targetID, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil { return fmt.Errorf("add project association: %w", err) }
	return nil
}

func (s *Store) removeAssociation(table, column, projectID, targetID string) error {
	projectID, targetID = strings.TrimSpace(projectID), strings.TrimSpace(targetID)
	if projectID == "" || targetID == "" { return errors.New("project and associated record IDs are required") }
	if _, err := s.Get(projectID); err != nil { return err }
	var archived int
	if err := s.db.QueryRow("SELECT CASE WHEN archived_at IS NULL THEN 0 ELSE 1 END FROM projects WHERE id=?", projectID).Scan(&archived); err != nil { return err }
	if archived != 0 { return errors.New("restore the project before changing its associations") }
	query := fmt.Sprintf("DELETE FROM %s WHERE project_id=? AND %s=?", table, column)
	if _, err := s.db.Exec(query, projectID, targetID); err != nil { return fmt.Errorf("remove project association: %w", err) }
	return nil
}

func (s *Store) Associations(projectID string) (Associations, error) {
	if _, err := s.Get(projectID); err != nil { return Associations{}, err }
	result := Associations{ConversationIDs: []string{}, MediaAssetIDs: []string{}}
	rows, err := s.db.Query("SELECT conversation_id FROM project_conversations WHERE project_id=? ORDER BY created_at,conversation_id", projectID)
	if err != nil { return Associations{}, err }
	for rows.Next() { var id string; if err := rows.Scan(&id); err != nil { rows.Close(); return Associations{}, err }; result.ConversationIDs = append(result.ConversationIDs, id) }
	if err := rows.Err(); err != nil { rows.Close(); return Associations{}, err }
	if err := rows.Close(); err != nil { return Associations{}, err }
	rows, err = s.db.Query("SELECT media_asset_id FROM project_media_assets WHERE project_id=? ORDER BY created_at,media_asset_id", projectID)
	if err != nil { return Associations{}, err }
	defer rows.Close()
	for rows.Next() { var id string; if err := rows.Scan(&id); err != nil { return Associations{}, err }; result.MediaAssetIDs = append(result.MediaAssetIDs, id) }
	return result, rows.Err()
}

type scanner interface { Scan(...any) error }

func scanProject(row scanner) (Project, error) {
	var item Project
	var created, updated string
	var archived sql.NullString
	if err := row.Scan(&item.ID,&item.Name,&item.Description,&created,&updated,&archived); err != nil { return Project{}, err }
	var err error
	item.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil { return Project{}, err }
	item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	if err != nil { return Project{}, err }
	if archived.Valid { value, parseErr := time.Parse(time.RFC3339Nano, archived.String); if parseErr != nil { return Project{}, parseErr }; item.ArchivedAt = &value }
	return item, nil
}

func validateProjectFields(name, description string) (string, string, error) {
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	if name == "" { return "", "", errors.New("project name is required") }
	if utf8.RuneCountInString(name) > 120 { return "", "", errors.New("project name must be 120 characters or fewer") }
	if utf8.RuneCountInString(description) > 2000 { return "", "", errors.New("project description must be 2000 characters or fewer") }
	return name, description, nil
}

func newID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil { return "", fmt.Errorf("generate project ID: %w", err) }
	return hex.EncodeToString(raw[:]), nil
}
