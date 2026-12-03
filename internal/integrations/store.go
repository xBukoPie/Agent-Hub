package integrations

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
	"time"
)

const storeVersion = 1
const maxStoreBytes = 2 << 20
const maxServers = 100

type document struct {
	Version int `json:"version"`
	Servers []MCPServerConfig `json:"mcpServers"`
}

type Store struct {
	mu sync.Mutex
	path string
	doc document
}

func OpenStore(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" { return nil, errors.New("integration store path is required") }
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil { return nil, fmt.Errorf("create integration directory: %w", err) }
	s := &Store{path:path, doc:document{Version:storeVersion, Servers:[]MCPServerConfig{}}}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := s.persistLocked(); err != nil { return nil, err }
		return s, nil
	}
	if err != nil { return nil, fmt.Errorf("open integration store: %w", err) }
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxStoreBytes+1))
	if err != nil { return nil, fmt.Errorf("read integration store: %w", err) }
	if len(data) > maxStoreBytes { return nil, errors.New("integration store exceeds 2 MiB") }
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s.doc); err != nil { return nil, fmt.Errorf("decode integration store: %w", err) }
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) { return nil, errors.New("integration store contains trailing data") }
	if s.doc.Version != storeVersion || len(s.doc.Servers) > maxServers { return nil, errors.New("integration store has an unsupported version or too many servers") }
	seen := make(map[string]struct{}, len(s.doc.Servers))
	for _, item := range s.doc.Servers {
		if err := item.Validate(); err != nil { return nil, fmt.Errorf("invalid saved MCP server: %w", err) }
		if _, ok := seen[item.ID]; ok { return nil, errors.New("integration store contains duplicate server IDs") }
		seen[item.ID] = struct{}{}
	}
	if err := os.Chmod(path, 0o600); err != nil { return nil, fmt.Errorf("restrict integration store permissions: %w", err) }
	return s, nil
}

func (s *Store) List() []MCPServerConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := cloneConfigs(s.doc.Servers)
	sort.Slice(items, func(i,j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })
	return items
}

func (s *Store) Get(id string) (MCPServerConfig, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.doc.Servers { if item.ID == id { return cloneConfig(item), true } }
	return MCPServerConfig{}, false
}

func (s *Store) Save(item MCPServerConfig) (MCPServerConfig, error) {
	if s == nil { return MCPServerConfig{}, errors.New("integration store is unavailable") }
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if item.ID == "" {
		id, err := newID()
		if err != nil { return MCPServerConfig{}, err }
		item.ID = id
		item.CreatedAt = now
	} else {
		found := false
		for _, old := range s.doc.Servers { if old.ID == item.ID { item.CreatedAt = old.CreatedAt; found = true; break } }
		if !found { return MCPServerConfig{}, errors.New("MCP server was not found") }
	}
	item.Name = strings.TrimSpace(item.Name)
	item.Command = strings.TrimSpace(item.Command)
	item.WorkingDirectory = strings.TrimSpace(item.WorkingDirectory)
	item.UpdatedAt = now
	if err := item.Validate(); err != nil { return MCPServerConfig{}, err }
	next := cloneConfigs(s.doc.Servers)
	replaced := false
	for i := range next { if next[i].ID == item.ID { next[i] = cloneConfig(item); replaced = true; break } }
	if !replaced {
		if len(next) >= maxServers { return MCPServerConfig{}, errors.New("MCP server limit reached") }
		next = append(next, cloneConfig(item))
	}
	old := s.doc.Servers
	s.doc.Servers = next
	if err := s.persistLocked(); err != nil { s.doc.Servers = old; return MCPServerConfig{}, err }
	return cloneConfig(item), nil
}

func (s *Store) Delete(id string) error {
	if s == nil { return errors.New("integration store is unavailable") }
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]MCPServerConfig, 0, len(s.doc.Servers))
	found := false
	for _, item := range s.doc.Servers { if item.ID == id { found = true; continue }; next = append(next, cloneConfig(item)) }
	if !found { return errors.New("MCP server was not found") }
	old := s.doc.Servers
	s.doc.Servers = next
	if err := s.persistLocked(); err != nil { s.doc.Servers = old; return err }
	return nil
}

func (s *Store) persistLocked() error {
	data, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil { return fmt.Errorf("encode integration store: %w", err) }
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil { return fmt.Errorf("create integration store temporary file: %w", err) }
	ok := false
	defer func(){ _ = f.Close(); if !ok { _ = os.Remove(tmp) } }()
	if _, err := f.Write(data); err != nil { return fmt.Errorf("write integration store: %w", err) }
	if err := f.Sync(); err != nil { return fmt.Errorf("sync integration store: %w", err) }
	if err := f.Close(); err != nil { return fmt.Errorf("close integration store: %w", err) }
	if err := os.Rename(tmp, s.path); err != nil { return fmt.Errorf("replace integration store: %w", err) }
	if err := os.Chmod(s.path, 0o600); err != nil { return fmt.Errorf("restrict integration store permissions: %w", err) }
	ok = true
	return nil
}

func cloneConfig(item MCPServerConfig) MCPServerConfig { item.Args = append([]string(nil), item.Args...); return item }
func cloneConfigs(items []MCPServerConfig) []MCPServerConfig { out:=make([]MCPServerConfig,0,len(items)); for _,item:=range items { out=append(out,cloneConfig(item)) }; return out }
