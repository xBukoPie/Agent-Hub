package providerservice

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

const capabilityEvidenceSchemaVersion = 1

// CapabilityEvidence is a persisted observation from an actual user-requested
// operation. It deliberately stores no prompt, tool arguments, or provider data.
type CapabilityEvidence struct {
	ProviderID string                         `json:"providerId"`
	ModelID    string                         `json:"modelId"`
	Detail     modelgateway.CapabilityDetail  `json:"detail"`
}

type capabilityEvidenceRecord struct {
	ProviderID          string                        `json:"providerId"`
	ModelID             string                        `json:"modelId"`
	ProviderFingerprint string                        `json:"providerFingerprint"`
	Detail              modelgateway.CapabilityDetail `json:"detail"`
}

type capabilityEvidenceDocument struct {
	SchemaVersion int                       `json:"schemaVersion"`
	Evidence      []capabilityEvidenceRecord `json:"evidence"`
}

// CapabilityEvidenceStore persists runtime observations separately from
// provider catalogs, whose contents are controlled by external providers.
type CapabilityEvidenceStore struct {
	mu      sync.RWMutex
	path    string
	entries map[string]capabilityEvidenceRecord
}

func OpenCapabilityEvidenceStore(path string) (*CapabilityEvidenceStore, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("capability evidence path is required")
	}
	store := &CapabilityEvidenceStore{path: path, entries: make(map[string]capabilityEvidenceRecord)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read capability evidence: %w", err)
	}
	var document capabilityEvidenceDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("decode capability evidence: %w", err)
	}
	if document.SchemaVersion > capabilityEvidenceSchemaVersion {
		return nil, fmt.Errorf("capability evidence schema %d is newer than supported schema %d", document.SchemaVersion, capabilityEvidenceSchemaVersion)
	}
	for _, evidence := range document.Evidence {
		if err := validateCapabilityEvidenceRecord(evidence); err != nil {
			return nil, fmt.Errorf("invalid saved capability evidence: %w", err)
		}
		key := capabilityEvidenceKey(evidence.ProviderID, evidence.ModelID, evidence.Detail.Operation, evidence.Detail.Direction)
		if _, exists := store.entries[key]; exists {
			return nil, fmt.Errorf("duplicate saved capability evidence for provider %q model %q", evidence.ProviderID, evidence.ModelID)
		}
		store.entries[key] = cloneCapabilityEvidenceRecord(evidence)
	}
	return store, nil
}

func validateCapabilityEvidenceRecord(evidence capabilityEvidenceRecord) error {
	if strings.TrimSpace(evidence.ProviderID) == "" || len(evidence.ProviderID) > 128 {
		return errors.New("provider ID is required and must not exceed 128 characters")
	}
	if strings.TrimSpace(evidence.ModelID) == "" || len(evidence.ModelID) > 256 {
		return errors.New("model ID is required and must not exceed 256 characters")
	}
	if strings.TrimSpace(evidence.ProviderFingerprint) == "" || len(evidence.ProviderFingerprint) > 128 {
		return errors.New("provider configuration fingerprint is required")
	}
	if err := evidence.Detail.Validate(); err != nil {
		return err
	}
	if evidence.Detail.Operation != modelgateway.OperationToolCalling ||
		evidence.Detail.Direction != modelgateway.CapabilityInput ||
		evidence.Detail.Modality != modelgateway.ModalityData {
		return errors.New("runtime evidence currently supports only native tool-calling input")
	}
	if evidence.Detail.Source != modelgateway.CapabilitySourceRuntime {
		return errors.New("persisted runtime evidence must use the runtime source")
	}
	if evidence.Detail.Verification != modelgateway.CapabilityVerified &&
		evidence.Detail.Verification != modelgateway.CapabilityUnsupported {
		return errors.New("runtime evidence must be verified or unsupported")
	}
	if evidence.Detail.LastObservedAt == nil || evidence.Detail.LastObservedAt.IsZero() {
		return errors.New("runtime evidence observation time is required")
	}
	return nil
}

func capabilityEvidenceKey(providerID, modelID string, operation modelgateway.CapabilityOperation, direction modelgateway.CapabilityDirection) string {
	return providerID + "\x00" + modelID + "\x00" + string(operation) + "\x00" + string(direction)
}

func cloneCapabilityEvidenceRecord(evidence capabilityEvidenceRecord) capabilityEvidenceRecord {
	if evidence.Detail.LastObservedAt != nil {
		observed := *evidence.Detail.LastObservedAt
		evidence.Detail.LastObservedAt = &observed
	}
	return evidence
}

