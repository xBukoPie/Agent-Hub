package provideradapter

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

var (
	ErrUnknownAdapterKind = errors.New("unknown provider adapter kind")
	ErrAdapterAlreadyRegistered = errors.New("provider adapter kind already registered")
)

type CredentialResolver func(context.Context, string) (string, error)

// Factory constructs a provider adapter from validated, typed provider
// configuration. Implementations own all provider-specific API behavior.
type Factory interface {
	New(providerconfig.Provider, CredentialResolver) (modelgateway.Provider, error)
}

type Registry struct {
	mu sync.RWMutex
	factories map[string]Factory
}

func NewRegistry() *Registry {
	return &Registry{factories: make(map[string]Factory)}
}

func (r *Registry) Register(kind string, factory Factory) error {
	kind = strings.TrimSpace(kind)
	if kind == "" || factory == nil {
		return errors.New("adapter kind and factory are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.factories[kind]; exists {
		return fmt.Errorf("%w: %s", ErrAdapterAlreadyRegistered, kind)
	}
	r.factories[kind] = factory
	return nil
}

func (r *Registry) New(provider providerconfig.Provider, credentials CredentialResolver) (modelgateway.Provider, error) {
	kind := provider.EffectiveKind()
	r.mu.RLock()
	factory, exists := r.factories[kind]
	r.mu.RUnlock()
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrUnknownAdapterKind, kind)
	}
	return factory.New(provider, credentials)
}

func (r *Registry) Kinds() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	kinds := make([]string, 0, len(r.factories))
	for kind := range r.factories {
		kinds = append(kinds, kind)
	}
	return kinds
}
