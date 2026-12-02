package skills

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type Scope string

const (
	ScopeGlobal Scope = "global"
	ScopeAgent  Scope = "agent"
)

type TrustState string

const (
	TrustUnreviewed TrustState = "unreviewed"
	TrustReviewed   TrustState = "reviewed"
	TrustBlocked    TrustState = "blocked"
)

var (
	skillNamePattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	agentIDPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// ValidateAgentID rejects identifiers that are unsafe or ambiguous in skill paths.
func ValidateAgentID(value string) error {
	if !agentIDPattern.MatchString(value) || value == "." || value == ".." {
		return fmt.Errorf("invalid agent ID")
	}
	return nil
}

// Metadata mirrors the portable Agent Skills SKILL.md frontmatter fields.
// AllowedTools is descriptive metadata, never an authorization grant.
type Metadata struct {
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	License       string            `json:"license,omitempty"`
	Compatibility string            `json:"compatibility,omitempty"`
	Values        map[string]string `json:"metadata,omitempty"`
	AllowedTools  []string          `json:"allowedTools,omitempty"`
}

// PendingUpdate records a validated package staged separately from the
// installed skill. The staged directory is derived from the skill identity;
// its contents are re-hashed before preview and apply.
type PendingUpdate struct {
	Metadata Metadata  `json:"metadata"`
	BaseChecksum string `json:"baseChecksum"`
	Checksum string    `json:"checksum"`
	Revision string    `json:"revision"`
	StagedAt time.Time `json:"stagedAt"`
}

// InstalledSkill describes a skill package without embedding its files.
// Root is a local package directory and must be checked before reading resources.
type InstalledSkill struct {
	Metadata      Metadata       `json:"metadata"`
	Scope         Scope          `json:"scope"`
	AgentID       string         `json:"agentId,omitempty"`
	Root          string         `json:"root"`
	Source        string         `json:"source,omitempty"`
	Version       string         `json:"version,omitempty"`
	Revision      string         `json:"revision,omitempty"`
	Checksum      string         `json:"checksum,omitempty"`
	Trust         TrustState     `json:"trust"`
	InstalledAt   time.Time      `json:"installedAt"`
	UpdatedAt     time.Time      `json:"updatedAt,omitempty"`
	PendingUpdate *PendingUpdate `json:"pendingUpdate,omitempty"`
}

// AgentAssignments stores per-agent overrides. Global skills are enabled by
// default; a false GlobalEnabled entry disables one for this agent. Agent-local
// skills are enabled by default; a false LocalEnabled entry disables one.
type AgentAssignments struct {
	AgentID       string          `json:"agentId"`
	GlobalEnabled map[string]bool `json:"globalEnabled,omitempty"`
	LocalEnabled  map[string]bool `json:"localEnabled,omitempty"`
}

var (
	ErrInvalidMetadata = errors.New("invalid skill metadata")
	ErrInvalidScope    = errors.New("invalid skill installation scope")
	ErrSkillConflict   = errors.New("duplicate effective skill name")
)

func (m Metadata) Validate(directoryName string) error {
	if !skillNamePattern.MatchString(m.Name) || len(m.Name) > 64 {
		return fmt.Errorf("%w: name must be 1-64 lowercase letters, digits, or single hyphens", ErrInvalidMetadata)
	}
	if directoryName != "" && directoryName != m.Name {
		return fmt.Errorf("%w: skill name %q must match directory %q", ErrInvalidMetadata, m.Name, directoryName)
	}
	if strings.TrimSpace(m.Description) == "" || len(m.Description) > 1024 {
		return fmt.Errorf("%w: description must contain 1-1024 characters", ErrInvalidMetadata)
	}
	if len(m.Compatibility) > 500 {
		return fmt.Errorf("%w: compatibility exceeds 500 characters", ErrInvalidMetadata)
	}
	for key, value := range m.Values {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("%w: metadata keys cannot be empty", ErrInvalidMetadata)
		}
		if len(key) > 128 || len(value) > 2048 {
			return fmt.Errorf("%w: metadata entry is too large", ErrInvalidMetadata)
		}
	}
	for _, tool := range m.AllowedTools {
		if strings.TrimSpace(tool) == "" {
			return fmt.Errorf("%w: allowed-tools entries cannot be empty", ErrInvalidMetadata)
		}
	}
	return nil
}

func (s InstalledSkill) Validate() error {
	if err := s.Metadata.Validate(""); err != nil {
		return err
	}
	switch s.Scope {
	case ScopeGlobal:
		if strings.TrimSpace(s.AgentID) != "" {
			return fmt.Errorf("%w: global skills cannot have an agent ID", ErrInvalidScope)
		}
	case ScopeAgent:
		if err := ValidateAgentID(s.AgentID); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidScope, err)
		}
	default:
		return fmt.Errorf("%w: %q", ErrInvalidScope, s.Scope)
	}
	switch s.Trust {
	case "", TrustUnreviewed, TrustReviewed, TrustBlocked:
	default:
		return fmt.Errorf("invalid skill trust state %q", s.Trust)
	}
	return nil
}
