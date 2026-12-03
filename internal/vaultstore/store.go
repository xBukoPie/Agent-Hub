package vaultstore

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("vault not found")
	ErrInvalidRoot = errors.New("vault root must be an existing accessible directory")
	ErrDuplicateRoot = errors.New("this directory is already registered as a vault")
)

const (
	StatusAvailable = "available"
	StatusMissing = "missing"
	StatusInaccessible = "inaccessible"
	StatusNeedsRevalidation = "needs_revalidation"
)

type Vault struct {
	ID string `json:"id"`
	Name string `json:"name"`
	RootPath string `json:"rootPath"`
	Status string `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	LastVerifiedAt *time.Time `json:"lastVerifiedAt,omitempty"`
}

type Store struct { db *sql.DB }

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" { return nil, errors.New("vault database path is required") }
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil { return nil, fmt.Errorf("create vault database directory: %w", err) }
	db, err := sql.Open("sqlite", path)
	if err != nil { return nil, fmt.Errorf("open vault database: %w", err) }
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	fail := func(err error) (*Store, error) { _ = db.Close(); return nil, err }
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil { return fail(fmt.Errorf("enable vault foreign keys: %w", err)) }
	if _, err := db.Exec("PRAGMA journal_mode = WAL"); err != nil { return fail(fmt.Errorf("enable vault write-ahead log: %w", err)) }
	if _, err := db.Exec("PRAGMA synchronous = FULL"); err != nil { return fail(fmt.Errorf("configure vault durability: %w", err)) }
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS vaults (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		root_path TEXT NOT NULL UNIQUE,
		root_path_key TEXT NOT NULL,
		status TEXT NOT NULL CHECK(status IN ('available','missing','inaccessible','needs_revalidation')),
		created_at TEXT NOT NULL,
		last_verified_at TEXT NULL
	)`); err != nil { return fail(fmt.Errorf("initialize vault database: %w", err)) }
	if _, err := db.Exec("CREATE INDEX IF NOT EXISTS idx_vaults_name ON vaults(name COLLATE NOCASE)"); err != nil { return fail(fmt.Errorf("index vault names: %w", err)) }
	if err := ensureRootPathKey(db); err != nil { return fail(err) }
	if _, err := db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_vaults_root_path_key ON vaults(root_path_key)"); err != nil { return fail(fmt.Errorf("index canonical Vault paths: %w", err)) }
	if err := os.Chmod(path, 0o600); err != nil { return fail(fmt.Errorf("restrict vault database permissions: %w", err)) }
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil { return nil }
	return s.db.Close()
}

func (s *Store) Register(name, rootPath string) (Vault, error) {
	canonical, err := canonicalDirectory(rootPath)
	if err != nil { return Vault{}, err }
	name = strings.TrimSpace(name)
	if name == "" { name = filepath.Base(canonical) }
	if name == "." || name == string(filepath.Separator) || utf8.RuneCountInString(name) > 120 {
		return Vault{}, errors.New("vault name must contain 1 to 120 characters")
	}
	id, err := newID()
	if err != nil { return Vault{}, err }
	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339Nano)
	_, err = s.db.Exec(`INSERT INTO vaults(id,name,root_path,root_path_key,status,created_at,last_verified_at) VALUES(?,?,?,?,?,?,?)`,
		id, name, canonical, rootPathKey(canonical), StatusAvailable, stamp, stamp)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") { return Vault{}, ErrDuplicateRoot }
		return Vault{}, fmt.Errorf("register vault: %w", err)
	}
	return s.Get(id)
}

