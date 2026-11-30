package credentialservice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/xBukoPie/Agent-Hub/internal/credentials"
)

// Service exposes credential lifecycle operations to the desktop UI without
// ever returning secret values to the frontend.
type Service struct {
	store credentials.Store
	logger *slog.Logger
}

func New(store credentials.Store, logger *slog.Logger) *Service {
	return &Service{store: store, logger: logger}
}

func (s *Service) SaveProviderCredential(providerID, secret string) error {
	if s.store == nil {
		return credentials.ErrUnavailable
	}
	if err := s.store.Set(context.Background(), providerID, secret); err != nil {
		// Do not include the credential value in logs or returned errors.
		if s.logger != nil {
			s.logger.Error("failed to save provider credential", "provider_id", providerID, "error", err)
		}
		return fmt.Errorf("save provider credential: %w", err)
	}
	if s.logger != nil {
		s.logger.Info("provider credential saved", "provider_id", providerID)
	}
	return nil
}

func (s *Service) HasProviderCredential(providerID string) (bool, error) {
	if s.store == nil {
		return false, credentials.ErrUnavailable
	}
	_, err := s.store.Get(context.Background(), providerID)
	if errors.Is(err, credentials.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check provider credential: %w", err)
	}
	return true, nil
}

func (s *Service) DeleteProviderCredential(providerID string) error {
	if s.store == nil {
		return credentials.ErrUnavailable
	}
	if err := s.store.Delete(context.Background(), providerID); err != nil {
		if s.logger != nil {
			s.logger.Error("failed to delete provider credential", "provider_id", providerID, "error", err)
		}
		return fmt.Errorf("delete provider credential: %w", err)
	}
	if s.logger != nil {
		s.logger.Info("provider credential deleted", "provider_id", providerID)
	}
	return nil
}
