package knowledge

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xBukoPie/Agent-Hub/internal/vaultstore"
)

var (
	ErrIndexNoScopes = errors.New("select one or more Project Vault scopes before indexing")
	ErrIndexTooLarge = errors.New("the selected notes exceed the 32 MiB indexing limit for one refresh")
	ErrIndexInvalidUTF8 = errors.New("a Markdown note is not valid UTF-8 and cannot be indexed")
)

const (
	IndexSchemaVersion = 1
	MaxIndexBytes = int64(32 * 1024 * 1024)
)

type IndexStatus struct {
	IndexedFiles int `json:"indexedFiles"`
	IndexedBytes int64 `json:"indexedBytes"`
	LastRefreshedAt *time.Time `json:"lastRefreshedAt,omitempty"`
	LastAdded int `json:"lastAdded"`
	LastUpdated int `json:"lastUpdated"`
	LastUnchanged int `json:"lastUnchanged"`
	LastRemoved int `json:"lastRemoved"`
	SchemaVersion int `json:"schemaVersion"`
}

type IndexResult struct {
	IndexedFiles int `json:"indexedFiles"`
	IndexedBytes int64 `json:"indexedBytes"`
	Added int `json:"added"`
	Updated int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Removed int `json:"removed"`
	RefreshedAt time.Time `json:"refreshedAt"`
}

type indexRecord struct {
	path string
	hash string
	size int64
	modifiedAt time.Time
	content string
	changed bool
}

type existingIndexRecord struct {
	hash string
	schemaVersion int
}

func (s *Service) IndexProjectVault(projectID, vaultID string) (IndexResult, error) {
	unlock := s.lockLifecycle()
	defer unlock()
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	project, err := s.projects.Get(projectID)
	if err != nil { return IndexResult{}, err }
	if project.ArchivedAt != nil { return IndexResult{}, ErrProjectArchived }
	association, err := s.associations.Get(projectID, vaultID)
	if err != nil { return IndexResult{}, err }
	if len(association.Scopes) == 0 { return IndexResult{}, ErrIndexNoScopes }
	vault, err := s.vaults.Verify(vaultID)
	if err != nil { return IndexResult{}, err }
	if vault.Status != vaultstore.StatusAvailable {
		return IndexResult{}, errors.New("Vault root changed or is unavailable; indexing is blocked until it is revalidated")
	}
	records, result, err := prepareIndexSnapshot(vault.RootPath, association.Scopes)
	if err != nil { return IndexResult{}, err }
	if err := s.associations.applyIndexSnapshot(projectID, vaultID, records, &result); err != nil { return IndexResult{}, err }
	return result, nil
}

func (s *Service) GetProjectVaultIndexStatus(projectID, vaultID string) (IndexStatus, error) {
	unlock := s.lockLifecycle()
	defer unlock()
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	if _, err := s.projects.Get(projectID); err != nil { return IndexStatus{}, err }
	if _, err := s.associations.Get(projectID, vaultID); err != nil { return IndexStatus{}, err }
	vault, err := s.vaults.Verify(vaultID)
	if err != nil { return IndexStatus{}, err }
	if vault.Status != vaultstore.StatusAvailable {
		return IndexStatus{}, errors.New("Vault root changed or is unavailable; index status cannot be trusted until it is revalidated")
	}
	return s.associations.indexStatus(projectID, vaultID)
}

func prepareIndexSnapshot(root string, scopes []string) ([]indexRecord, IndexResult, error) {
	files, err := ListMarkdown(root, scopes)
	if err != nil { return nil, IndexResult{}, err }
	records := make([]indexRecord, 0, len(files))
	result := IndexResult{IndexedFiles: len(files)}
	for _, file := range files {
		content, err := ReadMarkdown(root, file.RelativePath, scopes)
		if err != nil { return nil, IndexResult{}, fmt.Errorf("index %q: %w", file.RelativePath, err) }
		result.IndexedBytes += int64(len(content))
		if result.IndexedBytes > MaxIndexBytes { return nil, IndexResult{}, ErrIndexTooLarge }
		if !utf8.Valid(content) { return nil, IndexResult{}, fmt.Errorf("%w: %s", ErrIndexInvalidUTF8, file.RelativePath) }
		hash := sha256.Sum256(content)
		records = append(records, indexRecord{
			path: file.RelativePath, hash: hex.EncodeToString(hash[:]),
			size: int64(len(content)), modifiedAt: file.ModifiedAt, content: string(content),
		})
	}
	return records, result, nil
}