func (s *Store) List() ([]Vault, error) {
	rows, err := s.db.Query(`SELECT id,name,root_path,status,created_at,last_verified_at FROM vaults ORDER BY name COLLATE NOCASE,id`)
	if err != nil { return nil, fmt.Errorf("list vaults: %w", err) }
	defer rows.Close()
	items := make([]Vault, 0)
	for rows.Next() {
		item, err := scanVault(rows)
		if err != nil { return nil, err }
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) Get(id string) (Vault, error) {
	id = strings.TrimSpace(id)
	if id == "" { return Vault{}, ErrNotFound }
	item, err := scanVault(s.db.QueryRow(`SELECT id,name,root_path,status,created_at,last_verified_at FROM vaults WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) { return Vault{}, ErrNotFound }
	if err != nil { return Vault{}, fmt.Errorf("get vault: %w", err) }
	return item, nil
}

// Verify rechecks the registered path without reading or modifying any Vault content.
// A changed symlink/junction target is never silently accepted.
func (s *Store) Verify(id string) (Vault, error) {
	item, err := s.Get(id)
	if err != nil { return Vault{}, err }
	canonical, verifyErr := canonicalDirectory(item.RootPath)
	status := StatusAvailable
	if verifyErr != nil {
		if errors.Is(verifyErr, os.ErrNotExist) { status = StatusMissing } else { status = StatusInaccessible }
	} else if !samePath(canonical, item.RootPath) {
		status = StatusNeedsRevalidation
	}
	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339Nano)
	if _, err := s.db.Exec("UPDATE vaults SET status=?,last_verified_at=? WHERE id=?", status, stamp, item.ID); err != nil {
		return Vault{}, fmt.Errorf("save vault verification status: %w", err)
	}
	return s.Get(item.ID)
}

// Unregister removes only application metadata. It never touches the directory or its files.
func (s *Store) Unregister(id string) error {
	id = strings.TrimSpace(id)
	if id == "" { return ErrNotFound }
	result, err := s.db.Exec("DELETE FROM vaults WHERE id=?", id)
	if err != nil { return fmt.Errorf("unregister vault: %w", err) }
	count, err := result.RowsAffected()
	if err != nil { return err }
	if count == 0 { return ErrNotFound }
	return nil
}


func ensureRootPathKey(db *sql.DB) error {
	rows, err := db.Query("PRAGMA table_info(vaults)")
	if err != nil { return fmt.Errorf("inspect Vault registry schema: %w", err) }
	hasKey := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil { _ = rows.Close(); return fmt.Errorf("read Vault registry schema: %w", err) }
		if name == "root_path_key" { hasKey = true }
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }
	if !hasKey {
		if _, err := db.Exec("ALTER TABLE vaults ADD COLUMN root_path_key TEXT NOT NULL DEFAULT ''"); err != nil { return fmt.Errorf("add canonical Vault path key: %w", err) }
	}
	items, err := db.Query("SELECT id,root_path FROM vaults")
	if err != nil { return fmt.Errorf("read Vault paths for migration: %w", err) }
	type entry struct { id, path string }
	var entries []entry
	for items.Next() {
		var item entry
		if err := items.Scan(&item.id, &item.path); err != nil { _ = items.Close(); return err }
		entries = append(entries, item)
	}
	if err := items.Err(); err != nil { _ = items.Close(); return err }
	if err := items.Close(); err != nil { return err }
	for _, item := range entries {
		if _, err := db.Exec("UPDATE vaults SET root_path_key=? WHERE id=?", rootPathKey(item.path), item.id); err != nil {
			return fmt.Errorf("migrate canonical Vault path: %w", err)
		}
	}
	return nil
}

func rootPathKey(path string) string {
	if runtime.GOOS == "windows" { return strings.ToLower(filepath.Clean(path)) }
	return filepath.Clean(path)
}

func canonicalDirectory(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" { return "", ErrInvalidRoot }
	absolute, err := filepath.Abs(path)
	if err != nil { return "", fmt.Errorf("%w: %w", ErrInvalidRoot, err) }
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil { return "", fmt.Errorf("%w: %w", ErrInvalidRoot, err) }
	info, err := os.Stat(canonical)
	if err != nil { return "", fmt.Errorf("%w: %w", ErrInvalidRoot, err) }
	if !info.IsDir() { return "", ErrInvalidRoot }
	return filepath.Clean(canonical), nil
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" { return strings.EqualFold(a, b) }
	return a == b
}

type scanner interface { Scan(...any) error }

func scanVault(row scanner) (Vault, error) {
	var item Vault
	var created string
	var verified sql.NullString
	if err := row.Scan(&item.ID,&item.Name,&item.RootPath,&item.Status,&created,&verified); err != nil { return Vault{}, err }
	var err error
	item.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil { return Vault{}, err }
	if verified.Valid {
		value, parseErr := time.Parse(time.RFC3339Nano, verified.String)
		if parseErr != nil { return Vault{}, parseErr }
		item.LastVerifiedAt = &value
	}
	return item, nil
}

func newID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil { return "", fmt.Errorf("generate vault ID: %w", err) }
	return hex.EncodeToString(raw[:]), nil
}
