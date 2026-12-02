package agentruntime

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
	"unicode/utf8"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

const (
	agentProfileSchemaVersion = 1
	maxAgentProfiles = 100
	maxAgentProfileStoreBytes = 4 << 20
)

var (
	ErrAgentProfileNotFound = errors.New("agent profile not found")
	ErrInvalidAgentProfile = errors.New("invalid agent profile")
)

type AgentProfile struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Description string `json:"description,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	ProviderID string `json:"providerId,omitempty"`
	ModelID string `json:"modelId,omitempty"`
	SkillNames []string `json:"skillNames,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (p AgentProfile) Validate() error {
	if err := skills.ValidateAgentID(p.ID); err != nil {
		return fmt.Errorf("%w: invalid ID", ErrInvalidAgentProfile)
	}
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > maxAgentNameLength || !utf8.ValidString(p.Name) {
		return fmt.Errorf("%w: name is required and must be at most %d characters", ErrInvalidAgentProfile, maxAgentNameLength)
	}
	if len(p.Description) > 1024 || !utf8.ValidString(p.Description) {
		return fmt.Errorf("%w: description exceeds 1024 characters", ErrInvalidAgentProfile)
	}
	if len(p.Instructions) > maxAgentPromptBytes || !utf8.ValidString(p.Instructions) {
		return fmt.Errorf("%w: instructions exceed 64 KiB", ErrInvalidAgentProfile)
	}
	if strings.TrimSpace(p.ProviderID) != "" && len(p.ProviderID) > 128 {
		return fmt.Errorf("%w: provider ID is too long", ErrInvalidAgentProfile)
	}
	if strings.TrimSpace(p.ModelID) != "" && len(p.ModelID) > 256 {
		return fmt.Errorf("%w: model ID is too long", ErrInvalidAgentProfile)
	}
	if len(p.SkillNames) > maxSelectedSkills {
		return fmt.Errorf("%w: at most %d skills may be assigned", ErrInvalidAgentProfile, maxSelectedSkills)
	}
	seen := make(map[string]struct{}, len(p.SkillNames))
	for _, name := range p.SkillNames {
		if err := (skills.Metadata{Name: name, Description: "profile validation"}).Validate(""); err != nil {
			return fmt.Errorf("%w: invalid skill name %q", ErrInvalidAgentProfile, name)
		}
		if _, ok := seen[name]; ok {
			return fmt.Errorf("%w: duplicate skill %q", ErrInvalidAgentProfile, name)
		}
		seen[name] = struct{}{}
	}
	return nil
}

type profileDocument struct {
	SchemaVersion int `json:"schemaVersion"`
	Profiles []AgentProfile `json:"profiles"`
}

// ProfileStore persists reusable agent definitions separately from task runs.
type ProfileStore struct {
	path string
	mu sync.Mutex
}

func NewProfileStore(path string) *ProfileStore {
	return &ProfileStore{path: path}
}

func DefaultProfileStorePath(settingsPath string) string {
	return filepath.Join(filepath.Dir(settingsPath), "agents.json")
}

func (s *ProfileStore) List() ([]AgentProfile, error) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return nil, fmt.Errorf("%w: profile storage path is required", ErrInvalidAgentProfile)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.load()
	if err != nil { return nil, err }
	profiles := cloneProfiles(doc.Profiles)
	sort.Slice(profiles, func(i, j int) bool {
		if profiles[i].Name != profiles[j].Name { return strings.ToLower(profiles[i].Name) < strings.ToLower(profiles[j].Name) }
		return profiles[i].ID < profiles[j].ID
	})
	return profiles, nil
}

