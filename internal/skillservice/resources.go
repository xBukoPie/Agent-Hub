package skillservice

import (
	"encoding/base64"
	"errors"
	"fmt"
	"reflect"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

// SkillResourceContent contains one requested resource. Binary files are
// base64-encoded so the Wails bridge can transport them safely as JSON.
type SkillResourceContent struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Encoding  string `json:"encoding"`
	MediaType string `json:"mediaType"`
	Checksum  string `json:"checksum"`
}

// ListSkillResources returns resource metadata for an enabled, reviewed skill.
// It does not return file contents.
func (s *Service) ListSkillResources(agentID string, scope skills.Scope, skillName string) ([]skills.Resource, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return nil, err
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	item, _, _, err := s.verifiedSkillForResource(agentID, scope, skillName)
	if err != nil {
		return nil, err
	}
	resources, err := skills.ListSkillResources(item.Root)
	if err != nil {
		if verifyErr := s.verifyResourcePackage(agentID, scope, skillName, item); verifyErr != nil {
			return nil, verifyErr
		}
		return nil, err
	}
	if err := s.verifyResourcePackage(agentID, scope, skillName, item); err != nil {
		return nil, err
	}
	return resources, nil
}

// ReadSkillResource returns one explicitly requested resource from an enabled,
// reviewed skill. It never executes the file, including scripts.
func (s *Service) ReadSkillResource(agentID string, scope skills.Scope, skillName, relativePath string) (SkillResourceContent, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return SkillResourceContent{}, err
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	item, _, _, err := s.verifiedSkillForResource(agentID, scope, skillName)
	if err != nil {
		return SkillResourceContent{}, err
	}
	resource, err := skills.ReadSkillResource(item.Root, relativePath)
	if err != nil {
		if verifyErr := s.verifyResourcePackage(agentID, scope, skillName, item); verifyErr != nil {
			return SkillResourceContent{}, verifyErr
		}
		return SkillResourceContent{}, err
	}
	// Re-hash after reading to avoid returning a file that changed during the
	// resource read. Any detected change invalidates the prior review.
	if err := s.verifyResourcePackage(agentID, scope, skillName, item); err != nil {
		return SkillResourceContent{}, err
	}

	content := string(resource.Bytes)
	encoding := "utf-8"
	if !resource.IsText {
		content = base64.StdEncoding.EncodeToString(resource.Bytes)
		encoding = "base64"
	}
	return SkillResourceContent{
		Path: resource.Path, Content: content, Encoding: encoding,
		MediaType: resource.MediaType, Checksum: item.Checksum,
	}, nil
}

func (s *Service) verifiedSkillForResource(agentID string, scope skills.Scope, skillName string) (skills.InstalledSkill, int, skills.Registry, error) {
	item, index, registry, err := s.findSkillLocked(scope, agentID, skillName)
	if err != nil {
		return skills.InstalledSkill{}, -1, skills.Registry{}, err
	}
	if item.Trust == skills.TrustBlocked {
		return skills.InstalledSkill{}, -1, skills.Registry{}, errors.New("blocked skills cannot expose resources")
	}
	if item.Trust != skills.TrustReviewed || item.Checksum == "" {
		return skills.InstalledSkill{}, -1, skills.Registry{}, ErrSkillNotReviewed
	}
	if err := s.ensureAssigned(agentID, item); err != nil {
		return skills.InstalledSkill{}, -1, skills.Registry{}, err
	}
	if err := s.verifyResourcePackage(agentID, scope, skillName, item); err != nil {
		return skills.InstalledSkill{}, -1, skills.Registry{}, err
	}
	return item, index, registry, nil
}

func (s *Service) verifyResourcePackage(agentID string, scope skills.Scope, skillName string, item skills.InstalledSkill) error {
	metadata, _, checksum, err := skills.LoadSkillPackage(item.Root, item.Metadata.Name)
	if err != nil {
		return s.invalidateResourceTrust(agentID, scope, skillName, err)
	}
	if checksum != item.Checksum || !reflect.DeepEqual(metadata, item.Metadata) {
		return s.invalidateResourceTrust(agentID, scope, skillName, ErrSkillPackageChanged)
	}
	return nil
}

func (s *Service) invalidateResourceTrust(agentID string, scope skills.Scope, skillName string, cause error) error {
	item, index, registry, err := s.findSkillLocked(scope, agentID, skillName)
	if err != nil {
		return fmt.Errorf("%v; additionally failed to locate skill for trust reset: %w", cause, err)
	}
	if item.Trust == skills.TrustReviewed {
		if _, resetErr := s.persistUnreviewed(registry, index, item); resetErr != nil {
			return fmt.Errorf("%v; additionally failed to reset trust: %w", cause, resetErr)
		}
	}
	return cause
}
