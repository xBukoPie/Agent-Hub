package modelgateway

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidProvider          = errors.New("invalid provider")
	ErrProviderAlreadyRegistered = errors.New("provider already registered")
	ErrProviderNotFound         = errors.New("provider not found")
	ErrModelProviderMismatch    = errors.New("model does not belong to the selected provider")
	ErrModelMismatch            = errors.New("provider returned a different model than requested")
	ErrInvalidRequest           = errors.New("invalid generation request")
)

type Registry struct {
	mu        sync.RWMutex
	providers map[ProviderID]Provider
}

func NewRegistry() *Registry {
	return &Registry{providers: make(map[ProviderID]Provider)}
}

func (r *Registry) Register(provider Provider) error {
	if provider == nil {
		return fmt.Errorf("%w: provider is nil", ErrInvalidProvider)
	}

	descriptor := provider.Descriptor()
	if strings.TrimSpace(string(descriptor.ID)) == "" || strings.TrimSpace(descriptor.Name) == "" {
		return fmt.Errorf("%w: provider ID and name are required", ErrInvalidProvider)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.providers[descriptor.ID]; exists {
		return fmt.Errorf("%w: %s", ErrProviderAlreadyRegistered, descriptor.ID)
	}
	r.providers[descriptor.ID] = provider
	return nil
}

func (r *Registry) Get(id ProviderID) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	provider, exists := r.providers[id]
	return provider, exists
}

func (r *Registry) List() []ProviderDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()

	descriptors := make([]ProviderDescriptor, 0, len(r.providers))
	for _, provider := range r.providers {
		descriptors = append(descriptors, provider.Descriptor())
	}
	sort.Slice(descriptors, func(i, j int) bool {
		return descriptors[i].ID < descriptors[j].ID
	})
	return descriptors
}