func (s *ProfileStore) Get(id string) (AgentProfile, error) {
	id = strings.TrimSpace(id)
	if err := skills.ValidateAgentID(id); err != nil { return AgentProfile{}, ErrAgentProfileNotFound }
	if s == nil || strings.TrimSpace(s.path) == "" {
		return AgentProfile{}, fmt.Errorf("%w: profile storage path is required", ErrInvalidAgentProfile)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.load()
	if err != nil { return AgentProfile{}, err }
	for _, profile := range doc.Profiles {
		if profile.ID == id { return cloneProfile(profile), nil }
	}
	return AgentProfile{}, ErrAgentProfileNotFound
}

func (s *ProfileStore) Save(profile AgentProfile) (AgentProfile, error) {
	profile.ID = strings.TrimSpace(profile.ID)
	profile.Name = strings.TrimSpace(profile.Name)
	profile.ProviderID = strings.TrimSpace(profile.ProviderID)
	profile.ModelID = strings.TrimSpace(profile.ModelID)
	if err := profile.Validate(); err != nil { return AgentProfile{}, err }
	if s == nil || strings.TrimSpace(s.path) == "" {
		return AgentProfile{}, fmt.Errorf("%w: profile storage path is required", ErrInvalidAgentProfile)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.load()
	if err != nil { return AgentProfile{}, err }
	now := time.Now().UTC()
	found := false
	for i := range doc.Profiles {
		if doc.Profiles[i].ID != profile.ID { continue }
		profile.CreatedAt = doc.Profiles[i].CreatedAt
		if profile.CreatedAt.IsZero() { profile.CreatedAt = now }
		profile.UpdatedAt = now
		doc.Profiles[i] = cloneProfile(profile)
		found = true
		break
	}
	if !found {
		if len(doc.Profiles) >= maxAgentProfiles {
			return AgentProfile{}, fmt.Errorf("%w: no more than %d profiles may be stored", ErrInvalidAgentProfile, maxAgentProfiles)
		}
		profile.CreatedAt = now
		profile.UpdatedAt = now
		doc.Profiles = append(doc.Profiles, cloneProfile(profile))
	}
	if err := s.write(doc); err != nil { return AgentProfile{}, err }
	return cloneProfile(profile), nil
}

func (s *ProfileStore) Delete(id string) error {
	id = strings.TrimSpace(id)
	if err := skills.ValidateAgentID(id); err != nil { return ErrAgentProfileNotFound }
	if s == nil || strings.TrimSpace(s.path) == "" {
		return fmt.Errorf("%w: profile storage path is required", ErrInvalidAgentProfile)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.load()
	if err != nil { return err }
	for i, profile := range doc.Profiles {
		if profile.ID != id { continue }
		doc.Profiles = append(doc.Profiles[:i], doc.Profiles[i+1:]...)
		return s.write(doc)
	}
	return ErrAgentProfileNotFound
}

func (s *ProfileStore) load() (profileDocument, error) {
	doc := profileDocument{SchemaVersion: agentProfileSchemaVersion, Profiles: []AgentProfile{}}
	file, err := os.Open(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { return doc, nil }
		return profileDocument{}, fmt.Errorf("open agent profiles: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxAgentProfileStoreBytes+1))
	if err != nil { return profileDocument{}, err }
	if len(data) > maxAgentProfileStoreBytes { return profileDocument{}, fmt.Errorf("%w: profile document exceeds size limit", ErrInvalidAgentProfile) }
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil { return profileDocument{}, fmt.Errorf("decode agent profiles: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil { return profileDocument{}, errors.New("multiple JSON values are not supported in agent profiles") }
		return profileDocument{}, err
	}
	if doc.SchemaVersion != agentProfileSchemaVersion { return profileDocument{}, fmt.Errorf("%w: unsupported schema version %d", ErrInvalidAgentProfile, doc.SchemaVersion) }
	if doc.Profiles == nil { doc.Profiles = []AgentProfile{} }
	if len(doc.Profiles) > maxAgentProfiles { return profileDocument{}, fmt.Errorf("%w: too many profiles", ErrInvalidAgentProfile) }
	seen := make(map[string]struct{}, len(doc.Profiles))
	for _, profile := range doc.Profiles {
		if err := profile.Validate(); err != nil { return profileDocument{}, err }
		if profile.CreatedAt.IsZero() || profile.UpdatedAt.IsZero() { return profileDocument{}, fmt.Errorf("%w: profile timestamps are required", ErrInvalidAgentProfile) }
		if _, ok := seen[profile.ID]; ok { return profileDocument{}, fmt.Errorf("%w: duplicate profile ID %q", ErrInvalidAgentProfile, profile.ID) }
		seen[profile.ID] = struct{}{}
	}
	return doc, nil
}

func (s *ProfileStore) write(doc profileDocument) error {
	if doc.SchemaVersion == 0 { doc.SchemaVersion = agentProfileSchemaVersion }
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil { return fmt.Errorf("encode agent profiles: %w", err) }
	data = append(data, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil { return fmt.Errorf("create agent data directory: %w", err) }
	temp, err := os.CreateTemp(dir, ".agents-*.tmp")
	if err != nil { return fmt.Errorf("create temporary agent profile file: %w", err) }
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil { _ = temp.Close(); return err }
	if _, err := temp.Write(data); err != nil { _ = temp.Close(); return err }
	if err := temp.Sync(); err != nil { _ = temp.Close(); return err }
	if err := temp.Close(); err != nil { return err }
	if err := os.Rename(tempName, s.path); err != nil { return fmt.Errorf("replace agent profiles: %w", err) }
	return nil
}

func cloneProfiles(profiles []AgentProfile) []AgentProfile {
	result := make([]AgentProfile, len(profiles))
	for i, profile := range profiles { result[i] = cloneProfile(profile) }
	return result
}

func cloneProfile(profile AgentProfile) AgentProfile {
	profile.SkillNames = append([]string(nil), profile.SkillNames...)
	return profile
}