func (s *CapabilityEvidenceStore) Record(providerID, modelID, providerFingerprint string, detail modelgateway.CapabilityDetail) error {
	if s == nil {
		return errors.New("capability evidence store is unavailable")
	}
	evidence := capabilityEvidenceRecord{
		ProviderID: strings.TrimSpace(providerID),
		ModelID: strings.TrimSpace(modelID),
		ProviderFingerprint: strings.TrimSpace(providerFingerprint),
		Detail: detail,
	}
	if err := validateCapabilityEvidenceRecord(evidence); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]capabilityEvidenceRecord, len(s.entries)+1)
	for key, value := range s.entries {
		next[key] = cloneCapabilityEvidenceRecord(value)
	}
	key := capabilityEvidenceKey(evidence.ProviderID, evidence.ModelID, detail.Operation, detail.Direction)
	next[key] = cloneCapabilityEvidenceRecord(evidence)
	if err := s.saveLocked(next); err != nil {
		return err
	}
	s.entries = next
	return nil
}

func (s *CapabilityEvidenceStore) ForModel(providerID, modelID, providerFingerprint string) []modelgateway.CapabilityDetail {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]modelgateway.CapabilityDetail, 0, 1)
	for _, evidence := range s.entries {
		if evidence.ProviderID == providerID && evidence.ModelID == modelID &&
			evidence.ProviderFingerprint == providerFingerprint {
			result = append(result, cloneCapabilityEvidenceRecord(evidence).Detail)
		}
	}
	return result
}

