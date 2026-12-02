package skillservice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sort"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

var ErrSkillNotFound = errors.New("skill not found")

func DefaultStorePath() (string, error) {
	return skills.DefaultStorePath()
}

// Service exposes safe skill metadata, per-agent assignments, and explicitly
// requested instruction preview/review operations. It never executes skill scripts.
type Service struct {
	store  *skills.Store
	root   string
	logger *slog.Logger

	refreshMu sync.Mutex
	mu        sync.RWMutex
	ready     bool
	registry skills.Registry
}

func New(root string, logger *slog.Logger) *Service {
	return &Service{
		store:  skills.NewStore(root),
		root:   root,
		logger: logger,
		registry: skills.Registry{
			SchemaVersion: skills.RegistrySchemaVersion,
			Skills:        []skills.InstalledSkill{},
		},
	}
}

func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if _, err := s.refresh(); err != nil {
		// Skill packages are an optional subsystem. Keep the main application
		// available while refusing to expose partially discovered skill data.
		if s.logger != nil {
			s.logger.Error("skill service unavailable during startup", "error", err)
		}
		return nil
	}
	if s.logger != nil {
		s.mu.RLock()
		count := len(s.registry.Skills)
		s.mu.RUnlock()
		s.logger.Info("skill service started", "installed_skills", count, "skills_root", s.root)
	}
	return nil
}

// RefreshSkills rescans package metadata and updates the local registry. It
// never loads instruction bodies or executes package resources.
func (s *Service) RefreshSkills() ([]skills.InstalledSkill, error) {
	return s.refresh()
}

func (s *Service) refresh() ([]skills.InstalledSkill, error) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	discovered, err := skills.DiscoverInstalledSkills(s.root)
	if err != nil {
		return nil, fmt.Errorf("discover installed skills: %w", err)
	}
	registry, err := s.store.LoadRegistry()
	if err != nil {
		return nil, fmt.Errorf("load skill registry: %w", err)
	}
	merged, changed := reconcileRegistry(registry, discovered)
	if changed {
		if err := s.store.SaveRegistry(merged); err != nil {
			return nil, fmt.Errorf("persist discovered skill registry: %w", err)
		}
	}

	s.mu.Lock()
	s.registry = merged
	s.ready = true
	result := append([]skills.InstalledSkill(nil), merged.Skills...)
	s.mu.Unlock()
	return result, nil
}

func (s *Service) ServiceShutdown() error {
	if s.logger != nil {
		s.logger.Info("skill service stopped")
	}
	return nil
}

func reconcileRegistry(existing skills.Registry, discovered []skills.InstalledSkill) (skills.Registry, bool) {
	previous := make(map[string]skills.InstalledSkill, len(existing.Skills))
	for _, item := range existing.Skills {
		previous[skillIdentity(item)] = item
	}

	next := make([]skills.InstalledSkill, 0, len(discovered))
	for _, item := range discovered {
		if old, ok := previous[skillIdentity(item)]; ok && old.Root == item.Root {
			// A block decision remains fail-closed even if package metadata changes.
			if old.Trust == skills.TrustBlocked {
				item.Trust = skills.TrustBlocked
			}
			if reflect.DeepEqual(old.Metadata, item.Metadata) {
				// Keep review state only when a checksum was recorded. Activation
				// re-hashes the complete package before returning instructions.
				if old.Trust == skills.TrustReviewed && old.Checksum != "" {
					item.Trust = skills.TrustReviewed
				}
				item.Source = old.Source
				item.Version = old.Version
				item.Revision = old.Revision
				item.Checksum = old.Checksum
				item.InstalledAt = old.InstalledAt
				item.UpdatedAt = old.UpdatedAt
				if old.PendingUpdate != nil {
					pending := *old.PendingUpdate
					item.PendingUpdate = &pending
				}
			}
		}
		next = append(next, item)
	}
	sort.Slice(next, func(i, j int) bool {
		if next[i].Scope != next[j].Scope {
			return next[i].Scope == skills.ScopeGlobal
		}
		if next[i].AgentID != next[j].AgentID {
			return next[i].AgentID < next[j].AgentID
		}
		return next[i].Metadata.Name < next[j].Metadata.Name
	})
	changed := !reflect.DeepEqual(existing.Skills, next) || existing.SchemaVersion != skills.RegistrySchemaVersion
	return skills.Registry{SchemaVersion: skills.RegistrySchemaVersion, Skills: next}, changed
}

func skillIdentity(item skills.InstalledSkill) string {
	return string(item.Scope) + "\x00" + item.AgentID + "\x00" + item.Metadata.Name
}

