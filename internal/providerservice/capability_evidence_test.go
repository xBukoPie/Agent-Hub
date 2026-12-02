package providerservice

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

func TestCapabilityEvidenceStorePersistsAndClearsRuntimeEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model-capabilities.json")
	store, err := OpenCapabilityEvidenceStore(path)
	if err != nil {
		t.Fatal(err)
	}
	observed := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	detail := modelgateway.CapabilityDetail{
		Operation: modelgateway.OperationToolCalling,
		Direction: modelgateway.CapabilityInput,
		Modality: modelgateway.ModalityData,
		Verification: modelgateway.CapabilityVerified,
		Source: modelgateway.CapabilitySourceRuntime,
		LastObservedAt: &observed,
	}
	if err := store.Record("provider-a", "model-a", "test-fingerprint", detail); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenCapabilityEvidenceStore(path)
	if err != nil {
		t.Fatal(err)
	}
	evidence := reopened.List()
	if len(evidence) != 1 || evidence[0].ProviderID != "provider-a" || evidence[0].ModelID != "model-a" {
		t.Fatalf("persisted evidence = %#v", evidence)
	}
	if got := reopened.ForModel("provider-a", "model-a", "test-fingerprint"); len(got) != 1 || got[0].Verification != modelgateway.CapabilityVerified {
		t.Fatalf("model evidence = %#v", got)
	}
	if got := reopened.ForModel("provider-a", "model-a", "rotated-fingerprint"); len(got) != 0 {
		t.Fatalf("evidence from a different provider credential/configuration must not apply: %#v", got)
	}
	if err := reopened.Clear("provider-a", "model-a"); err != nil {
		t.Fatal(err)
	}
	if got := reopened.List(); len(got) != 0 {
		t.Fatalf("evidence after clear = %#v", got)
	}
}

func TestCapabilityEvidenceRejectsUnverifiedOrNonRuntimeClaims(t *testing.T) {
	store, err := OpenCapabilityEvidenceStore(filepath.Join(t.TempDir(), "model-capabilities.json"))
	if err != nil {
		t.Fatal(err)
	}
	detail := modelgateway.CapabilityDetail{
		Operation: modelgateway.OperationToolCalling,
		Direction: modelgateway.CapabilityInput,
		Modality: modelgateway.ModalityData,
		Verification: modelgateway.CapabilityDeclared,
		Source: modelgateway.CapabilitySourceProviderAPI,
	}
	if err := store.Record("provider-a", "model-a", "test-fingerprint", detail); err == nil {
		t.Fatal("provider declarations must not be stored as runtime evidence")
	}
}
