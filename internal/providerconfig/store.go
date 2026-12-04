package providerconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const schemaVersion = 2

const (
	KindOpenAICompatible    = "openai-compatible"
	KindCloudflareWorkersAI = "cloudflare-workers-ai"
)

var (
	providerIDPattern          = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$")
	cloudflareAccountIDPattern = regexp.MustCompile("^[a-fA-F0-9]{32}$")
)

type OpenAICompatibleConfig struct {
	BaseURL string `json:"baseUrl"`
}

type CloudflareWorkersAIConfig struct {
	AccountID string `json:"accountId"`
}

type Provider struct {
	ID                  string                      `json:"id"`
	Name                string                      `json:"name"`
	Kind                string                      `json:"kind,omitempty"`
	OpenAICompatible    *OpenAICompatibleConfig     `json:"openAiCompatible,omitempty"`
	CloudflareWorkersAI *CloudflareWorkersAIConfig  `json:"cloudflareWorkersAI,omitempty"`
	BaseURL             string                      `json:"baseUrl,omitempty"`
	Enabled             bool                        `json:"enabled"`
}

func (p Provider) EffectiveKind() string {
	if strings.TrimSpace(p.Kind) == "" {
		return KindOpenAICompatible
	}
	return strings.TrimSpace(p.Kind)
}

func (p Provider) EffectiveOpenAICompatible() (OpenAICompatibleConfig, bool) {
	if p.OpenAICompatible != nil {
		return *p.OpenAICompatible, true
	}
	if strings.TrimSpace(p.BaseURL) != "" {
		return OpenAICompatibleConfig{BaseURL: p.BaseURL}, true
	}
	return OpenAICompatibleConfig{}, false
}

type Document struct {
	SchemaVersion int        `json:"schemaVersion"`
	Providers     []Provider `json:"providers"`
}

type Store struct {
	path string
}

func NewStore(path string) *Store {
	return &Store{path: path}
}

// Path returns the configuration file path so adjacent derived caches can be stored safely.
func (s *Store) Path() string {
	if s == nil { return "" }
	return s.path
}

func DefaultPath() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve provider config directory: %w", err)
	}
	return filepath.Join(root, "AgentHub", "providers.json"), nil
}

func (s *Store) Load() (Document, error) {
	doc := Document{SchemaVersion: schemaVersion, Providers: []Provider{}}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return doc, nil
	}
	if err != nil {
		return Document{}, fmt.Errorf("read provider configuration: %w", err)
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return Document{}, fmt.Errorf("decode provider configuration: %w", err)
	}
	if doc.SchemaVersion > schemaVersion {
		return Document{}, fmt.Errorf("provider configuration schema %d is newer than supported schema %d", doc.SchemaVersion, schemaVersion)
	}
	for i := range doc.Providers {
		provider := &doc.Providers[i]
		if provider.Kind == "" {
			provider.Kind = KindOpenAICompatible
		}
		if provider.Kind == KindOpenAICompatible && provider.OpenAICompatible == nil && strings.TrimSpace(provider.BaseURL) != "" {
			provider.OpenAICompatible = &OpenAICompatibleConfig{BaseURL: provider.BaseURL}
		}
		if provider.BaseURL == "" && provider.OpenAICompatible != nil {
			provider.BaseURL = provider.OpenAICompatible.BaseURL
		}
	}
	doc.SchemaVersion = schemaVersion
	if doc.Providers == nil {
		doc.Providers = []Provider{}
	}
	seen := map[string]bool{}
	for _, provider := range doc.Providers {
		if err := Validate(provider); err != nil {
			return Document{}, fmt.Errorf("invalid saved provider: %w", err)
		}
		if seen[provider.ID] {
			return Document{}, fmt.Errorf("duplicate saved provider ID %q", provider.ID)
		}
		seen[provider.ID] = true
	}
	return doc, nil
}

func (s *Store) Save(doc Document) error {
	if doc.SchemaVersion == 0 {
		doc.SchemaVersion = schemaVersion
	}
	if doc.SchemaVersion != schemaVersion {
		return fmt.Errorf("unsupported provider configuration schema %d", doc.SchemaVersion)
	}
	seen := map[string]bool{}
	for _, provider := range doc.Providers {
		if err := Validate(provider); err != nil {
			return err
		}
		if seen[provider.ID] {
			return fmt.Errorf("duplicate provider ID %q", provider.ID)
		}
		seen[provider.ID] = true
	}
	if doc.Providers == nil {
		doc.Providers = []Provider{}
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create provider config directory: %w", err)
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode provider configuration: %w", err)
	}
	data = append(data, '\n')
	temp, err := os.CreateTemp(dir, ".providers-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary provider config: %w", err)
	}
	name := temp.Name()
	defer os.Remove(name)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set provider config permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write provider config: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("flush provider config: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close provider config: %w", err)
	}
	if err := os.Rename(name, s.path); err != nil {
		return fmt.Errorf("replace provider config: %w", err)
	}
	return nil
}

func Validate(provider Provider) error {
	if !providerIDPattern.MatchString(provider.ID) {
		return fmt.Errorf("invalid provider ID %q", provider.ID)
	}
	if strings.TrimSpace(provider.Name) == "" {
		return errors.New("provider name is required")
	}
	if len(provider.Name) > 120 {
		return errors.New("provider name exceeds 120 characters")
	}
	switch provider.EffectiveKind() {
	case KindOpenAICompatible:
		config, ok := provider.EffectiveOpenAICompatible()
		if !ok || strings.TrimSpace(config.BaseURL) == "" {
			return errors.New("OpenAI-compatible provider base URL is required")
		}
	case KindCloudflareWorkersAI:
		if provider.CloudflareWorkersAI == nil || !cloudflareAccountIDPattern.MatchString(strings.TrimSpace(provider.CloudflareWorkersAI.AccountID)) {
			return errors.New("Cloudflare Workers AI requires a valid 32-character hexadecimal Account ID")
		}
	default:
		return nil
	}
	return nil
}
