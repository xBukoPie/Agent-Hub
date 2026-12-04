package modelrouter

import (
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

func ptr(value float64) *float64 { return &value }

func candidate(provider, id string, evidence Evidence) Candidate {
	return Candidate{
		ProviderEnabled:true,
		Model:modelgateway.Model{
			Ref:modelgateway.ModelRef{ProviderID:modelgateway.ProviderID(provider), ID:id},
			Availability:modelgateway.AvailabilityAvailable,
			Pricing:modelgateway.ModelPricing{Status:modelgateway.PricingFree},
			CapabilitiesKnown:true,
			Capabilities:modelgateway.ModelCapabilities{TextInput:true, TextOutput:true},
			ContextWindow:8192,
		},
		Evidence:evidence,
	}
}

func TestRankUsesSelectedPreference(t *testing.T) {
	items := []Candidate{
		candidate("p1","reliable", Evidence{Reliability:ptr(.99), Intelligence:ptr(60), LatencyMillis:ptr(1800)}),
		candidate("p2","smart", Evidence{Reliability:ptr(.80), Intelligence:ptr(95), LatencyMillis:ptr(2200)}),
		candidate("p3","fast", Evidence{Reliability:ptr(.90), Intelligence:ptr(70), LatencyMillis:ptr(150)}),
	}
	tests := []struct{ preference Preference; want string }{
		{PreferenceReliability,"reliable"},
		{PreferenceIntelligence,"smart"},
		{PreferenceSpeed,"fast"},
	}
	for _, test := range tests {
		got, err := Rank(test.preference, items, Requirements{})
		if err != nil { t.Fatal(err) }
		if len(got) != 3 || got[0].Candidate.Model.Ref.ID != test.want {
			t.Fatalf("%s top candidate = %#v, want %s", test.preference, got, test.want)
		}
	}
}

func TestRankFiltersIncompatibleAndDisallowedModels(t *testing.T) {
	good := candidate("p","good", Evidence{})
	paid := candidate("p","paid", Evidence{})
	paid.Model.Pricing.Status = modelgateway.PricingPaid
	imageRequired := candidate("p","text-only", Evidence{})
	models := []Candidate{good, paid, imageRequired}
	got, err := Rank(PreferenceBalance, models, Requirements{RequireImageInput:true})
	if err != nil { t.Fatal(err) }
	if len(got) != 0 { t.Fatalf("ranked incompatible models: %#v", got) }
	got, err = Rank(PreferenceBalance, models, Requirements{})
	if err != nil { t.Fatal(err) }
	if len(got) != 2 { t.Fatalf("ranked %d candidates, want 2", len(got)) }
}

func TestRankUnknownMetricsDoNotInventScores(t *testing.T) {
	items := []Candidate{candidate("p","unknown", Evidence{}), candidate("p","measured", Evidence{Reliability:ptr(.8)})}
	got, err := Rank(PreferenceReliability, items, Requirements{})
	if err != nil { t.Fatal(err) }
	if got[0].Candidate.Model.Ref.ID != "measured" { t.Fatalf("unknown evidence ranked first: %#v", got) }
}

func TestRankRejectsUnknownPreference(t *testing.T) {
	if _, err := Rank("random", nil, Requirements{}); err == nil { t.Fatal("expected invalid preference error") }
}

func TestRankUsesKnownContextAndCapabilityRequirements(t *testing.T) {
	knownTooSmall := candidate("p", "small-context", Evidence{})
	knownTooSmall.Model.ContextWindow = 512
	unknownContext := candidate("p", "unknown-context", Evidence{})
	unknownContext.Model.ContextWindow = 0
	toolCapable := candidate("p", "tool-capable", Evidence{})
	toolCapable.Model.Capabilities.ToolCalling = true
	toolNotSupported := candidate("p", "tool-unsupported", Evidence{})

	got, err := Rank(PreferenceBalance,
		[]Candidate{knownTooSmall, unknownContext, toolCapable, toolNotSupported},
		Requirements{MinimumContextWindow: 1024, RequireToolCalling: true},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Candidate.Model.Ref.ID != "tool-capable" {
		t.Fatalf("capability/context filtering = %#v, want only tool-capable with unknown-or-sufficient context", got)
	}
}

func TestRankAcceptsExplicitProviderDeclaredToolCapability(t *testing.T) {
	model := candidate("p", "declared-tools", Evidence{})
	model.Model.CapabilitiesKnown = false
	model.Model.CapabilityDetails = []modelgateway.CapabilityDetail{{
		Operation: modelgateway.OperationToolCalling,
		Direction: modelgateway.CapabilityInput,
		Modality: modelgateway.ModalityData,
		Verification: modelgateway.CapabilityDeclared,
		Source: modelgateway.CapabilitySourceProviderAPI,
	}}
	got, err := Rank(PreferenceBalance, []Candidate{model}, Requirements{RequireToolCalling: true})
	if err != nil { t.Fatal(err) }
	if len(got) != 1 { t.Fatalf("explicit provider-declared tool support was rejected: %#v", got) }

	model.Model.CapabilityDetails[0].Verification = modelgateway.CapabilityUnsupported
	got, err = Rank(PreferenceBalance, []Candidate{model}, Requirements{RequireToolCalling: true})
	if err != nil { t.Fatal(err) }
	if len(got) != 0 { t.Fatalf("explicitly unsupported model was accepted: %#v", got) }
}

func TestRankFiltersModelsWithInsufficientKnownOutputLimit(t *testing.T) {
	limited := candidate("p", "limited-output", Evidence{})
	limited.Model.MaxOutputTokens = 256
	adequate := candidate("p", "adequate-output", Evidence{})
	adequate.Model.MaxOutputTokens = 2048
	got, err := Rank(PreferenceBalance, []Candidate{limited, adequate}, Requirements{MinimumOutputTokens: 1024})
	if err != nil { t.Fatal(err) }
	if len(got) != 1 || got[0].Candidate.Model.Ref.ID != "adequate-output" {
		t.Fatalf("output-token filtering = %#v, want only adequate-output", got)
	}
}

func TestRankRejectsConflictingToolCapabilityMetadata(t *testing.T) {
	model := candidate("p", "conflicting", Evidence{})
	model.Model.CapabilitiesKnown = false
	model.Model.CapabilityDetails = []modelgateway.CapabilityDetail{
		{Operation:modelgateway.OperationToolCalling, Direction:modelgateway.CapabilityInput, Modality:modelgateway.ModalityData, Verification:modelgateway.CapabilityDeclared, Source:modelgateway.CapabilitySourceProviderAPI},
		{Operation:modelgateway.OperationToolCalling, Direction:modelgateway.CapabilityInput, Modality:modelgateway.ModalityData, Verification:modelgateway.CapabilityUnsupported, Source:modelgateway.CapabilitySourceProviderDocs},
	}
	got, err := Rank(PreferenceBalance, []Candidate{model}, Requirements{RequireToolCalling:true})
	if err != nil { t.Fatal(err) }
	if len(got) != 0 { t.Fatalf("conflicting capability claims should be rejected: %#v", got) }
}


func TestRankFiltersByExplicitMultimodalDirection(t *testing.T) {
	vision := candidate("p", "vision", Evidence{})
	vision.Model.CapabilitiesKnown = true
	vision.Model.CapabilityDetails = []modelgateway.CapabilityDetail{
		{Operation:modelgateway.OperationImageUnderstanding, Direction:modelgateway.CapabilityInput, Modality:modelgateway.ModalityImage, Verification:modelgateway.CapabilityDeclared, Source:modelgateway.CapabilitySourceProviderAPI},
		{Operation:modelgateway.OperationSpeechGeneration, Direction:modelgateway.CapabilityOutput, Modality:modelgateway.ModalityAudio, Verification:modelgateway.CapabilityDeclared, Source:modelgateway.CapabilitySourceProviderAPI},
	}
	imageOutput := candidate("p", "image-output", Evidence{})
	imageOutput.Model.CapabilitiesKnown = true
	imageOutput.Model.CapabilityDetails = []modelgateway.CapabilityDetail{
		{Operation:modelgateway.OperationImageGeneration, Direction:modelgateway.CapabilityOutput, Modality:modelgateway.ModalityImage, Verification:modelgateway.CapabilityDeclared, Source:modelgateway.CapabilitySourceProviderAPI},
	}
	got, err := Rank(PreferenceBalance, []Candidate{vision, imageOutput}, Requirements{RequireImageInput:true, RequireAudioOutput:true})
	if err != nil { t.Fatal(err) }
	if len(got) != 1 || got[0].Candidate.Model.Ref.ID != "vision" {
		t.Fatalf("input/output modality filtering = %#v", got)
	}
	got, err = Rank(PreferenceBalance, []Candidate{vision, imageOutput}, Requirements{RequireImageOutput:true})
	if err != nil { t.Fatal(err) }
	if len(got) != 1 || got[0].Candidate.Model.Ref.ID != "image-output" {
		t.Fatalf("image generation filtering = %#v", got)
	}
	got, err = Rank(PreferenceBalance, []Candidate{vision, imageOutput}, Requirements{RequireVideoInput:true})
	if err != nil { t.Fatal(err) }
	if len(got) != 0 { t.Fatalf("models without video input were accepted: %#v", got) }
}

func TestRankRespectsExplicitModelLifecycleStatus(t *testing.T) {
	statuses := []modelgateway.ModelStatus{
		modelgateway.ModelStatusListed,
		modelgateway.ModelStatusReady,
		modelgateway.ModelStatusPaid,
		modelgateway.ModelStatusExhausted,
		modelgateway.ModelStatusUnavailable,
		modelgateway.ModelStatusTemporaryError,
	}
	items := make([]Candidate, 0, len(statuses))
	for i, status := range statuses {
		item := candidate("p", string(status), Evidence{})
		item.Model.Status = status
		if status == modelgateway.ModelStatusPaid {
			item.Model.Pricing.Status = modelgateway.PricingPaid
		}
		items = append(items, item)
		_ = i
	}
	got, err := Rank(PreferenceBalance, items, Requirements{})
	if err != nil { t.Fatal(err) }
	seen := map[string]bool{}
	for _, item := range got { seen[item.Candidate.Model.Ref.ID] = true }
	for _, status := range []modelgateway.ModelStatus{modelgateway.ModelStatusListed, modelgateway.ModelStatusReady, modelgateway.ModelStatusTemporaryError} {
		if !seen[string(status)] { t.Errorf("%s model should remain eligible", status) }
	}
	for _, status := range []modelgateway.ModelStatus{modelgateway.ModelStatusPaid, modelgateway.ModelStatusExhausted, modelgateway.ModelStatusUnavailable} {
		if seen[string(status)] { t.Errorf("%s model should not be eligible without paid approval", status) }
	}
	paid, err := Rank(PreferenceBalance, items, Requirements{AllowPaid:true})
	if err != nil { t.Fatal(err) }
	for _, item := range paid {
		if item.Candidate.Model.Status == modelgateway.ModelStatusExhausted || item.Candidate.Model.Status == modelgateway.ModelStatusUnavailable {
			t.Errorf("terminal model status %s became eligible with paid approval", item.Candidate.Model.Status)
		}
	}
}

func TestEffectiveStatusMapsLegacyCatalogsConservatively(t *testing.T) {
	listed := modelgateway.Model{Availability:modelgateway.AvailabilityAvailable, Pricing:modelgateway.ModelPricing{Status:modelgateway.PricingFree}}
	if got := listed.EffectiveStatus(); got != modelgateway.ModelStatusListed { t.Fatalf("legacy listed status = %q", got) }
	paid := modelgateway.Model{Pricing:modelgateway.ModelPricing{Status:modelgateway.PricingPaid}}
	if got := paid.EffectiveStatus(); got != modelgateway.ModelStatusPaid { t.Fatalf("legacy paid status = %q", got) }
	unavailable := modelgateway.Model{Availability:modelgateway.AvailabilityUnavailable}
	if got := unavailable.EffectiveStatus(); got != modelgateway.ModelStatusUnavailable { t.Fatalf("legacy unavailable status = %q", got) }
}

