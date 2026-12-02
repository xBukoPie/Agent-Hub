package appservice

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/config"
)

const (
	ApplicationName    = "Agent Hub"
	ApplicationVersion = "0.1.0"
)

// AppInfo contains non-sensitive information about the running application.
type AppInfo struct {
	Name         string `json:"name"`
	Version      string `json:"version"`
	Platform     string `json:"platform"`
	Architecture string `json:"architecture"`
}

// Health reports whether the local application service is responsive.
type Health struct {
	Status    string    `json:"status"`
	Timestamp time.Time `json:"timestamp"`
}

// Service is the first frontend-facing application service. Keep it focused
// on application metadata and user preferences; domain services belong in
// their own packages as the project grows.
type Service struct {
	store  *config.Store
	logger *slog.Logger

	mu       sync.RWMutex
	settings config.Settings
}

func New(store *config.Store, logger *slog.Logger) *Service {
	return &Service{
		store:    store,
		logger:   logger,
		settings: config.DefaultSettings(),
	}
}

func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	settings, err := s.store.Load()
	if err != nil {
		return fmt.Errorf("load application settings: %w", err)
	}

	s.mu.Lock()
	s.settings = settings
	s.mu.Unlock()

	if s.logger != nil {
		s.logger.Info("application service started", "settings_path", s.store.Path())
	}
	return nil
}

func (s *Service) ServiceShutdown() error {
	if s.logger != nil {
		s.logger.Info("application service stopped")
	}
	return nil
}

func (s *Service) GetAppInfo() AppInfo {
	return AppInfo{
		Name:         ApplicationName,
		Version:      ApplicationVersion,
		Platform:     runtime.GOOS,
		Architecture: runtime.GOARCH,
	}
}

func (s *Service) GetHealth() Health {
	return Health{
		Status:    "ok",
		Timestamp: time.Now().UTC(),
	}
}

func (s *Service) GetAppearance() config.Appearance {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings.Appearance
}

func (s *Service) UpdateAppearance(appearance config.Appearance) (config.Appearance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Reload the shared document so updates made by other services (such as
	// execution policy changes) are not overwritten by a stale in-memory copy.
	updated, err := s.store.Load()
	if err != nil {
		return s.settings.Appearance, fmt.Errorf("load application settings before update: %w", err)
	}
	updated.Appearance = appearance
	if err := s.store.Save(updated); err != nil {
		if s.logger != nil {
			s.logger.Error("failed to persist appearance settings", "error", err)
		}
		return s.settings.Appearance, fmt.Errorf("save appearance settings: %w", err)
	}

	s.settings = updated
	if s.logger != nil {
		s.logger.Info("appearance settings updated")
	}
	return s.settings.Appearance, nil
}
