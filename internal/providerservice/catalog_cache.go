package providerservice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/credentials"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

const (
	modelCatalogCacheSchemaVersion = 1
	maxPersistedModelCatalogBytes = 16 << 20
)

type modelCatalogCacheEntry struct {
	fingerprint string
	models      []modelgateway.Model
	expiresAt   time.Time
}

type persistedModelCatalogDocument struct {
	SchemaVersion int                         `json:"schemaVersion"`
	Entries       []persistedModelCatalogEntry `json:"entries"`
}

type persistedModelCatalogEntry struct {
	ProviderID  string                `json:"providerId"`
	Fingerprint string                `json:"fingerprint"`
	Models      []modelgateway.Model  `json:"models"`
}

type modelCatalogFlight struct {
	done chan struct{}
}

// providerModels returns a defensive copy of a provider's model catalog.
// Catalogs persist locally and remain usable across restarts. Provider edits or
// credential rotation invalidate a cached catalog through its configuration fingerprint.
// A forced refresh is reserved for explicit user-requested discovery/connection checks.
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
				entry.fingerprint == fingerprint {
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
					}
					s.catalogMu.Unlock()
				}
			}
			s.mu.RUnlock()
			if adapterErr == nil {
				if persistErr := s.persistModelCatalogs(); persistErr != nil && s.logger != nil {
					s.logger.Warn("could not persist model catalog cache", "provider_id", provider.ID, "error", persistErr)
				}
			}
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

func (s *Service) loadPersistedModelCatalogs() error {
	path := s.modelCatalogCachePath()
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect model catalog cache: %w", err)
	}
	if info.Size() > maxPersistedModelCatalogBytes {
		return fmt.Errorf("model catalog cache exceeds %d bytes", maxPersistedModelCatalogBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read model catalog cache: %w", err)
	}
	var document persistedModelCatalogDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("decode model catalog cache: %w", err)
	}
	if document.SchemaVersion != modelCatalogCacheSchemaVersion {
		return fmt.Errorf("unsupported model catalog cache schema %d", document.SchemaVersion)
	}

	s.mu.RLock()
	providers := make(map[string]providerconfig.Provider, len(s.providers))
	for id, provider := range s.providers {
		providers[id] = provider
	}
	s.mu.RUnlock()

	loaded := make(map[string]modelCatalogCacheEntry)
	for _, entry := range document.Entries {
		provider, ok := providers[entry.ProviderID]
		if !ok || !provider.Enabled || len(entry.Models) > 10000 || len(entry.Fingerprint) != 64 {
			continue
		}
		fingerprint, fingerprintErr := s.providerCatalogFingerprint(provider)
		if fingerprintErr != nil || fingerprint != entry.Fingerprint {
			continue
		}
		valid := true
		for _, model := range entry.Models {
			if strings.TrimSpace(model.Ref.ID) == "" || string(model.Ref.ProviderID) != entry.ProviderID {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		loaded[entry.ProviderID] = modelCatalogCacheEntry{
			fingerprint: entry.Fingerprint,
			models: cloneModelCatalog(entry.Models),
		}
	}
	s.catalogMu.Lock()
	s.catalogCache = loaded
	s.catalogMu.Unlock()
	return nil
}

func (s *Service) persistModelCatalogs() error {
	path := s.modelCatalogCachePath()
	if path == "" {
		return nil
	}
	s.catalogMu.Lock()
	entries := make([]persistedModelCatalogEntry, 0, len(s.catalogCache))
	for providerID, entry := range s.catalogCache {
		if entry.fingerprint == "" || len(entry.models) > 10000 {
			continue
		}
		entries = append(entries, persistedModelCatalogEntry{
			ProviderID: providerID,
			Fingerprint: entry.fingerprint,
			Models: cloneModelCatalog(entry.models),
		})
	}
	s.catalogMu.Unlock()
	document := persistedModelCatalogDocument{SchemaVersion: modelCatalogCacheSchemaVersion, Entries: entries}
	data, err := json.Marshal(document)
	if err != nil {
		return fmt.Errorf("encode model catalog cache: %w", err)
	}
	if len(data) > maxPersistedModelCatalogBytes {
		return fmt.Errorf("model catalog cache exceeds %d bytes", maxPersistedModelCatalogBytes)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create model catalog cache directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".model-catalogs-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary model catalog cache: %w", err)
	}
	name := temp.Name()
	defer os.Remove(name)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set model catalog cache permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write model catalog cache: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("flush model catalog cache: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close model catalog cache: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("replace model catalog cache: %w", err)
	}
	return nil
}