func (s *CapabilityEvidenceStore) List() []CapabilityEvidence {
	if s == nil {
		return []CapabilityEvidence{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]CapabilityEvidence, 0, len(s.entries))
	for _, evidence := range s.entries {
		result = append(result, CapabilityEvidence{
			ProviderID: evidence.ProviderID,
			ModelID: evidence.ModelID,
			Detail: cloneCapabilityEvidenceRecord(evidence).Detail,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ProviderID != result[j].ProviderID {
			return result[i].ProviderID < result[j].ProviderID
		}
		if result[i].ModelID != result[j].ModelID {
			return result[i].ModelID < result[j].ModelID
		}
		return result[i].Detail.Operation < result[j].Detail.Operation
	})
	return result
}

// Clear removes evidence for one model, or all models belonging to a provider
// when modelID is empty. An empty provider ID is never accepted.
func (s *CapabilityEvidenceStore) Clear(providerID, modelID string) error {
	if s == nil {
		return errors.New("capability evidence store is unavailable")
	}
	providerID = strings.TrimSpace(providerID)
	modelID = strings.TrimSpace(modelID)
	if providerID == "" {
		return errors.New("provider ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]capabilityEvidenceRecord, len(s.entries))
	changed := false
	for key, evidence := range s.entries {
		if evidence.ProviderID == providerID && (modelID == "" || evidence.ModelID == modelID) {
			changed = true
			continue
		}
		next[key] = cloneCapabilityEvidenceRecord(evidence)
	}
	if !changed {
		return nil
	}
	if err := s.saveLocked(next); err != nil {
		return err
	}
	s.entries = next
	return nil
}

func (s *CapabilityEvidenceStore) saveLocked(entries map[string]capabilityEvidenceRecord) error {
	document := capabilityEvidenceDocument{SchemaVersion: capabilityEvidenceSchemaVersion, Evidence: make([]capabilityEvidenceRecord, 0, len(entries))}
	for _, evidence := range entries {
		document.Evidence = append(document.Evidence, cloneCapabilityEvidenceRecord(evidence))
	}
	sort.Slice(document.Evidence, func(i, j int) bool {
		if document.Evidence[i].ProviderID != document.Evidence[j].ProviderID {
			return document.Evidence[i].ProviderID < document.Evidence[j].ProviderID
		}
		return document.Evidence[i].ModelID < document.Evidence[j].ModelID
	})
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("encode capability evidence: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create capability evidence directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".model-capabilities-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary capability evidence file: %w", err)
	}
	name := temp.Name()
	defer os.Remove(name)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set capability evidence permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write capability evidence: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("flush capability evidence: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close capability evidence: %w", err)
	}
	if err := os.Rename(name, s.path); err != nil {
		return fmt.Errorf("replace capability evidence: %w", err)
	}
	return nil
}

func (s *Service) capabilityEvidenceSnapshot() *CapabilityEvidenceStore {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.capabilityEvidence
}

func (s *Service) applyRuntimeCapabilityEvidence(providerID, providerFingerprint string, models []modelgateway.Model) []modelgateway.Model {
	cloned := cloneModelCatalog(models)
	store := s.capabilityEvidenceSnapshot()
	if store == nil || providerFingerprint == "" {
		return cloned
	}
	for i := range cloned {
		if string(cloned[i].Ref.ProviderID) != providerID {
			continue
		}
		evidence := store.ForModel(providerID, cloned[i].Ref.ID, providerFingerprint)
		for _, runtimeDetail := range evidence {
			for j := range cloned[i].CapabilityDetails {
				existing := &cloned[i].CapabilityDetails[j]
				if existing.Operation == runtimeDetail.Operation && existing.Direction == runtimeDetail.Direction &&
					existing.Source != modelgateway.CapabilitySourceRuntime {
					existing.Verification = modelgateway.CapabilityStale
				}
			}
			cloned[i].CapabilityDetails = append(cloned[i].CapabilityDetails, runtimeDetail)
			if runtimeDetail.Operation == modelgateway.OperationToolCalling {
				cloned[i].Capabilities.ToolCalling = runtimeDetail.Verification == modelgateway.CapabilityVerified
			}
		}
	}
	return cloned
}

func (s *Service) recordToolCallingCapability(providerID, modelID, providerFingerprint string, verification modelgateway.CapabilityVerification) {
	if providerFingerprint == "" {
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	provider, ok := s.providers[providerID]
	store := s.capabilityEvidence
	if !ok || store == nil {
		return
	}
	currentFingerprint, err := s.providerCatalogFingerprint(provider)
	if err != nil || currentFingerprint != providerFingerprint {
		return
	}
	observed := time.Now().UTC()
	detail := modelgateway.CapabilityDetail{
		Operation: modelgateway.OperationToolCalling,
		Direction: modelgateway.CapabilityInput,
		Modality: modelgateway.ModalityData,
		Verification: verification,
		Source: modelgateway.CapabilitySourceRuntime,
		LastObservedAt: &observed,
	}
	if err := store.Record(providerID, modelID, providerFingerprint, detail); err != nil && s.logger != nil {
		s.logger.Error("could not persist runtime model capability evidence", "provider_id", providerID, "model_id", modelID, "error", err)
	}
}

func hasValidToolCallEnvelope(calls []modelgateway.ToolCall) bool {
	for _, call := range calls {
		if call.Type != "function" || strings.TrimSpace(call.ID) == "" || strings.TrimSpace(call.Function.Name) == "" {
			continue
		}
		var arguments map[string]json.RawMessage
		if err := json.Unmarshal([]byte(call.Function.Arguments), &arguments); err == nil && arguments != nil {
			return true
		}
	}
	return false
}

// isExplicitToolCallingUnsupported accepts only clear provider rejections.
// Generic 4xx errors and transport failures do not prove a capability is absent.
func isExplicitToolCallingUnsupported(err error) bool {
	var apiErr modelgateway.ProviderAPIError
	if err == nil || !errors.As(err, &apiErr) {
		return false
	}
	status := apiErr.HTTPStatusCode()
	if status != http.StatusBadRequest && status != http.StatusNotFound && status != http.StatusUnprocessableEntity {
		return false
	}
	message := strings.ToLower(strings.TrimSpace(apiErr.ProviderCode() + " " + apiErr.ProviderMessage()))
	for _, marker := range []string{
		"tool calling is not supported",
		"tool-calling is not supported",
		"does not support tool calling",
		"does not support tool-calling",
		"tools are not supported",
		"does not support tools",
		"unsupported parameter: tools",
		"unsupported parameter tools",
		"tool_choice is not supported",
		"tool_choice unsupported",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// ListCapabilityEvidence returns locally persisted runtime observations only.
func (s *Service) ListCapabilityEvidence() []CapabilityEvidence {
	store := s.capabilityEvidenceSnapshot()
	if store == nil {
		return []CapabilityEvidence{}
	}
	return store.List()
}

// ClearCapabilityEvidence removes runtime observations for a provider or one
// of its models. Provider catalog declarations are not modified.
func (s *Service) ClearCapabilityEvidence(providerID, modelID string) error {
	store := s.capabilityEvidenceSnapshot()
	if store == nil {
		return errors.New("capability evidence store is unavailable")
	}
	if err := store.Clear(providerID, modelID); err != nil {
		return err
	}
	s.invalidateModelCatalog(strings.TrimSpace(providerID))
	return nil
}
