package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/modelrouter"
)

const CurrentSchemaVersion = 3

// Appearance stores user-facing preferences that can be persisted independently
// from provider credentials and other future secrets.
type Appearance struct {
	CompactMode bool `json:"compactMode"`
	ShowHints   bool `json:"showHints"`
	ReduceMotion bool `json:"reduceMotion"`
}

// Settings is the versioned, non-secret application configuration.
type Settings struct {
	SchemaVersion int        `json:"schemaVersion"`
	Appearance       Appearance             `json:"appearance"`
	ExecutionPolicy  executionpolicy.Policy  `json:"executionPolicy"`
	RoutingPreference modelrouter.Preference `json:"routingPreference"`
}

func DefaultSettings() Settings {
	return Settings{
		SchemaVersion: CurrentSchemaVersion,
		Appearance: Appearance{
			CompactMode: false,
			ShowHints: true,
			ReduceMotion: false,
		},
		ExecutionPolicy: executionpolicy.Default(),
		RoutingPreference: modelrouter.PreferenceBalance,
	}
}

// Store reads and writes settings under the current user's application config
// directory. It does not store API keys, passwords, or provider credentials.
type Store struct {
	path string
	mu   sync.Mutex
}

func NewStore(path string) *Store {
	return &Store{path: path}
}

func DefaultPath() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(root, "AgentHub", "settings.json"), nil
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) Load() (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Store) load() (Settings, error) {
	settings := DefaultSettings()

	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("read settings: %w", err)
	}

	if err := json.Unmarshal(data, &settings); err != nil {
		return Settings{}, fmt.Errorf("decode settings: %w", err)
	}
	if settings.SchemaVersion == 0 {
		settings.SchemaVersion = CurrentSchemaVersion
	}
	// Older settings files predate execution policy and routing preference persistence.
	if settings.ExecutionPolicy.Mode == "" {
		settings.ExecutionPolicy = executionpolicy.Default()
	}
	if settings.RoutingPreference == "" {
		settings.RoutingPreference = modelrouter.PreferenceBalance
	}
	if err := modelrouter.ValidatePreference(settings.RoutingPreference); err != nil {
		return Settings{}, fmt.Errorf("validate routing preference: %w", err)
	}
	if settings.RoutingPreference == "" {
		settings.RoutingPreference = modelrouter.PreferenceBalance
	}
	if err := modelrouter.ValidatePreference(settings.RoutingPreference); err != nil {
		return fmt.Errorf("validate routing preference: %w", err)
	}
	if err := settings.ExecutionPolicy.Validate(); err != nil {
		return Settings{}, fmt.Errorf("validate execution policy: %w", err)
	}
	if settings.SchemaVersion > CurrentSchemaVersion {
		return Settings{}, fmt.Errorf("settings schema version %d is newer than supported version %d", settings.SchemaVersion, CurrentSchemaVersion)
	}
	settings.SchemaVersion = CurrentSchemaVersion
	return settings, nil
}

func (s *Store) Save(settings Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(settings)
}

// Update performs a serialized read-modify-write so independent services cannot
// overwrite each other's settings when they update different fields.
func (s *Store) Update(update func(*Settings) error) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	settings, err := s.load()
	if err != nil {
		return Settings{}, err
	}
	if err := update(&settings); err != nil {
		return Settings{}, err
	}
	if err := s.save(settings); err != nil {
		return Settings{}, err
	}
	return settings, nil
}

func (s *Store) save(settings Settings) error {
	if settings.SchemaVersion == 0 {
		settings.SchemaVersion = CurrentSchemaVersion
	}
	if settings.ExecutionPolicy.Mode == "" {
		settings.ExecutionPolicy = executionpolicy.Default()
	}
	if err := settings.ExecutionPolicy.Validate(); err != nil {
		return fmt.Errorf("validate execution policy: %w", err)
	}
	if settings.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("unsupported settings schema version %d", settings.SchemaVersion)
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create settings directory: %w", err)
	}

	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	data = append(data, '\n')

	temp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary settings file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)

	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return fmt.Errorf("set settings file permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write temporary settings: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("flush temporary settings: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary settings: %w", err)
	}
	if err := os.Rename(tempName, s.path); err != nil {
		return fmt.Errorf("replace settings file: %w", err)
	}
	return nil
}
