package skills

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
	RegistrySchemaVersion   = 1
	AssignmentsSchemaVersion = 1
	maxStoreFileSize        = 8 << 20
)

var (
	ErrInvalidRegistry    = errors.New("invalid skill registry")
	ErrInvalidAssignments = errors.New("invalid skill assignments")
)

// Registry persists installed-skill metadata separately from package contents.
// SKILL.md and resource files remain in their package directories.
type Registry struct {
	SchemaVersion int              `json:"schemaVersion"`
	Skills        []InstalledSkill `json:"skills"`
}

type assignmentsDocument struct {
	SchemaVersion int                `json:"schemaVersion"`
	Assignments   []AgentAssignments `json:"assignments"`
}

// Store persists the registry and per-agent assignment overrides as separate,
// versioned documents. A single mutex serializes all read-modify-write updates.
type Store struct {
	root string
	mu   sync.Mutex
}

func NewStore(root string) *Store {
	return &Store{root: root}
}

// DefaultStorePath returns the skills data directory under the user's config
// directory. It does not point into the source repository.
func DefaultStorePath() (string, error) {
	configRoot, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(configRoot, "AgentHub", "skills"), nil
}

func (s *Store) RegistryPath() string {
	return filepath.Join(s.root, "registry.json")
}

func (s *Store) AssignmentsPath() string {
	return filepath.Join(s.root, "assignments.json")
}

func (s *Store) LoadRegistry() (Registry, error) {
	if strings.TrimSpace(s.root) == "" {
		return Registry{}, fmt.Errorf("%w: storage root is required", ErrInvalidRegistry)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadRegistry()
}

func (s *Store) loadRegistry() (Registry, error) {
	doc := Registry{}
	if err := readJSONDocument(s.RegistryPath(), &doc); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Registry{SchemaVersion: RegistrySchemaVersion, Skills: []InstalledSkill{}}, nil
		}
		return Registry{}, fmt.Errorf("load skill registry: %w", err)
	}
	if doc.SchemaVersion != RegistrySchemaVersion {
		return Registry{}, fmt.Errorf("%w: unsupported schema version %d", ErrInvalidRegistry, doc.SchemaVersion)
	}
	if doc.Skills == nil {
		doc.Skills = []InstalledSkill{}
	}
	if err := validateRegistry(doc); err != nil {
		return Registry{}, err
	}
	return doc, nil
}

