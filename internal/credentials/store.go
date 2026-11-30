package credentials

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	ErrNotFound = errors.New("provider credential not found")
	ErrUnavailable = errors.New("secure credential storage is unavailable on this platform")
	ErrInvalidProviderID = errors.New("invalid provider ID")
	ErrInvalidSecret = errors.New("invalid provider credential")
)

const (
	maxProviderIDLength = 128
	maxCredentialBytes = 2560
)

var providerIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// Store persists provider secrets in the operating system's protected
// credential store. Implementations must never log credential values.
type Store interface {
	Set(ctx context.Context, providerID, secret string) error
	Get(ctx context.Context, providerID string) (string, error)
	Delete(ctx context.Context, providerID string) error
}

// TargetName returns the stable, application-scoped Credential Manager target.
// It deliberately excludes the secret and other user-controlled fields.
func TargetName(providerID string) (string, error) {
	if len(providerID) == 0 || len(providerID) > maxProviderIDLength || !providerIDPattern.MatchString(providerID) {
		return "", ErrInvalidProviderID
	}
	return "AgentHub/provider/" + providerID + "/api-key", nil
}

func validateSecret(secret string) error {
	if strings.TrimSpace(secret) == "" || len([]byte(secret)) > maxCredentialBytes {
		return ErrInvalidSecret
	}
	return nil
}

// KeySource adapts a credential Store to the APIKey(ctx) interface expected
// by provider adapters. The secret is retrieved only when a request needs it.
type KeySource struct {
	Store Store
	ProviderID string
}

func (s KeySource) APIKey(ctx context.Context) (string, error) {
	if s.Store == nil {
		return "", fmt.Errorf("credential store is not configured")
	}
	return s.Store.Get(ctx, s.ProviderID)
}
