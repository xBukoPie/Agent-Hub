package modelrouter

import (
	"errors"
	"sort"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

type Preference string

const (
	PreferenceReliability Preference = "reliability"
	PreferenceIntelligence Preference = "intelligence"
	PreferenceSpeed Preference = "speed"
	PreferenceBalance Preference = "balance"
)

func ValidatePreference(preference Preference) error {
	switch preference {
	case PreferenceReliability, PreferenceIntelligence, PreferenceSpeed, PreferenceBalance:
		return nil
	default:
		return errors.New("routing preference must be reliability, intelligence, speed, or balance")
	}
}

type Requirements struct {
	RequireImageInput bool
	RequireImageOutput bool
	RequireAudioInput bool
	// AudioInputMIMETypes are the exact formats the request requires the
	// provider adapter to transport. Model capability alone is insufficient.
	AudioInputMIMETypes []string
	RequireAudioOutput bool
	VideoInputMIMETypes []string
	RequireVideoInput bool
	RequireVideoOutput bool
	RequireToolCalling bool
	RequireStructuredOutput bool
	MinimumContextWindow int
	MinimumOutputTokens int
	AllowPaid bool
	AllowUnknownPricing bool
}

type Evidence struct {
	// Reliability is successful user-requested generations divided by all
	// completed user-requested generations, expressed from 0 to 1.
	Reliability *float64
	// Intelligence is a trusted benchmark aggregate from 0 to 100.
	Intelligence *float64
	// LatencyMillis is observed provider-generation latency from user-requested calls.
	LatencyMillis *float64
}

type Candidate struct {
	Model modelgateway.Model
	ProviderEnabled bool
	Evidence Evidence
}

type RankedCandidate struct {
	Candidate Candidate
	Score float64
}

func Rank(preference Preference, candidates []Candidate, requirements Requirements) ([]RankedCandidate, error) {
	if err := ValidatePreference(preference); err != nil { return nil, err }
	ranked := make([]RankedCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if !eligible(candidate, requirements) { continue }
		ranked = append(ranked, RankedCandidate{Candidate:candidate, Score:score(preference, candidate.Evidence)})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Score == ranked[j].Score {
			a, b := ranked[i].Candidate.Model.Ref, ranked[j].Candidate.Model.Ref
			if a.ProviderID == b.ProviderID { return a.ID < b.ID }
			return a.ProviderID < b.ProviderID
		}
		return ranked[i].Score > ranked[j].Score
	})
	return ranked, nil
}

func eligible(candidate Candidate, requirements Requirements) bool {
	model := candidate.Model
	status := model.EffectiveStatus()
	if !candidate.ProviderEnabled || status == modelgateway.ModelStatusUnavailable || status == modelgateway.ModelStatusExhausted { return false }
	if (model.Pricing.Status == modelgateway.PricingPaid || status == modelgateway.ModelStatusPaid) && !requirements.AllowPaid { return false }
	if model.Pricing.Status == modelgateway.PricingUnknown && !requirements.AllowUnknownPricing { return false }
	// Unknown context metadata is not proof of incompatibility. Reject only
	// known limits that cannot fit the analyzed request.
	if requirements.MinimumContextWindow > 0 && model.ContextWindow > 0 && model.ContextWindow < requirements.MinimumContextWindow { return false }
	if requirements.MinimumOutputTokens > 0 && model.MaxOutputTokens > 0 && model.MaxOutputTokens < requirements.MinimumOutputTokens { return false }
	if model.CapabilitiesKnown {
		if !model.Capabilities.TextInput || !model.Capabilities.TextOutput { return false }
        // Modality requirements are evaluated below through supportsCapability,
        // which combines legacy flags with explicit directional capability details.
		if requirements.RequireToolCalling && !model.Capabilities.ToolCalling { return false }
		if requirements.RequireStructuredOutput && !model.Capabilities.StructuredOutput { return false }
	} else if requirements.RequireToolCalling && !hasDeclaredToolCalling(model) {
		return false
	}
	if requirements.RequireImageInput && !supportsCapability(model, modelgateway.OperationImageUnderstanding, modelgateway.CapabilityInput) { return false }
	if requirements.RequireImageOutput && !supportsCapability(model, modelgateway.OperationImageGeneration, modelgateway.CapabilityOutput) { return false }
	if requirements.RequireAudioInput && !supportsCapability(model, modelgateway.OperationAudioUnderstanding, modelgateway.CapabilityInput) { return false }
	if requirements.RequireAudioOutput && !supportsCapability(model, modelgateway.OperationSpeechGeneration, modelgateway.CapabilityOutput) { return false }
	if requirements.RequireVideoInput && !supportsCapability(model, modelgateway.OperationVideoUnderstanding, modelgateway.CapabilityInput) { return false }
	if requirements.RequireVideoOutput && !supportsCapability(model, modelgateway.OperationVideoGeneration, modelgateway.CapabilityOutput) { return false }
	return true
}

