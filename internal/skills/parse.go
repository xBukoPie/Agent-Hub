package skills

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

const maxSkillFileSize = 1 << 20
const maxFrontmatterSize = 64 << 10
const maxFrontmatterNodes = 10000

var ErrInvalidSkillFile = errors.New("invalid skill file")

type skillFrontmatter struct {
	Name          string            `yaml:"name"`
	Description   string            `yaml:"description"`
	License       string            `yaml:"license"`
	Compatibility string            `yaml:"compatibility"`
	Metadata      map[string]string `yaml:"metadata"`
	AllowedTools  yaml.Node         `yaml:"allowed-tools"`
}

// ParseSkillFile parses a portable SKILL.md file and returns its instruction
// body as inert text. Callers decide when to load that body; it is never executed.
func ParseSkillFile(data []byte, directoryName string) (Metadata, string, error) {
	if len(data) > maxSkillFileSize {
		return Metadata{}, "", fmt.Errorf("%w: file exceeds %d bytes", ErrInvalidSkillFile, maxSkillFileSize)
	}
	if len(data) == 0 {
		return Metadata{}, "", fmt.Errorf("%w: file is empty", ErrInvalidSkillFile)
	}

	lines := bytes.Split(data, []byte("\n"))
	if strings.TrimSuffix(string(lines[0]), "\r") != "---" {
		return Metadata{}, "", fmt.Errorf("%w: YAML frontmatter must start with ---", ErrInvalidSkillFile)
	}

	closing := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSuffix(string(lines[i]), "\r") == "---" {
			closing = i
			break
		}
	}
	if closing < 0 {
		return Metadata{}, "", fmt.Errorf("%w: YAML frontmatter has no closing ---", ErrInvalidSkillFile)
	}

	frontmatter := bytes.Join(lines[1:closing], []byte("\n"))
	if len(frontmatter) > maxFrontmatterSize {
		return Metadata{}, "", fmt.Errorf("%w: frontmatter exceeds %d bytes", ErrInvalidSkillFile, maxFrontmatterSize)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(frontmatter))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		return Metadata{}, "", fmt.Errorf("%w: parse YAML frontmatter: %v", ErrInvalidSkillFile, err)
	}
	if err := ensureSafeYAMLNode(&document, 0, new(int)); err != nil {
		return Metadata{}, "", err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return Metadata{}, "", fmt.Errorf("%w: multiple YAML documents are not supported", ErrInvalidSkillFile)
		}
		return Metadata{}, "", fmt.Errorf("%w: parse YAML frontmatter: %v", ErrInvalidSkillFile, err)
	}

	var parsed skillFrontmatter
	if err := document.Decode(&parsed); err != nil {
		return Metadata{}, "", fmt.Errorf("%w: decode YAML frontmatter: %v", ErrInvalidSkillFile, err)
	}
	allowedTools, err := parseAllowedTools(&parsed.AllowedTools)
	if err != nil {
		return Metadata{}, "", err
	}
	metadata := Metadata{
		Name:          parsed.Name,
		Description:   parsed.Description,
		License:       parsed.License,
		Compatibility: parsed.Compatibility,
		Values:        parsed.Metadata,
		AllowedTools:  allowedTools,
	}
	if err := metadata.Validate(directoryName); err != nil {
		return Metadata{}, "", err
	}

	body := bytes.Join(lines[closing+1:], []byte("\n"))
	body = bytes.TrimPrefix(body, []byte("\r\n"))
	body = bytes.TrimPrefix(body, []byte("\n"))
	return metadata, string(body), nil
}

func ensureSafeYAMLNode(node *yaml.Node, depth int, count *int) error {
	if depth > 64 {
		return fmt.Errorf("%w: YAML nesting is too deep", ErrInvalidSkillFile)
	}
	*count++
	if *count > maxFrontmatterNodes {
		return fmt.Errorf("%w: YAML frontmatter is too complex", ErrInvalidSkillFile)
	}
	if node.Kind == yaml.AliasNode {
		return fmt.Errorf("%w: YAML aliases are not supported", ErrInvalidSkillFile)
	}
	for _, child := range node.Content {
		if err := ensureSafeYAMLNode(child, depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

func parseAllowedTools(node *yaml.Node) ([]string, error) {
	if node.Kind == 0 || node.Tag == "!!null" {
		return nil, nil
	}
	var result []string
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag != "!!str" {
			return nil, fmt.Errorf("%w: allowed-tools must be a string or list of strings", ErrInvalidSkillFile)
		}
		result = strings.Fields(node.Value)
	case yaml.SequenceNode:
		for _, item := range node.Content {
			if item.Kind != yaml.ScalarNode || item.Tag != "!!str" || strings.TrimSpace(item.Value) == "" {
				return nil, fmt.Errorf("%w: allowed-tools list must contain non-empty strings", ErrInvalidSkillFile)
			}
			result = append(result, item.Value)
		}
	default:
		return nil, fmt.Errorf("%w: allowed-tools must be a string or list of strings", ErrInvalidSkillFile)
	}
	return result, nil
}
