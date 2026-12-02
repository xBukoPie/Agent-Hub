package skills

import (
	"fmt"
	"sort"
	"strings"
)

// ResolveEffectiveSkills returns the skills available to one agent. Global
// skills are enabled unless explicitly disabled. Agent-local skills are
// included only for their owning agent and are enabled unless disabled.
// A local skill may reuse a global name only when that global skill is disabled.
func ResolveEffectiveSkills(agentID string, global, agentLocal []InstalledSkill, assignments AgentAssignments) ([]InstalledSkill, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, fmt.Errorf("agent ID is required")
	}
	if assignments.AgentID != "" && assignments.AgentID != agentID {
		return nil, fmt.Errorf("assignment agent ID %q does not match %q", assignments.AgentID, agentID)
	}

	effective := make(map[string]InstalledSkill, len(global)+len(agentLocal))
	for _, skill := range global {
		if err := skill.Validate(); err != nil {
			return nil, err
		}
		if skill.Trust == TrustBlocked {
			continue
		}
		if skill.Scope != ScopeGlobal {
			return nil, fmt.Errorf("%w: %q is not global", ErrInvalidScope, skill.Metadata.Name)
		}
		if enabled, exists := assignments.GlobalEnabled[skill.Metadata.Name]; exists && !enabled {
			continue
		}
		if _, exists := effective[skill.Metadata.Name]; exists {
			return nil, fmt.Errorf("%w: %s", ErrSkillConflict, skill.Metadata.Name)
		}
		effective[skill.Metadata.Name] = skill
	}

	for _, skill := range agentLocal {
		if err := skill.Validate(); err != nil {
			return nil, err
		}
		if skill.Trust == TrustBlocked {
			continue
		}
		if skill.Scope != ScopeAgent || skill.AgentID != agentID {
			continue
		}
		if enabled, exists := assignments.LocalEnabled[skill.Metadata.Name]; exists && !enabled {
			continue
		}
		if _, exists := effective[skill.Metadata.Name]; exists {
			return nil, fmt.Errorf("%w: %s", ErrSkillConflict, skill.Metadata.Name)
		}
		effective[skill.Metadata.Name] = skill
	}

	result := make([]InstalledSkill, 0, len(effective))
	for _, skill := range effective {
		result = append(result, skill)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Metadata.Name < result[j].Metadata.Name
	})
	return result, nil
}
