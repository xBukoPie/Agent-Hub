package skillservice

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

var (
	ErrSkillNotReviewed = errors.New("skill has not been reviewed")
	ErrSkillPackageChanged = errors.New("skill package changed since review")
)

// SkillPreview contains inert instructions for explicit user inspection.
// The checksum covers SKILL.md and every regular file in the package.
type SkillPreview struct {
	Metadata     skills.Metadata  `json:"metadata"`
	Scope        skills.Scope     `json:"scope"`
	AgentID      string           `json:"agentId,omitempty"`
	Trust        skills.TrustState `json:"trust"`
	Instructions string           `json:"instructions"`
	Checksum     string           `json:"checksum"`
}

// SkillInstructions is returned only after the skill has been reviewed and
// its complete package checksum has been verified again.
type SkillInstructions struct {
	Metadata     skills.Metadata `json:"metadata"`
	Scope        skills.Scope    `json:"scope"`
	AgentID      string          `json:"agentId,omitempty"`
	Instructions string          `json:"instructions"`
	Checksum     string          `json:"checksum"`
}

// PreviewSkillInstructions loads SKILL.md for inspection without activating it.
// It never executes scripts or grants the skill any tools.
func (s *Service) PreviewSkillInstructions(agentID string, scope skills.Scope, skillName string) (SkillPreview, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return SkillPreview{}, err
	}

	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	item, index, registry, err := s.findSkillLocked(scope, agentID, skillName)
	if err != nil {
		return SkillPreview{}, err
	}
	if item.Trust == skills.TrustBlocked {
		return SkillPreview{}, errors.New("blocked skills cannot be previewed or activated")
	}
	metadata, instructions, checksum, err := skills.LoadSkillPackage(item.Root, item.Metadata.Name)
	if err != nil {
		if item.Trust == skills.TrustReviewed {
			if resetErr := s.persistUnreviewed(registry, index, item); resetErr != nil {
				return SkillPreview{}, fmt.Errorf("skill package could not be read (%v); failed to reset trust: %w", err, resetErr)
			}
		}
		return SkillPreview{}, err
	}
	if !reflect.DeepEqual(metadata, item.Metadata) {
		if item.Trust == skills.TrustReviewed {
			if resetErr := s.persistUnreviewed(registry, index, item); resetErr != nil {
				return SkillPreview{}, resetErr
			}
		}
		return SkillPreview{}, errors.New("skill metadata changed; refresh installed skills before reviewing")
	}

	trust := item.Trust
	if trust == skills.TrustReviewed && item.Checksum != checksum {
		item, err = s.persistUnreviewed(registry, index, item)
		if err != nil {
			return SkillPreview{}, err
		}
		trust = skills.TrustUnreviewed
	}
	return SkillPreview{
		Metadata: metadata, Scope: item.Scope, AgentID: item.AgentID,
		Trust: trust, Instructions: instructions, Checksum: checksum,
	}, nil
}

// MarkSkillReviewed records an explicit user review for the exact package
// checksum returned by PreviewSkillInstructions.
func (s *Service) MarkSkillReviewed(agentID string, scope skills.Scope, skillName, expectedChecksum string) (skills.InstalledSkill, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return skills.InstalledSkill{}, err
	}
	if expectedChecksum == "" {
		return skills.InstalledSkill{}, errors.New("preview checksum is required")
	}

	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	item, index, registry, err := s.findSkillLocked(scope, agentID, skillName)
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	if item.Trust == skills.TrustBlocked {
		return skills.InstalledSkill{}, errors.New("blocked skills cannot be marked reviewed")
	}
	metadata, _, checksum, err := skills.LoadSkillPackage(item.Root, item.Metadata.Name)
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	if checksum != expectedChecksum || !reflect.DeepEqual(metadata, item.Metadata) {
		return skills.InstalledSkill{}, ErrSkillPackageChanged
	}
	item.Trust = skills.TrustReviewed
	item.Checksum = checksum
	registry.Skills[index] = item
	if err := s.store.SaveRegistry(registry); err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("save skill review: %w", err)
	}
	s.mu.Lock()
	s.registry = registry
	s.mu.Unlock()
	return item, nil
}