func (s *Store) SaveRegistry(doc Registry) error {
	if strings.TrimSpace(s.root) == "" {
		return fmt.Errorf("%w: storage root is required", ErrInvalidRegistry)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if doc.SchemaVersion == 0 {
		doc.SchemaVersion = RegistrySchemaVersion
	}
	if doc.SchemaVersion != RegistrySchemaVersion {
		return fmt.Errorf("%w: unsupported schema version %d", ErrInvalidRegistry, doc.SchemaVersion)
	}
	if doc.Skills == nil {
		doc.Skills = []InstalledSkill{}
	}
	if err := validateRegistry(doc); err != nil {
		return err
	}
	return writeJSONAtomic(s.RegistryPath(), doc)
}

func validateRegistry(doc Registry) error {
	seen := make(map[string]struct{}, len(doc.Skills))
	for _, skill := range doc.Skills {
		if err := skill.Validate(); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidRegistry, err)
		}
		if strings.TrimSpace(skill.Root) == "" {
			return fmt.Errorf("%w: skill %q has no package root", ErrInvalidRegistry, skill.Metadata.Name)
		}
		if pending := skill.PendingUpdate; pending != nil {
			if err := pending.Metadata.Validate(skill.Metadata.Name); err != nil {
				return fmt.Errorf("%w: invalid staged update for %q: %v", ErrInvalidRegistry, skill.Metadata.Name, err)
			}
			if len(pending.BaseChecksum) != 64 || len(pending.Checksum) != 64 || strings.TrimSpace(pending.Revision) == "" || pending.StagedAt.IsZero() {
				return fmt.Errorf("%w: incomplete staged update for %q", ErrInvalidRegistry, skill.Metadata.Name)
			}
		}
		key := string(skill.Scope) + "\x00" + skill.AgentID + "\x00" + skill.Metadata.Name
		if _, exists := seen[key]; exists {
			return fmt.Errorf("%w: duplicate installed skill %q", ErrInvalidRegistry, skill.Metadata.Name)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func (s *Store) LoadAssignments() ([]AgentAssignments, error) {
	if strings.TrimSpace(s.root) == "" {
		return nil, fmt.Errorf("%w: storage root is required", ErrInvalidAssignments)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadAssignments()
}

func (s *Store) loadAssignments() ([]AgentAssignments, error) {
	doc := assignmentsDocument{}
	if err := readJSONDocument(s.AssignmentsPath(), &doc); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []AgentAssignments{}, nil
		}
		return nil, fmt.Errorf("load skill assignments: %w", err)
	}
	if doc.SchemaVersion != AssignmentsSchemaVersion {
		return nil, fmt.Errorf("%w: unsupported schema version %d", ErrInvalidAssignments, doc.SchemaVersion)
	}
	if doc.Assignments == nil {
		doc.Assignments = []AgentAssignments{}
	}
	if err := validateAssignments(doc.Assignments); err != nil {
		return nil, err
	}
	return doc.Assignments, nil
}

func (s *Store) SaveAssignments(assignments []AgentAssignments) error {
	if strings.TrimSpace(s.root) == "" {
		return fmt.Errorf("%w: storage root is required", ErrInvalidAssignments)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if assignments == nil {
		assignments = []AgentAssignments{}
	}
	if err := validateAssignments(assignments); err != nil {
		return err
	}
	doc := assignmentsDocument{SchemaVersion: AssignmentsSchemaVersion, Assignments: assignments}
	return writeJSONAtomic(s.AssignmentsPath(), doc)
}

// UpdateAssignments applies a serialized read-modify-write for one agent while
// preserving every other agent's assignment document.
func (s *Store) UpdateAssignments(agentID string, update func(*AgentAssignments) error) (AgentAssignments, error) {
	agentID = strings.TrimSpace(agentID)
	if !validAgentID(agentID) {
		return AgentAssignments{}, fmt.Errorf("%w: invalid agent ID", ErrInvalidAssignments)
	}
	if strings.TrimSpace(s.root) == "" {
		return AgentAssignments{}, fmt.Errorf("%w: storage root is required", ErrInvalidAssignments)
	}
	if update == nil {
		return AgentAssignments{}, fmt.Errorf("%w: update callback is required", ErrInvalidAssignments)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	all, err := s.loadAssignments()
	if err != nil {
		return AgentAssignments{}, err
	}
	index := -1
	for i := range all {
		if all[i].AgentID == agentID {
			index = i
			break
		}
	}
	current := AgentAssignments{AgentID: agentID}
	if index >= 0 {
		current = cloneAssignments(all[index])
	}
	if err := update(&current); err != nil {
		return AgentAssignments{}, err
	}
	current.AgentID = agentID
	if err := validateAssignments([]AgentAssignments{current}); err != nil {
		return AgentAssignments{}, err
	}
	if index >= 0 {
		all[index] = current
	} else {
		all = append(all, current)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].AgentID < all[j].AgentID })
	if err := writeJSONAtomic(s.AssignmentsPath(), assignmentsDocument{
		SchemaVersion: AssignmentsSchemaVersion,
		Assignments:   all,
	}); err != nil {
		return AgentAssignments{}, err
	}
	return cloneAssignments(current), nil
}

func cloneAssignments(value AgentAssignments) AgentAssignments {
	clone := AgentAssignments{AgentID: value.AgentID}
	if value.GlobalEnabled != nil {
		clone.GlobalEnabled = make(map[string]bool, len(value.GlobalEnabled))
		for name, enabled := range value.GlobalEnabled {
			clone.GlobalEnabled[name] = enabled
		}
	}
	if value.LocalEnabled != nil {
		clone.LocalEnabled = make(map[string]bool, len(value.LocalEnabled))
		for name, enabled := range value.LocalEnabled {
			clone.LocalEnabled[name] = enabled
		}
	}
	return clone
}

func validateAssignments(assignments []AgentAssignments) error {
	seenAgents := make(map[string]struct{}, len(assignments))
	for _, assignment := range assignments {
		if !validAgentID(assignment.AgentID) {
			return fmt.Errorf("%w: agent ID is required and must be a safe identifier", ErrInvalidAssignments)
		}
		if _, exists := seenAgents[assignment.AgentID]; exists {
			return fmt.Errorf("%w: duplicate assignments for agent %q", ErrInvalidAssignments, assignment.AgentID)
		}
		seenAgents[assignment.AgentID] = struct{}{}
		for name := range assignment.GlobalEnabled {
			if !skillNamePattern.MatchString(name) || len(name) > 64 {
				return fmt.Errorf("%w: invalid global skill name %q", ErrInvalidAssignments, name)
			}
		}
		for name := range assignment.LocalEnabled {
			if !skillNamePattern.MatchString(name) || len(name) > 64 {
				return fmt.Errorf("%w: invalid local skill name %q", ErrInvalidAssignments, name)
			}
		}
	}
	return nil
}

func validAgentID(value string) bool {
	return ValidateAgentID(value) == nil
}

func readJSONDocument(path string, target any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxStoreFileSize+1))
	if err != nil {
		return err
	}
	if len(data) > maxStoreFileSize {
		return fmt.Errorf("document exceeds %d bytes", maxStoreFileSize)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("multiple JSON values are not supported")
		}
		return err
	}
	return nil
}

func writeJSONAtomic(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create skill data directory: %w", err)
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode skill data: %w", err)
	}
	data = append(data, '\n')

	temp, err := os.CreateTemp(dir, ".skills-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary skill data file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set skill data permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write temporary skill data: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("flush temporary skill data: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary skill data: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("replace skill data file: %w", err)
	}
	return nil
}