func (s *Service) ListInstalledSkills() ([]skills.InstalledSkill, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.ready {
		return nil, errors.New("skill service is not ready")
	}
	result := append([]skills.InstalledSkill(nil), s.registry.Skills...)
	return result, nil
}

// GetAgentSkillAssignments returns the stored overrides for one agent.
// Missing assignment documents produce the default (all enabled) state.
func (s *Service) GetAgentSkillAssignments(agentID string) (skills.AgentAssignments, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return skills.AgentAssignments{}, err
	}
	s.mu.RLock()
	ready := s.ready
	s.mu.RUnlock()
	if !ready {
		return skills.AgentAssignments{}, errors.New("skill service is not ready")
	}
	all, err := s.store.LoadAssignments()
	if err != nil {
		return skills.AgentAssignments{}, err
	}
	for _, assignment := range all {
		if assignment.AgentID == agentID {
			return assignment, nil
		}
	}
	return skills.AgentAssignments{AgentID: agentID}, nil
}

// GetAgentSkills returns the effective metadata for an agent. It does not load
// SKILL.md instruction bodies or execute any package content.
func (s *Service) GetAgentSkills(agentID string) ([]skills.InstalledSkill, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return nil, err
	}
	s.mu.RLock()
	if !s.ready {
		s.mu.RUnlock()
		return nil, errors.New("skill service is not ready")
	}
	registry := append([]skills.InstalledSkill(nil), s.registry.Skills...)
	s.mu.RUnlock()

	assignments, err := s.store.LoadAssignments()
	if err != nil {
		return nil, err
	}
	assignment := skills.AgentAssignments{AgentID: agentID}
	for _, candidate := range assignments {
		if candidate.AgentID == agentID {
			assignment = candidate
			break
		}
	}
	var global, local []skills.InstalledSkill
	for _, item := range registry {
		switch item.Scope {
		case skills.ScopeGlobal:
			global = append(global, item)
		case skills.ScopeAgent:
			if item.AgentID == agentID {
				local = append(local, item)
			}
		}
	}
	return skills.ResolveEffectiveSkills(agentID, global, local, assignment)
}

func (s *Service) SetGlobalSkillEnabled(agentID, skillName string, enabled bool) (skills.AgentAssignments, error) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	if !validAgentID(agentID) || !validSkillName(skillName) {
		return skills.AgentAssignments{}, errors.New("valid agent ID and skill name are required")
	}
	if !s.hasSkill(skills.ScopeGlobal, "", skillName) {
		return skills.AgentAssignments{}, fmt.Errorf("%w: global skill %q", ErrSkillNotFound, skillName)
	}
	return s.store.UpdateAssignments(agentID, func(value *skills.AgentAssignments) error {
		if value.GlobalEnabled == nil {
			value.GlobalEnabled = make(map[string]bool)
		}
		value.GlobalEnabled[skillName] = enabled
		return nil
	})
}

func (s *Service) SetAgentSkillEnabled(agentID, skillName string, enabled bool) (skills.AgentAssignments, error) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	if !validAgentID(agentID) || !validSkillName(skillName) {
		return skills.AgentAssignments{}, errors.New("valid agent ID and skill name are required")
	}
	if !s.hasSkill(skills.ScopeAgent, agentID, skillName) {
		return skills.AgentAssignments{}, fmt.Errorf("%w: agent-local skill %q", ErrSkillNotFound, skillName)
	}
	return s.store.UpdateAssignments(agentID, func(value *skills.AgentAssignments) error {
		if value.LocalEnabled == nil {
			value.LocalEnabled = make(map[string]bool)
		}
		value.LocalEnabled[skillName] = enabled
		return nil
	})
}

func (s *Service) hasSkill(scope skills.Scope, agentID, name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.ready {
		return false
	}
	for _, item := range s.registry.Skills {
		if item.Scope == scope && item.AgentID == agentID && item.Metadata.Name == name && item.Trust != skills.TrustBlocked {
			return true
		}
	}
	return false
}

func validAgentID(value string) bool {
	return skills.ValidateAgentID(value) == nil
}

func validSkillName(value string) bool {
	return value != "" && len(value) <= 64 && skillNamePatternMatch(value)
}

func skillNamePatternMatch(value string) bool {
	if value == "" || value[0] == '-' || value[len(value)-1] == '-' {
		return false
	}
	previousHyphen := false
	for _, r := range value {
		if r == '-' {
			if previousHyphen {
				return false
			}
			previousHyphen = true
			continue
		}
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
		previousHyphen = false
	}
	return true
}