func score(preference Preference, evidence Evidence) float64 {
	reliability := validUnit(evidence.Reliability)
	intelligence := validPercent(evidence.Intelligence)
	speed := float64(0)
	if evidence.LatencyMillis != nil && *evidence.LatencyMillis > 0 {
		speed = 1 / (1 + *evidence.LatencyMillis/1000)
	}
	switch preference {
	case PreferenceReliability:
		return reliability
	case PreferenceIntelligence:
		return intelligence
	case PreferenceSpeed:
		return speed
	default:
		total, count := 0.0, 0
		if evidence.Reliability != nil && *evidence.Reliability >= 0 && *evidence.Reliability <= 1 {
			total += reliability
			count++
		}
		if evidence.Intelligence != nil && *evidence.Intelligence >= 0 && *evidence.Intelligence <= 100 {
			total += intelligence
			count++
		}
		if evidence.LatencyMillis != nil && *evidence.LatencyMillis > 0 {
			total += speed
			count++
		}
		if count == 0 { return 0 }
		return total / float64(count)
	}
}

func validUnit(value *float64) float64 {
	if value == nil || *value < 0 || *value > 1 { return 0 }
	return *value
}

func validPercent(value *float64) float64 {
	if value == nil || *value < 0 || *value > 100 { return 0 }
	return *value / 100
}

func supportsCapability(model modelgateway.Model, operation modelgateway.CapabilityOperation, direction modelgateway.CapabilityDirection) bool {
	supported := false
	if model.CapabilitiesKnown {
		switch operation {
		case modelgateway.OperationImageUnderstanding:
			supported = direction == modelgateway.CapabilityInput && model.Capabilities.ImageInput
		case modelgateway.OperationAudioUnderstanding:
			supported = direction == modelgateway.CapabilityInput && model.Capabilities.AudioInput
		case modelgateway.OperationSpeechGeneration:
			supported = direction == modelgateway.CapabilityOutput && model.Capabilities.AudioOutput
		}
	}
	for _, detail := range model.CapabilityDetails {
		if detail.Operation != operation || detail.Direction != direction {
			continue
		}
		if detail.Verification == modelgateway.CapabilityUnsupported || detail.Verification == modelgateway.CapabilityStale {
			return false
		}
		if detail.Verification == modelgateway.CapabilityDeclared || detail.Verification == modelgateway.CapabilityVerified {
			supported = true
		}
	}
	return supported
}

func hasDeclaredToolCalling(model modelgateway.Model) bool {
	supported := false
	for _, detail := range model.CapabilityDetails {
		if detail.Operation != modelgateway.OperationToolCalling || detail.Direction != modelgateway.CapabilityInput {
			continue
		}
		if detail.Verification == modelgateway.CapabilityUnsupported {
			return false // Conflicting metadata is resolved conservatively.
		}
		if detail.Verification == modelgateway.CapabilityDeclared || detail.Verification == modelgateway.CapabilityVerified {
			supported = true
		}
	}
	return supported
}
