package toolregistry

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

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

const (
	permissionSchemaVersion = 1
	maxPermissionFileBytes  = 2 << 20
	maxPermissionAgents     = 1000
	maxPermissionsPerAgent  = 512
)


type permissionDocument struct {
	Version int                 `json:"version"`
	Agents  map[string][]string `json:"agents"`
}

type PermissionStore struct {
	mu   sync.RWMutex
	path string
	doc  permissionDocument
}

func OpenPermissionStore(path string) (*PermissionStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("tool permission store path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create tool permission directory: %w", err)
	}
	store := &PermissionStore{
		path: path,
		doc: permissionDocument{Version: permissionSchemaVersion, Agents: make(map[string][]string)},
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := store.persistLocked(); err != nil {
			return nil, err
		}
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open tool permissions: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxPermissionFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read tool permissions: %w", err)
	}
	if len(data) > maxPermissionFileBytes {
		return nil, errors.New("tool permission file exceeds the 2 MiB limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&store.doc); err != nil {
		return nil, fmt.Errorf("decode tool permissions: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("tool permission file contains trailing data")
	}
	if err := store.validateLocked(); err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, fmt.Errorf("restrict tool permission file permissions: %w", err)
	}
	return store, nil
}

func (s *PermissionStore) Allowed(agentID, toolID string) (bool, error) {
	agentID = strings.TrimSpace(agentID)
	if s == nil {
		return false, errors.New("tool permission store is unavailable")
	}
	if err := skills.ValidateAgentID(agentID); err != nil {
		return false, errors.New("a valid agent ID is required")
	}
	if !validToolID(toolID) {
		return false, errors.New("a valid tool ID is required")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, allowed := range s.doc.Agents[agentID] {
		if allowed == toolID {
			return true, nil
		}
	}
	return false, nil
}

func (s *PermissionStore) List(agentID string) ([]string, error) {
	agentID = strings.TrimSpace(agentID)
	if s == nil {
		return nil, errors.New("tool permission store is unavailable")
	}
	if err := skills.ValidateAgentID(agentID); err != nil {
		return nil, errors.New("a valid agent ID is required")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := append([]string(nil), s.doc.Agents[agentID]...)
	if items == nil {
		items = []string{}
	}
	return items, nil
}

// SetAllowed stores an explicit allow-list grant. All tools are denied by
// default, and revoking one agent never changes another agent's permissions.
func (s *PermissionStore) SetAllowed(agentID, toolID string, allowed bool) error {
	agentID = strings.TrimSpace(agentID)
	if s == nil {
		return errors.New("tool permission store is unavailable")
	}
	if err := skills.ValidateAgentID(agentID); err != nil {
		return errors.New("a valid agent ID is required")
	}
	if !validToolID(toolID) {
		return errors.New("a valid tool ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	next := permissionDocument{Version: s.doc.Version, Agents: make(map[string][]string, len(s.doc.Agents))}
	for id, items := range s.doc.Agents {
		next.Agents[id] = append([]string(nil), items...)
	}
	items := next.Agents[agentID]
	found := false
	for _, item := range items {
		if item == toolID {
			found = true
			break
		}
	}
	if allowed && !found {
		if len(items) >= maxPermissionsPerAgent {
			return errors.New("agent has reached the 512-tool permission limit")
		}
		items = append(items, toolID)
	}
	if !allowed && found {
		filtered := make([]string, 0, len(items)-1)
		for _, item := range items {
			if item != toolID {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	sort.Strings(items)
	if len(items) == 0 {
		delete(next.Agents, agentID)
	} else {
		next.Agents[agentID] = items
	}
	if len(next.Agents) > maxPermissionAgents {
		return errors.New("tool permission store has reached the 1000-agent limit")
	}
	if err := persistPermissionDocument(s.path, next); err != nil {
		return err
	}
	s.doc = next
	return nil
}

func (s *PermissionStore) validateLocked() error {
	if s.doc.Version != permissionSchemaVersion || s.doc.Agents == nil ||
		len(s.doc.Agents) > maxPermissionAgents {
		return errors.New("tool permission file has an unsupported version or invalid structure")
	}
	for agentID, items := range s.doc.Agents {
		if err := skills.ValidateAgentID(agentID); err != nil {
			return fmt.Errorf("invalid agent ID in tool permissions: %w", err)
		}
		if len(items) == 0 || len(items) > maxPermissionsPerAgent {
			return errors.New("tool permission file contains an invalid permission count")
		}
		seen := make(map[string]struct{}, len(items))
		for _, toolID := range items {
			if !validToolID(toolID) {
				return errors.New("tool permission file contains an invalid tool ID")
			}
			if _, exists := seen[toolID]; exists {
				return errors.New("tool permission file contains duplicate grants")
			}
			seen[toolID] = struct{}{}
		}
		sort.Strings(items)
	}
	return nil
}

func (s *PermissionStore) persistLocked() error {
	return persistPermissionDocument(s.path, s.doc)
}

func persistPermissionDocument(path string, doc permissionDocument) error {
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode tool permissions: %w", err)
	}
	if len(encoded) > maxPermissionFileBytes {
		return errors.New("tool permission file would exceed the 2 MiB limit")
	}
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".tool-permissions-*.tmp")
	if err != nil {
		return fmt.Errorf("create tool permission temporary file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(encoded); err != nil {
		temp.Close()
		return fmt.Errorf("write tool permissions: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync tool permissions: %w", err)
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace tool permissions: %w", err)
	}
	return nil
}