func (s *AssociationStore) applyIndexSnapshot(projectID, vaultID string, records []indexRecord, result *IndexResult) error {
	existing := make(map[string]existingIndexRecord)
	rows, err := s.db.Query("SELECT relative_path,content_hash,schema_version FROM knowledge_index_files WHERE project_id=? AND vault_id=?", projectID, vaultID)
	if err != nil { return fmt.Errorf("read existing Knowledge index: %w", err) }
	for rows.Next() {
		var path string
		var item existingIndexRecord
		if err := rows.Scan(&path, &item.hash, &item.schemaVersion); err != nil { _ = rows.Close(); return err }
		existing[path] = item
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }

	now := time.Now().UTC()
	nowText := now.Format(time.RFC3339Nano)
	seen := make(map[string]struct{}, len(records))
	for i := range records {
		record := &records[i]
		seen[record.path] = struct{}{}
		old, found := existing[record.path]
		if found && old.hash == record.hash && old.schemaVersion == IndexSchemaVersion { result.Unchanged++; continue }
		record.changed = true
		if found { result.Updated++ } else { result.Added++ }
	}
	removed := make([]string, 0)
	for path := range existing { if _, ok := seen[path]; !ok { removed = append(removed, path) } }
	result.Removed = len(removed)
	result.RefreshedAt = now

	tx, err := s.db.Begin()
	if err != nil { return fmt.Errorf("begin Knowledge index refresh: %w", err) }
	defer tx.Rollback()
	for _, path := range removed {
		if _, err := tx.Exec("DELETE FROM knowledge_index_files WHERE project_id=? AND vault_id=? AND relative_path=?", projectID, vaultID, path); err != nil {
			return fmt.Errorf("remove stale Knowledge index entry: %w", err)
		}
	}
	for _, record := range records {
		if !record.changed {
			if _, err := tx.Exec("UPDATE knowledge_index_files SET file_size=?,modified_at=? WHERE project_id=? AND vault_id=? AND relative_path=?",
				record.size, record.modifiedAt.UTC().Format(time.RFC3339Nano), projectID, vaultID, record.path); err != nil { return err }
			continue
		}
		_, err := tx.Exec(
			"INSERT INTO knowledge_index_files (project_id,vault_id,relative_path,content_hash,file_size,modified_at,schema_version,status,last_indexed_at) VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(project_id,vault_id,relative_path) DO UPDATE SET content_hash=excluded.content_hash,file_size=excluded.file_size,modified_at=excluded.modified_at,schema_version=excluded.schema_version,status=excluded.status,last_indexed_at=excluded.last_indexed_at",
			projectID, vaultID, record.path, record.hash, record.size, record.modifiedAt.UTC().Format(time.RFC3339Nano), IndexSchemaVersion, "indexed", nowText)
		if err != nil { return fmt.Errorf("save indexed file metadata: %w", err) }
		if _, err := tx.Exec("DELETE FROM knowledge_index_chunks WHERE project_id=? AND vault_id=? AND relative_path=?", projectID, vaultID, record.path); err != nil { return err }
		lineCount := strings.Count(record.content, "\n") + 1
		if strings.TrimSpace(record.content) != "" {
			if _, err := tx.Exec("INSERT INTO knowledge_index_chunks (project_id,vault_id,relative_path,chunk_index,heading,start_line,end_line,content) VALUES(?,?,?,?,?,?,?,?)",
				projectID, vaultID, record.path, 0, firstMarkdownHeading(record.content), 1, lineCount, record.content); err != nil { return fmt.Errorf("save indexed note text: %w", err) }
		}
	}
	_, err = tx.Exec(
		"INSERT INTO knowledge_index_runs (project_id,vault_id,last_refreshed_at,indexed_files,indexed_bytes,last_added,last_updated,last_unchanged,last_removed,schema_version) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(project_id,vault_id) DO UPDATE SET last_refreshed_at=excluded.last_refreshed_at,indexed_files=excluded.indexed_files,indexed_bytes=excluded.indexed_bytes,last_added=excluded.last_added,last_updated=excluded.last_updated,last_unchanged=excluded.last_unchanged,last_removed=excluded.last_removed,schema_version=excluded.schema_version",
		projectID, vaultID, nowText, result.IndexedFiles, result.IndexedBytes, result.Added, result.Updated, result.Unchanged, result.Removed, IndexSchemaVersion)
	if err != nil { return fmt.Errorf("save Knowledge index refresh status: %w", err) }
	if err := tx.Commit(); err != nil { return fmt.Errorf("commit Knowledge index refresh: %w", err) }
	return nil
}

func (s *AssociationStore) indexStatus(projectID, vaultID string) (IndexStatus, error) {
	var status IndexStatus
	var refreshed sql.NullString
	err := s.db.QueryRow("SELECT indexed_files,indexed_bytes,last_refreshed_at,last_added,last_updated,last_unchanged,last_removed,schema_version FROM knowledge_index_runs WHERE project_id=? AND vault_id=?", projectID, vaultID).Scan(
		&status.IndexedFiles, &status.IndexedBytes, &refreshed, &status.LastAdded, &status.LastUpdated, &status.LastUnchanged, &status.LastRemoved, &status.SchemaVersion)
	if errors.Is(err, sql.ErrNoRows) { return IndexStatus{}, nil }
	if err != nil { return IndexStatus{}, fmt.Errorf("read Knowledge index status: %w", err) }
	if refreshed.Valid {
		value, err := time.Parse(time.RFC3339Nano, refreshed.String)
		if err != nil { return IndexStatus{}, err }
		status.LastRefreshedAt = &value
	}
	return status, nil
}

func firstMarkdownHeading(markdown string) string {
	for _, line := range strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) < 2 || trimmed[0] != '#' {
			continue
		}
		count := 0
		for count < len(trimmed) && count < 6 && trimmed[count] == '#' {
			count++
		}
		if count > 0 && count < len(trimmed) && trimmed[count] == ' ' {
			return strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		}
	}
	return ""
}
