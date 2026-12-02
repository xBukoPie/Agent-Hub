package providerservice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/credentials"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

const modelCatalogCacheTTL = 5 * time.Minute

type modelCatalogCacheEntry struct {
	fingerprint string
	models      []modelgateway.Model
	expiresAt   time.Time
}

type modelCatalogFlight struct {
	done chan struct{}
}

// providerModels returns a defensive copy of a provider's model catalog.
// A forced refresh is used by explicit connection tests; normal listing and
// Auto routing share the short-lived in-memory cache.
func (s *Service) providerModels(ctx context.Context, provider providerconfig.Provider, forceRefresh bool) ([]modelgateway.Model, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	fingerprint, err := s.providerCatalogFingerprint(provider)
	if err != nil {
		return nil, fmt.Errorf("fingerprint provider configuration: %w", err)
	}
	flightKey := provider.ID + "\x00" + fingerprint

	for {
		s.catalogMu.Lock()
		if s.catalogCache == nil {
			s.catalogCache = make(map[string]modelCatalogCacheEntry)
		}
		if s.catalogFlights == nil {
			s.catalogFlights = make(map[string]*modelCatalogFlight)
		}
		if !forceRefresh {
			if entry, ok := s.catalogCache[provider.ID]; ok &&
				entry.fingerprint == fingerprint && time.Now().Before(entry.expiresAt) {
				models := cloneModelCatalog(entry.models)
				s.catalogMu.Unlock()
				return s.applyRuntimeCapabilityEvidence(provider.ID, fingerprint, models), nil
			}
		}
		if flight, ok := s.catalogFlights[flightKey]; ok {
			s.catalogMu.Unlock()
			select {
			case <-flight.done:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		flight := &modelCatalogFlight{done: make(chan struct{})}
		s.catalogFlights[flightKey] = flight
		s.catalogMu.Unlock()

		adapter, adapterErr := s.adapter(provider)
		var models []modelgateway.Model
		if adapterErr == nil {
			models, adapterErr = s.discoverModels(ctx, adapter)
		}

		// Hold the provider read lock through cache publication. Provider
		// mutations take the write lock before invalidating, so an older
		// in-flight request cannot republish a stale catalog after invalidation.
		if adapterErr == nil {
			s.mu.RLock()
			current, ok := s.providers[provider.ID]
			switch {
			case !ok:
				adapterErr = errors.New("provider was removed while its model catalog was loading")
			default:
				currentFingerprint, fingerprintErr := s.providerCatalogFingerprint(current)
				switch {
				case fingerprintErr != nil:
					adapterErr = fmt.Errorf("revalidate provider catalog: %w", fingerprintErr)
				case currentFingerprint != fingerprint:
					adapterErr = errors.New("provider configuration changed while its model catalog was loading; retry discovery")
				default:
					s.catalogMu.Lock()
					s.catalogCache[provider.ID] = modelCatalogCacheEntry{
						fingerprint: fingerprint,
						models:      cloneModelCatalog(models),
						expiresAt:   time.Now().Add(modelCatalogCacheTTL),
					}
					s.catalogMu.Unlock()
				}
			}
			s.mu.RUnlock()
		}
		if adapterErr != nil && forceRefresh {
			// A failed explicit refresh must not leave an older entry available
			// to a later automatic-routing request.
			s.catalogMu.Lock()
			if entry, ok := s.catalogCache[provider.ID]; ok && entry.fingerprint == fingerprint {
				delete(s.catalogCache, provider.ID)
			}
			s.catalogMu.Unlock()
		}

		s.catalogMu.Lock()
		delete(s.catalogFlights, flightKey)
		close(flight.done)
		s.catalogMu.Unlock()

		if adapterErr != nil {
			return nil, adapterErr
		}
		return s.applyRuntimeCapabilityEvidence(provider.ID, fingerprint, models), nil
	}
}

func (s *Service) invalidateModelCatalog(providerID string) {
	s.catalogMu.Lock()
	delete(s.catalogCache, providerID)
	s.catalogMu.Unlock()
}

func (s *Service) invalidateAllModelCatalogs() {
	s.catalogMu.Lock()
	for providerID := range s.catalogCache {
		delete(s.catalogCache, providerID)
	}
	s.catalogMu.Unlock()
}

// providerCatalogFingerprint includes a one-way digest of the current provider
// credential. Rotating a key therefore invalidates the catalog without ever
// persisting or exposing the credential in the cache key.
func (s *Service) providerCatalogFingerprint(provider providerconfig.Provider) (string, error) {
	encoded, err := json.Marshal(provider)
	if err != nil {
		return "", err
	}
	if s.credentials != nil {
		key, credentialErr := s.credentials.Get(context.Background(), provider.ID)
		if credentialErr != nil && !errors.Is(credentialErr, credentials.ErrNotFound) {
			return "", fmt.Errorf("read provider credential: %w", credentialErr)
		}
		encoded = append(encoded, 0)
		encoded = append(encoded, key...)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func cloneModelCatalog(models []modelgateway.Model) []modelgateway.Model {
	cloned := make([]modelgateway.Model, len(models))
	for i, model := range models {
		cloned[i] = model
		cloned[i].CapabilityDetails = append([]modelgateway.CapabilityDetail(nil), model.CapabilityDetails...)
		for j := range cloned[i].CapabilityDetails {
			if model.CapabilityDetails[j].LastObservedAt != nil {
				observed := *model.CapabilityDetails[j].LastObservedAt
				cloned[i].CapabilityDetails[j].LastObservedAt = &observed
			}
		}
		if model.Pricing.InputPerMillion != nil {
			value := *model.Pricing.InputPerMillion
			cloned[i].Pricing.InputPerMillion = &value
		}
		if model.Pricing.OutputPerMillion != nil {
			value := *model.Pricing.OutputPerMillion
			cloned[i].Pricing.OutputPerMillion = &value
		}
	}
	return cloned
}
