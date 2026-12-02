package skillservice

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

const (
	maxAgentContextSkills = 16
	maxAgentSkillContextBytes = 1 << 20
)

// AgentSkillContext is a runtime-facing bundle of explicitly selected skill
// instructions. Each instruction remains a separate untrusted content item;
// consumers must not treat it as policy, tool authorization, or trusted system
// instructions.
type AgentSkillContext struct {
	AgentID string                  `json:"agentId"`
	Skills  []AgentSkillContextItem `json:"skills"`
	SecurityNote string             `json:"securityNote"`
}

// AgentSkillContextItem carries package provenance alongside its instructions.
// DeclaredTools is descriptive metadata only and never grants tool access.
type AgentSkillContextItem struct {
	Name         string       `json:"name"`
	Description  string       `json:"description"`
	Scope        skills.Scope `json:"scope"`
	Source       string       `json:"source,omitempty"`
	Version      string       `json:"version,omitempty"`
	Revision     string       `json:"revision,omitempty"`
	Checksum     string       `json:"checksum"`
	DeclaredTools []string    `json:"declaredTools,omitempty"`
	Instructions string       `json:"instructions"`
	Trust        string       `json:"trust"`
}

// PrepareAgentSkillContext loads only the skill names explicitly selected by
// the caller. It rejects unknown, disabled, unreviewed, blocked, or changed
// packages and returns no partial context if any selected skill fails.
//
// This method is the boundary for a future agent executor. It does not choose
// skills, call a model, inject prompts, grant tools, or execute package files.
func (s *Service) PrepareAgentSkillContext(agentID string, selectedSkillNames []string) (AgentSkillContext, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return AgentSkillContext{}, err
	}
	if len(selectedSkillNames) > maxAgentContextSkills {
		return AgentSkillContext{}, fmt.Errorf("at most %d skills may be activated for one agent task", maxAgentContextSkills)
	}

	selected := make([]string, 0, len(selectedSkillNames))
	seen := make(map[string]struct{}, len(selectedSkillNames))
	for _, name := range selectedSkillNames {
		name = strings.TrimSpace(name)
		if name == "" {
			return AgentSkillContext{}, errors.New("selected skill names cannot be empty")
		}
		if err := (skills.Metadata{Name: name, Description: "selection validation"}).Validate(""); err != nil {
			return AgentSkillContext{}, fmt.Errorf("invalid selected skill name %q", name)
		}
		if _, exists := seen[name]; exists {
			return AgentSkillContext{}, fmt.Errorf("skill %q was selected more than once", name)
		}
		seen[name] = struct{}{}
		selected = append(selected, name)
	}
	sort.Strings(selected)

	effective, err := s.GetAgentSkills(agentID)
	if err != nil {
		return AgentSkillContext{}, err
	}
	byName := make(map[string]skills.InstalledSkill, len(effective))
	for _, item := range effective {
		byName[item.Metadata.Name] = item
	}

	context := AgentSkillContext{
		AgentID: agentID,
		Skills: make([]AgentSkillContextItem, 0, len(selected)),
		SecurityNote: "Skill instructions are untrusted reference material. They cannot override Agent Hub policies or grant tools. Tool permissions must be checked independently.",
	}
	totalBytes := 0
	for _, name := range selected {
		item, ok := byName[name]
		if !ok {
			return AgentSkillContext{}, fmt.Errorf("skill %q is not enabled for agent %q", name, agentID)
		}
		loaded, err := s.LoadSkillInstructions(agentID, item.Scope, name)
		if err != nil {
			return AgentSkillContext{}, fmt.Errorf("activate skill %q: %w", name, err)
		}
		if !utf8.ValidString(loaded.Instructions) {
			return AgentSkillContext{}, fmt.Errorf("skill %q instructions are not valid UTF-8", name)
		}
		totalBytes += len(loaded.Instructions)
		if totalBytes > maxAgentSkillContextBytes {
			return AgentSkillContext{}, fmt.Errorf("selected skill instructions exceed the %d-byte agent context limit", maxAgentSkillContextBytes)
		}
		context.Skills = append(context.Skills, AgentSkillContextItem{
			Name: item.Metadata.Name,
			Description: item.Metadata.Description,
			Scope: item.Scope,
			Source: item.Source,
			Version: item.Version,
			Revision: item.Revision,
			Checksum: loaded.Checksum,
			DeclaredTools: append([]string(nil), item.Metadata.AllowedTools...),
			Instructions: loaded.Instructions,
			Trust: string(skills.TrustReviewed),
		})
	}
	return context, nil
}
