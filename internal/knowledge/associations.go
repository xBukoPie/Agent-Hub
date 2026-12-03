package knowledge

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrAssociationNotFound = errors.New("Project-to-Vault association not found")
	ErrAssociationExists   = errors.New("Vault is already associated with this Project")
	ErrProjectArchived     = errors.New("restore the Project before changing its Vault associations")
)

type ProjectVaultAssociation struct {
	ProjectID string    `json:"projectId"`
	VaultID   string    `json:"vaultId"`
	Scopes    []string  `json:"scopes"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type AssociationStore struct {
	db *sql.DB
}

func OpenAssociationStore(path string) (*AssociationStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("Knowledge database path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create Knowledge database directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open Knowledge database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	fail := func(err error) (*AssociationStore, error) {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec("PRAGMA journal_mode = WAL"); err != nil {
		return fail(fmt.Errorf("enable Knowledge write-ahead log: %w", err))
	}
	if _, err := db.Exec("PRAGMA synchronous = FULL"); err != nil {
		return fail(fmt.Errorf("configure Knowledge durability: %w", err))
	}
	statements := []string{
		`CREATE TABLE IF NOT EXISTS project_vaults (
			project_id TEXT NOT NULL,
			vault_id TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			PRIMARY KEY(project_id, vault_id)
		)`,
		`CREATE TABLE IF NOT EXISTS project_vault_scopes (
			project_id TEXT NOT NULL,
			vault_id TEXT NOT NULL,
			scope_path TEXT NOT NULL,
			created_at TEXT NOT NULL,
			PRIMARY KEY(project_id, vault_id, scope_path),
			FOREIGN KEY(project_id, vault_id) REFERENCES project_vaults(project_id, vault_id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_project_vaults_vault ON project_vaults(vault_id, project_id)`,
		`CREATE TABLE IF NOT EXISTS knowledge_index_files (
			project_id TEXT NOT NULL,
			vault_id TEXT NOT NULL,
			relative_path TEXT NOT NULL,
			content_hash TEXT NOT NULL,
			file_size INTEGER NOT NULL,
			modified_at TEXT NOT NULL,
			schema_version INTEGER NOT NULL,
			status TEXT NOT NULL,
			last_indexed_at TEXT NOT NULL,
			PRIMARY KEY(project_id, vault_id, relative_path),
			FOREIGN KEY(project_id, vault_id) REFERENCES project_vaults(project_id, vault_id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS knowledge_index_chunks (
			project_id TEXT NOT NULL,
			vault_id TEXT NOT NULL,
			relative_path TEXT NOT NULL,
			chunk_index INTEGER NOT NULL,
			heading TEXT NOT NULL DEFAULT '',
			start_line INTEGER NOT NULL,
			end_line INTEGER NOT NULL,
			content TEXT NOT NULL,
			PRIMARY KEY(project_id, vault_id, relative_path, chunk_index),
			FOREIGN KEY(project_id, vault_id, relative_path) REFERENCES knowledge_index_files(project_id, vault_id, relative_path) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS knowledge_index_runs (
			project_id TEXT NOT NULL,
			vault_id TEXT NOT NULL,
			last_refreshed_at TEXT NOT NULL,
			indexed_files INTEGER NOT NULL,
			indexed_bytes INTEGER NOT NULL,
			last_added INTEGER NOT NULL,
			last_updated INTEGER NOT NULL,
			last_unchanged INTEGER NOT NULL,
			last_removed INTEGER NOT NULL,
			schema_version INTEGER NOT NULL,
			PRIMARY KEY(project_id, vault_id),
			FOREIGN KEY(project_id, vault_id) REFERENCES project_vaults(project_id, vault_id) ON DELETE CASCADE
		)`,
	}
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return fail(fmt.Errorf("enable Knowledge foreign keys: %w", err))
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return fail(fmt.Errorf("initialize Knowledge association schema: %w", err))
		}
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fail(fmt.Errorf("restrict Knowledge database permissions: %w", err))
	}
	return &AssociationStore{db: db}, nil
}

func (s *AssociationStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *AssociationStore) Add(projectID, vaultID string) (ProjectVaultAssociation, error) {
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	if projectID == "" || vaultID == "" {
		return ProjectVaultAssociation{}, errors.New("Project and Vault IDs are required")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.Exec(`INSERT INTO project_vaults(project_id,vault_id,created_at,updated_at) VALUES(?,?,?,?)`,
		projectID, vaultID, now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return ProjectVaultAssociation{}, ErrAssociationExists
		}
		return ProjectVaultAssociation{}, fmt.Errorf("associate Vault with Project: %w", err)
	}
	return s.Get(projectID, vaultID)
}

func (s *AssociationStore) Get(projectID, vaultID string) (ProjectVaultAssociation, error) {
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	var item ProjectVaultAssociation
	var created, updated string
	err := s.db.QueryRow(`SELECT project_id,vault_id,created_at,updated_at
		FROM project_vaults WHERE project_id=? AND vault_id=?`, projectID, vaultID).
		Scan(&item.ProjectID, &item.VaultID, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectVaultAssociation{}, ErrAssociationNotFound
	}
	if err != nil {
		return ProjectVaultAssociation{}, fmt.Errorf("get Project Vault association: %w", err)
	}
	item.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return ProjectVaultAssociation{}, err
	}
	item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return ProjectVaultAssociation{}, err
	}
	item.Scopes, err = s.scopes(projectID, vaultID)
	if err != nil {
		return ProjectVaultAssociation{}, err
	}
	return item, nil
}

func (s *AssociationStore) ListForProject(projectID string) ([]ProjectVaultAssociation, error) {
	projectID = strings.TrimSpace(projectID)
	rows, err := s.db.Query(`SELECT project_id,vault_id,created_at,updated_at
		FROM project_vaults WHERE project_id=? ORDER BY created_at,vault_id`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list Project Vault associations: %w", err)
	}
	items := make([]ProjectVaultAssociation, 0)
	for rows.Next() {
		var item ProjectVaultAssociation
		var created, updated string
		if err := rows.Scan(&item.ProjectID, &item.VaultID, &created, &updated); err != nil {
			_ = rows.Close()
			return nil, err
		}
		item.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	// Fetch child scope rows only after releasing the one-connection result set.
	for i := range items {
		items[i].Scopes, err = s.scopes(items[i].ProjectID, items[i].VaultID)
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (s *AssociationStore) SetScopes(projectID, vaultID string, scopes []string) (ProjectVaultAssociation, error) {
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	normalized, err := normalizeStoredScopes(scopes)
	if err != nil {
		return ProjectVaultAssociation{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return ProjectVaultAssociation{}, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRow(`SELECT 1 FROM project_vaults WHERE project_id=? AND vault_id=?`, projectID, vaultID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return ProjectVaultAssociation{}, ErrAssociationNotFound
	} else if err != nil {
		return ProjectVaultAssociation{}, err
	}
	if _, err := tx.Exec(`DELETE FROM project_vault_scopes WHERE project_id=? AND vault_id=?`, projectID, vaultID); err != nil {
		return ProjectVaultAssociation{}, fmt.Errorf("replace Project Vault scopes: %w", err)
	}
	now := time.Now().UTC()
	for _, scope := range normalized {
		if _, err := tx.Exec(`INSERT INTO project_vault_scopes(project_id,vault_id,scope_path,created_at) VALUES(?,?,?,?)`,
			projectID, vaultID, scope, now.Format(time.RFC3339Nano)); err != nil {
			return ProjectVaultAssociation{}, fmt.Errorf("save Project Vault scope: %w", err)
		}
	}
	if _, err := tx.Exec(`UPDATE project_vaults SET updated_at=? WHERE project_id=? AND vault_id=?`,
		now.Format(time.RFC3339Nano), projectID, vaultID); err != nil {
		return ProjectVaultAssociation{}, err
	}
	// Scope changes invalidate this association's derived index so removed paths
	// cannot remain in local indexed text after permission changes.
	if _, err := tx.Exec("DELETE FROM knowledge_index_files WHERE project_id=? AND vault_id=?", projectID, vaultID); err != nil {
		return ProjectVaultAssociation{}, fmt.Errorf("invalidate scoped Knowledge index: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM knowledge_index_runs WHERE project_id=? AND vault_id=?", projectID, vaultID); err != nil {
		return ProjectVaultAssociation{}, fmt.Errorf("invalidate Knowledge index status: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ProjectVaultAssociation{}, err
	}
	return s.Get(projectID, vaultID)
}

func (s *AssociationStore) HasProjectAssociations(projectID string) (bool, error) {
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM project_vaults WHERE project_id=?", strings.TrimSpace(projectID)).Scan(&count); err != nil {
		return false, fmt.Errorf("check Project Vault associations: %w", err)
	}
	return count > 0, nil
}

func (s *AssociationStore) HasVaultAssociations(vaultID string) (bool, error) {
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM project_vaults WHERE vault_id=?", strings.TrimSpace(vaultID)).Scan(&count); err != nil {
		return false, fmt.Errorf("check Vault Project associations: %w", err)
	}
	return count > 0, nil
}

func (s *AssociationStore) Remove(projectID, vaultID string) error {
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	result, err := s.db.Exec(`DELETE FROM project_vaults WHERE project_id=? AND vault_id=?`, projectID, vaultID)
	if err != nil {
		return fmt.Errorf("remove Project Vault association: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrAssociationNotFound
	}
	return nil
}

func (s *AssociationStore) scopes(projectID, vaultID string) ([]string, error) {
	rows, err := s.db.Query(`SELECT scope_path FROM project_vault_scopes
		WHERE project_id=? AND vault_id=? ORDER BY scope_path`, projectID, vaultID)
	if err != nil {
		return nil, fmt.Errorf("list Project Vault scopes: %w", err)
	}
	defer rows.Close()
	result := make([]string, 0)
	for rows.Next() {
		var scope string
		if err := rows.Scan(&scope); err != nil {
			return nil, err
		}
		result = append(result, scope)
	}
	return result, rows.Err()
}

func normalizeStoredScopes(scopes []string) ([]string, error) {
	result := make([]string, 0, len(scopes))
	seen := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		normalized, err := NormalizeScope(scope)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		result = append(result, normalized)
	}
	return result, nil
}