func (s *Service) modelCatalogCachePath() string {
	if s == nil || s.store == nil {
		return ""
	}
	return s.store.Path() + ".models.json"
}

// updateModelStatus persists a runtime observation in the derived catalog.
// A discovery refresh replaces these observations with the provider's latest
// catalog, while ordinary app restarts preserve them.
func (s *Service) updateModelStatus(providerID, modelID string, status modelgateway.ModelStatus) error {
	valid := map[modelgateway.ModelStatus]bool{
		modelgateway.ModelStatusListed: true, modelgateway.ModelStatusReady: true,
		modelgateway.ModelStatusPaid: true, modelgateway.ModelStatusExhausted: true,
		modelgateway.ModelStatusUnavailable: true, modelgateway.ModelStatusTemporaryError: true,
	}
	if !valid[status] { return fmt.Errorf("invalid model lifecycle status %q", status) }
	provider, ok := s.get(providerID)
	if !ok { return nil }
	fingerprint, err := s.providerCatalogFingerprint(provider)
	if err != nil { return err }
	s.catalogMu.Lock()
	entry, ok := s.catalogCache[providerID]
	if !ok || entry.fingerprint != fingerprint {
		s.catalogMu.Unlock()
		return nil
	}
	models := cloneModelCatalog(entry.models)
	found := false
	for i := range models {
		if models[i].Ref.ID != modelID || string(models[i].Ref.ProviderID) != providerID { continue }
		models[i].Status = status
		switch status {
		case modelgateway.ModelStatusUnavailable:
			models[i].Availability = modelgateway.AvailabilityUnavailable
		case modelgateway.ModelStatusReady, modelgateway.ModelStatusPaid:
			models[i].Availability = modelgateway.AvailabilityAvailable
		case modelgateway.ModelStatusListed, modelgateway.ModelStatusTemporaryError:
			models[i].Availability = modelgateway.AvailabilityUnknown
		}
		found = true
		break
	}
	if found {
		entry.models = models
		s.catalogCache[providerID] = entry
	}
	s.catalogMu.Unlock()
	if !found { return nil }
	return s.persistModelCatalogs()
}

// markModelUnavailable persists a provider-reported model-specific plan restriction.
func (s *Service) markModelUnavailable(providerID, modelID string) error {
	return s.updateModelStatus(providerID, modelID, modelgateway.ModelStatusUnavailable)
}

	provider, ok := s.get(providerID)
	if !ok {
		return nil
	}
	fingerprint, err := s.providerCatalogFingerprint(provider)
	if err != nil {
		return err
	}
	s.catalogMu.Lock()
	entry, ok := s.catalogCache[providerID]
	if !ok || entry.fingerprint != fingerprint {
		s.catalogMu.Unlock()
		return nil
	}
	models := cloneModelCatalog(entry.models)
	found := false
	for i := range models {
		if models[i].Ref.ID == modelID && string(models[i].Ref.ProviderID) == providerID {
			models[i].Availability = modelgateway.AvailabilityUnavailable
			found = true
			break
		}
	}
	if found {
		entry.models = models
		s.catalogCache[providerID] = entry
	}
	s.catalogMu.Unlock()
	if !found {
		return nil
	}
	return s.persistModelCatalogs()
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