// LoadSkillInstructions activates a reviewed skill for an agent. It verifies
// the full package checksum before returning instructions to the caller.
func (s *Service) LoadSkillInstructions(agentID string, scope skills.Scope, skillName string) (SkillInstructions, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return SkillInstructions{}, err
	}

	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	item, index, registry, err := s.findSkillLocked(scope, agentID, skillName)
	if err != nil {
		return SkillInstructions{}, err
	}
	if item.Trust == skills.TrustBlocked {
		return SkillInstructions{}, errors.New("blocked skills cannot be activated")
	}
	if item.Trust != skills.TrustReviewed || item.Checksum == "" {
		return SkillInstructions{}, ErrSkillNotReviewed
	}
	if err := s.ensureAssigned(agentID, item); err != nil {
		return SkillInstructions{}, err
	}

	metadata, instructions, checksum, err := skills.LoadSkillPackage(item.Root, item.Metadata.Name)
	if err != nil {
		item.Trust = skills.TrustUnreviewed
		item.Checksum = ""
		registry.Skills[index] = item
		if saveErr := s.store.SaveRegistry(registry); saveErr != nil {
			return SkillInstructions{}, fmt.Errorf("skill package is unsafe or unreadable (%v); additionally failed to persist trust reset: %w", err, saveErr)
		}
		s.mu.Lock()
		s.registry = registry
		s.mu.Unlock()
		return SkillInstructions{}, err
	}
	if checksum != item.Checksum || !reflect.DeepEqual(metadata, item.Metadata) {
		item.Trust = skills.TrustUnreviewed
		item.Checksum = ""
		registry.Skills[index] = item
		if saveErr := s.store.SaveRegistry(registry); saveErr != nil {
			return SkillInstructions{}, fmt.Errorf("%w; additionally failed to persist trust reset: %v", ErrSkillPackageChanged, saveErr)
		}
		s.mu.Lock()
		s.registry = registry
		s.mu.Unlock()
		return SkillInstructions{}, ErrSkillPackageChanged
	}
	return SkillInstructions{
		Metadata: metadata, Scope: item.Scope, AgentID: item.AgentID,
		Instructions: instructions, Checksum: checksum,
	}, nil
}

func (s *Service) persistUnreviewed(registry skills.Registry, index int, item skills.InstalledSkill) (skills.InstalledSkill, error) {
	item.Trust = skills.TrustUnreviewed
	item.Checksum = ""
	registry.Skills[index] = item
	if err := s.store.SaveRegistry(registry); err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("persist skill trust reset: %w", err)
	}
	s.mu.Lock()
	s.registry = registry
	s.mu.Unlock()
	return item, nil
}

func (s *Service) findSkill(scope skills.Scope, agentID, skillName string) (skills.InstalledSkill, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.ready {
		return skills.InstalledSkill{}, errors.New("skill service is not ready")
	}
	for _, item := range s.registry.Skills {
		if item.Scope == scope && item.AgentID == skillAgentID(scope, agentID) && item.Metadata.Name == skillName {
			return item, nil
		}
	}
	return skills.InstalledSkill{}, fmt.Errorf("%w: %s", ErrSkillNotFound, skillName)
}

func (s *Service) findSkillLocked(scope skills.Scope, agentID, skillName string) (skills.InstalledSkill, int, skills.Registry, error) {
	s.mu.RLock()
	if !s.ready {
		s.mu.RUnlock()
		return skills.InstalledSkill{}, -1, skills.Registry{}, errors.New("skill service is not ready")
	}
	registry := skills.Registry{SchemaVersion: s.registry.SchemaVersion, Skills: append([]skills.InstalledSkill(nil), s.registry.Skills...)}
	s.mu.RUnlock()
	for index, item := range registry.Skills {
		if item.Scope == scope && item.AgentID == skillAgentID(scope, agentID) && item.Metadata.Name == skillName {
			return item, index, registry, nil
		}
	}
	return skills.InstalledSkill{}, -1, skills.Registry{}, fmt.Errorf("%w: %s", ErrSkillNotFound, skillName)
}

func skillAgentID(scope skills.Scope, agentID string) string {
	if scope == skills.ScopeGlobal {
		return ""
	}
	return agentID
}

func (s *Service) ensureAssigned(agentID string, skill skills.InstalledSkill) error {
	effective, err := s.GetAgentSkills(agentID)
	if err != nil {
		return err
	}
	for _, item := range effective {
		if item.Scope == skill.Scope && item.AgentID == skill.AgentID && item.Metadata.Name == skill.Metadata.Name {
			return nil
		}
	}
	return errors.New("skill is disabled for this agent")
}
