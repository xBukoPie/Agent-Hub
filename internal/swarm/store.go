package swarm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const (
	storeSchemaVersion = 1
	maxStoreBytes = 4 << 20
)

type document struct {
	SchemaVersion int `json:"schemaVersion"`
	Definitions []Definition `json:"definitions"`
}

// Store persists reusable swarm definitions as a bounded, versioned local file.
type Store struct {
	path string
	mu sync.Mutex
}

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" { return nil, errors.New("swarm definition storage path is required") }
	store := &Store{path: path}
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, err := store.loadLocked(); err != nil { return nil, err }
	return store, nil
}

func (s *Store) List() ([]Definition, error) {
	if s == nil || strings.TrimSpace(s.path) == "" { return nil, errors.New("swarm definition store is unavailable") }
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil { return nil, err }
	items := cloneDefinitions(doc.Definitions)
	sort.Slice(items, func(i, j int) bool {
		left, right := strings.ToLower(items[i].Name), strings.ToLower(items[j].Name)
		if left != right { return left < right }
		return items[i].ID < items[j].ID
	})
	return items, nil
}

func (s *Store) Get(id string) (Definition, error) {
	if s == nil || strings.TrimSpace(s.path) == "" { return Definition{}, errors.New("swarm definition store is unavailable") }
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil { return Definition{}, err }
	for _, item := range doc.Definitions {
		if item.ID == id { return cloneDefinition(item), nil }
	}
	return Definition{}, ErrNotFound
}

func (s *Store) Save(definition Definition) (Definition, error) {
	if err := definition.Validate(); err != nil { return Definition{}, err }
	if s == nil || strings.TrimSpace(s.path) == "" { return Definition{}, errors.New("swarm definition store is unavailable") }
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil { return Definition{}, err }
	found := false
	for i := range doc.Definitions {
		if doc.Definitions[i].ID == definition.ID {
			doc.Definitions[i] = cloneDefinition(definition)
			found = true
			break
		}
	}
	if !found {
		if len(doc.Definitions) >= MaxDefinitions { return Definition{}, fmt.Errorf("swarm store has reached its %d-definition limit", MaxDefinitions) }
		doc.Definitions = append(doc.Definitions, cloneDefinition(definition))
	}
	if err := s.persistLocked(doc); err != nil { return Definition{}, err }
	return cloneDefinition(definition), nil
}

func (s *Store) Delete(id string) error {
	if s == nil || strings.TrimSpace(s.path) == "" { return errors.New("swarm definition store is unavailable") }
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil { return err }
	for i, item := range doc.Definitions {
		if item.ID != id { continue }
		doc.Definitions = append(doc.Definitions[:i], doc.Definitions[i+1:]...)
		return s.persistLocked(doc)
	}
	return ErrNotFound
}

func (s *Store) loadLocked() (document, error) {
	doc := document{SchemaVersion: storeSchemaVersion, Definitions: []Definition{}}
	file, err := os.Open(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { return doc, nil }
		return document{}, fmt.Errorf("open swarm definitions: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxStoreBytes+1))
	if err != nil { return document{}, fmt.Errorf("read swarm definitions: %w", err) }
	if len(data) > maxStoreBytes { return document{}, errors.New("swarm definition store exceeds the 4 MiB limit") }
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil { return document{}, fmt.Errorf("decode swarm definitions: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil { return document{}, errors.New("swarm definition store contains multiple JSON values") }
		return document{}, fmt.Errorf("decode trailing swarm data: %w", err)
	}
	if doc.SchemaVersion != storeSchemaVersion { return document{}, fmt.Errorf("unsupported swarm definition schema version %d", doc.SchemaVersion) }
	if doc.Definitions == nil { doc.Definitions = []Definition{} }
	if len(doc.Definitions) > MaxDefinitions { return document{}, errors.New("swarm definition store contains too many definitions") }
	seen := make(map[string]struct{}, len(doc.Definitions))
	for _, item := range doc.Definitions {
		if err := item.Validate(); err != nil { return document{}, err }
		if _, exists := seen[item.ID]; exists { return document{}, fmt.Errorf("duplicate swarm definition ID %q", item.ID) }
		seen[item.ID] = struct{}{}
	}
	return doc, nil
}

func (s *Store) persistLocked(doc document) error {
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil { return fmt.Errorf("encode swarm definitions: %w", err) }
	encoded = append(encoded, '\n')
	if len(encoded) > maxStoreBytes { return errors.New("swarm definition store would exceed the 4 MiB limit") }
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil { return fmt.Errorf("create swarm data directory: %w", err) }
	temp, err := os.CreateTemp(dir, ".swarms-*.tmp")
	if err != nil { return fmt.Errorf("create swarm definition temporary file: %w", err) }
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil { _ = temp.Close(); return err }
	if _, err := temp.Write(encoded); err != nil { _ = temp.Close(); return err }
	if err := temp.Sync(); err != nil { _ = temp.Close(); return err }
	if err := temp.Close(); err != nil { return err }
	if err := os.Rename(tempPath, s.path); err != nil { return fmt.Errorf("replace swarm definitions: %w", err) }
	return nil
}

func cloneDefinitions(items []Definition) []Definition {
	result := make([]Definition, len(items))
	for i, item := range items { result[i] = cloneDefinition(item) }
	return result
}

func cloneDefinition(item Definition) Definition {
	item.MemberIDs = append([]string(nil), item.MemberIDs...)
	item.Tasks = append([]Task(nil), item.Tasks...)
	for i := range item.Tasks { item.Tasks[i].DependsOn = append([]string(nil), item.Tasks[i].DependsOn...) }
	return item
}
