package providerservice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/modelrouter"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

type automaticModelSelection struct {
	ProviderID       string
	Model            modelgateway.Model
	Preference       modelrouter.Preference
	RequiresApproval bool
	Cost             *usageledger.Cost
}

var errNoAutomaticModel = errors.New("no compatible model is currently available for automatic routing")

// GenerateAutomaticChatStream selects provider-neutral candidates only when
// the user explicitly sends a chat message. Fallback is limited to known-free
// candidates, retryable failures, and attempts that emitted no response text.
func GenerateAutomaticChatStream(
	s *Service,
	parent context.Context,
	preferenceOverride modelrouter.Preference,
	messages []modelgateway.Message,
	consent bool,
	onChunk func(string),
	pinnedProviderID string,
	pinnedModelID string,
) ChatGenerationResult {
	if s == nil {
		return ChatGenerationResult{Status: "error", Message: "Provider service is unavailable."}
	}

	selections, err := s.selectAutomaticModels(
		parent, preferenceOverride, messages, nil, consent, pinnedProviderID, pinnedModelID,
	)
	if err != nil {
		return ChatGenerationResult{Status: "error", Message: err.Error()}
	}
	if len(selections) == 0 {
		return ChatGenerationResult{Status: "error", Message: errNoAutomaticModel.Error()}
	}
	if selections[0].RequiresApproval && !consent {
		return automaticApprovalResult(selections[0])
	}

	// Approval is scoped to the exact model shown in the confirmation dialog.
	// Pinned retries therefore contain one candidate and never switch models.
	if pinnedProviderID != "" || pinnedModelID != "" {
		selections = selections[:1]
	}
	// A paid or unknown-priced model is never used as an automatic fallback,
	// even when a caller supplies consent. Its approval applies to that model.
	if selections[0].Model.Pricing.Status != modelgateway.PricingFree {
		selections = selections[:1]
	}
	for index, candidate := range selections {
		if err := parentContextError(parent); err != nil {
			return ChatGenerationResult{Status: "cancelled", Message: "Request cancelled before fallback execution."}
		}

		// Re-discover/revalidate the exact candidate immediately before each
		// attempt. This catches provider disablement, policy changes, pricing
		// changes, and catalog changes between attempts.
		current, validationErr := s.selectAutomaticModels(
			parent, preferenceOverride, messages, nil, consent, candidate.ProviderID, candidate.Model.Ref.ID,
		)
		if validationErr != nil {
			return ChatGenerationResult{Status: "error", Message: validationErr.Error()}
		}
		if len(current) == 0 {
			return ChatGenerationResult{Status: "error", Message: errNoAutomaticModel.Error()}
		}
		candidate = current[0]
		if candidate.RequiresApproval && !consent {
			return automaticApprovalResult(candidate)
		}
		if candidate.Model.Pricing.Status != modelgateway.PricingFree && index > 0 {
			return ChatGenerationResult{
				Status: "approval_required",
				Message: "The next fallback model is no longer confirmed free. Approval is required before using it.",
				ProviderID: candidate.ProviderID,
				ModelID: candidate.Model.Ref.ID,
			}
		}

		emitted := false
		attemptChunk := func(chunk string) {
			if chunk == "" {
				return
			}
			emitted = true
			if onChunk != nil {
				onChunk(chunk)
			}
		}
		result := s.generateChatStreamWithCost(
			parent, candidate.ProviderID, candidate.Model.Ref.ID, messages, consent, attemptChunk, candidate.Cost,
		)
		result.ProviderID = candidate.ProviderID
		result.ModelID = candidate.Model.Ref.ID
		if result.ModelUnavailable {
			if markErr := s.markModelUnavailable(candidate.ProviderID, candidate.Model.Ref.ID); markErr != nil && s.logger != nil {
				s.logger.Warn("could not persist model unavailability evidence", "provider_id", candidate.ProviderID, "model_id", candidate.Model.Ref.ID, "error", markErr)
			}
		}

		if result.Status == "generated" {
			if index > 0 {
				result.Message = fmt.Sprintf(
					"Generation completed using fallback model %q after model %q failed.",
					candidate.Model.Ref.ID, selections[0].Model.Ref.ID,
				)
			}
			return result
		}

		// Never switch after partial output: the UI cannot retract already
		// streamed text, and combining two model responses would be misleading.
		if emitted || result.Text != "" || !result.Retryable || result.Status != "error" {
			return result
		}
		if index+1 >= len(selections) {
			return ChatGenerationResult{
				Status: "error",
				Message: fmt.Sprintf(
					"No eligible models remain available for this request. Agent Hub tried all %d eligible free model(s). Last failure: %s",
					index+1, result.Message,
				),
				ProviderID: candidate.ProviderID,
				ModelID: candidate.Model.Ref.ID,
			}
		}
	}
	return ChatGenerationResult{Status: "error", Message: "No eligible models remain available for this request."}
}

func automaticApprovalResult(selection automaticModelSelection) ChatGenerationResult {
	return ChatGenerationResult{
		Status: "approval_required",
		Message: "Automatic routing selected a paid or unknown-priced model. Approval is required before using it.",
		ProviderID: selection.ProviderID,
		ModelID: selection.Model.Ref.ID,
	}
}

func parentContextError(parent context.Context) error {
	if parent == nil {
		return nil
	}
	return parent.Err()
}


// AutomaticModelSelectionResult is a preflight decision for an automatic task route.
type AutomaticModelSelectionResult struct {
	Status string `json:"status"`
	Message string `json:"message"`
	ProviderID string `json:"providerId,omitempty"`
	ModelID string `json:"modelId,omitempty"`
}

// SelectAutomaticModel chooses a candidate using request requirements and provider-neutral evidence.
// When tools are supplied, only models with explicit provider-declared tool-calling support are eligible.
func SelectAutomaticModel(s *Service, parent context.Context, preferenceOverride modelrouter.Preference, messages []modelgateway.Message, tools []modelgateway.ToolDefinition, consent bool, pinnedProviderID, pinnedModelID string) AutomaticModelSelectionResult {
	if s == nil { return AutomaticModelSelectionResult{Status:"error", Message:"Provider service is unavailable."} }
	selections, err := s.selectAutomaticModels(parent, preferenceOverride, messages, tools, consent, pinnedProviderID, pinnedModelID)
	if err != nil { return AutomaticModelSelectionResult{Status:"error", Message:err.Error()} }
	if len(selections) == 0 { return AutomaticModelSelectionResult{Status:"error", Message:errNoAutomaticModel.Error()} }
	selected := selections[0]
	if selected.RequiresApproval && !consent {
		return AutomaticModelSelectionResult{Status:"approval_required", Message:"Automatic routing selected a paid or unknown-priced model. Approval is required before sending the task.", ProviderID:selected.ProviderID, ModelID:selected.Model.Ref.ID}
	}
	return AutomaticModelSelectionResult{Status:"selected", Message:"A compatible model was selected using the configured routing preference.", ProviderID:selected.ProviderID, ModelID:selected.Model.Ref.ID}
}

func SelectAutomaticToolModel(s *Service, parent context.Context, preferenceOverride modelrouter.Preference, messages []modelgateway.Message, tools []modelgateway.ToolDefinition, consent bool, pinnedProviderID, pinnedModelID string) AutomaticModelSelectionResult {
	if len(tools) == 0 { return AutomaticModelSelectionResult{Status:"error", Message:"Automatic tool routing requires at least one permitted tool definition."} }
	return SelectAutomaticModel(s, parent, preferenceOverride, messages, tools, consent, pinnedProviderID, pinnedModelID)
}

func (s *Service) selectAutomaticModels(
	parent context.Context,
	preferenceOverride modelrouter.Preference,
	messages []modelgateway.Message,
	tools []modelgateway.ToolDefinition,
	consent bool,
	pinnedProviderID string,
	pinnedModelID string,
) ([]automaticModelSelection, error) {
	if parent == nil {
		parent = context.Background()
	}
	if len(messages) == 0 {
		return nil, errors.New("at least one message is required")
	}

	policy := s.GetExecutionPolicy()
	if policy.Mode == executionpolicy.ModeManual {
		return nil, errors.New("automatic routing is disabled by the manual execution policy")
	}

	preference := preferenceOverride
	if preference == "" {
		s.mu.RLock()
		settingsStore := s.settingsStore
		s.mu.RUnlock()

		preference = modelrouter.PreferenceBalance
		if settingsStore != nil {
			settings, err := settingsStore.Load()
			if err != nil {
				return nil, fmt.Errorf("load routing preference: %w", err)
			}
			if settings.RoutingPreference != "" {
				preference = settings.RoutingPreference
			}
		}
	}
	if err := modelrouter.ValidatePreference(preference); err != nil {
		return nil, err
	}

	s.mu.RLock()
	providers := make([]providerconfig.Provider, 0, len(s.providers))
	for _, provider := range s.providers {
		if provider.Enabled && (policy.AllowExternalProviders || !providerUsesExternalService(provider)) {
			providers = append(providers, provider)
		}
	}
	s.mu.RUnlock()
	sort.Slice(providers, func(i, j int) bool {
		return providers[i].ID < providers[j].ID
	})
	if len(providers) == 0 {
		return nil, errNoAutomaticModel
	}

	performance, err := s.ledger.ModelPerformance(time.Time{}, time.Time{})
	if err != nil {
		return nil, fmt.Errorf("read model performance history: %w", err)
	}
	evidenceByModel := make(map[string]modelrouter.Evidence, len(performance))
	for _, item := range performance {
		reliability := item.Reliability
		evidence := modelrouter.Evidence{Reliability: &reliability}
		if item.AverageLatencyMillis > 0 {
			latency := item.AverageLatencyMillis
			evidence.LatencyMillis = &latency
		}
		evidenceByModel[item.ProviderID+"\x00"+item.ModelID] = evidence
	}

	discoveryCtx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()

	candidates := make([]modelrouter.Candidate, 0)
	var discoveryErrors []string
	analysis, analysisErr := modelrouter.AnalyzeRequest(messages, tools, 1024)
	if analysisErr != nil {
		return nil, analysisErr
	}
	inputEstimate := analysis.EstimatedInputTokens
	requirements := analysis.Requirements

	for _, provider := range providers {
		if err := discoveryCtx.Err(); err != nil {
			break
		}
		var adapter modelgateway.Provider
		if len(tools) > 0 || len(requirements.AudioInputMIMETypes) > 0 || len(requirements.VideoInputMIMETypes) > 0 {
			var adapterErr error
			adapter, adapterErr = s.adapter(provider)
			if adapterErr != nil {
				discoveryErrors = append(discoveryErrors, provider.ID+": "+safeError(adapterErr))
				continue
			}
		}
		if len(tools) > 0 {
			if _, supportsToolProtocol := adapter.(modelgateway.ToolCallingProvider); !supportsToolProtocol {
				continue
			}
		}
		if len(requirements.AudioInputMIMETypes) > 0 {
			audioTransport, supportsAudioTransport := adapter.(modelgateway.AudioInputProvider)
			if !supportsAudioTransport {
				continue
			}
			allFormatsSupported := true
			for _, mediaType := range requirements.AudioInputMIMETypes {
				if !audioTransport.SupportsAudioInput(mediaType) {
					allFormatsSupported = false
					break
				}
			}
			if !allFormatsSupported {
				continue
			}
		}
		if len(requirements.VideoInputMIMETypes) > 0 {
			videoTransport, supportsVideoTransport := adapter.(modelgateway.VideoInputProvider)
			if !supportsVideoTransport { continue }
			allFormatsSupported := true
			for _, mediaType := range requirements.VideoInputMIMETypes {
				if !videoTransport.SupportsVideoInput(mediaType) { allFormatsSupported = false; break }
			}
			if !allFormatsSupported { continue }
		}
		models, listErr := s.providerModels(discoveryCtx, provider, false)
		if listErr != nil {
			discoveryErrors = append(discoveryErrors, provider.ID+": "+safeError(listErr))
			continue
		}
		for _, model := range models {
			if model.ContextWindow > 0 && model.ContextWindow < analysis.RequiredContextWindow {
				continue
			}
			if model.Pricing.Status == "" {
				model.Pricing.Status = modelgateway.PricingUnknown
			}
			key := provider.ID + "\x00" + model.Ref.ID
			candidates = append(candidates, modelrouter.Candidate{
				Model: model,
				ProviderEnabled: provider.Enabled,
				Evidence: evidenceByModel[key],
			})
		}
	}

	if len(candidates) == 0 {
		if len(discoveryErrors) > 0 {
			return nil, fmt.Errorf(
				"%w; provider discovery errors: %s",
				errNoAutomaticModel,
				strings.Join(discoveryErrors, "; "),
			)
		}
		return nil, errNoAutomaticModel
	}

	// An approval retry must use the exact candidate shown to the user.
	if pinnedProviderID != "" || pinnedModelID != "" {
		if pinnedProviderID == "" || pinnedModelID == "" {
			return nil, errors.New("both pinned provider and model IDs are required")
		}
		pinnedRequirements := requirements
		pinnedRequirements.AllowPaid = true
		pinnedRequirements.AllowUnknownPricing = true
		pinnedRanked, rankErr := modelrouter.Rank(preference, candidates, pinnedRequirements)
		if rankErr != nil {
			return nil, rankErr
		}
		for _, ranked := range pinnedRanked {
			model := ranked.Candidate.Model
			if string(model.Ref.ProviderID) != pinnedProviderID || model.Ref.ID != pinnedModelID {
				continue
			}
			restricted := model.Pricing.Status == modelgateway.PricingPaid ||
				model.Pricing.Status == modelgateway.PricingUnknown
			return []automaticModelSelection{{
				ProviderID: pinnedProviderID,
				Model: model,
				Preference: preference,
				RequiresApproval: restricted && !consent,
				Cost: estimatedModelCost(model, inputEstimate, 1024, policy),
			}}, nil
		}
		return nil, errors.New(
			"the model selected for approval is no longer eligible; choose Auto again to refresh candidates",
		)
	}

	freeRanked, err := modelrouter.Rank(preference, candidates, requirements)
	if err != nil {
		return nil, err
	}
	if len(freeRanked) > 0 {
		selections := make([]automaticModelSelection, 0, len(freeRanked))
		for _, ranked := range freeRanked {
			model := ranked.Candidate.Model
			selections = append(selections, automaticModelSelection{
				ProviderID: string(model.Ref.ProviderID),
				Model: model,
				Preference: preference,
				Cost: estimatedModelCost(model, inputEstimate, 1024, policy),
			})
		}
		return selections, nil
	}

	restrictedRequirements := requirements
	restrictedRequirements.AllowPaid = true
	restrictedRequirements.AllowUnknownPricing = true
	restrictedRanked, err := modelrouter.Rank(preference, candidates, restrictedRequirements)
	if err != nil {
		return nil, err
	}
	if len(restrictedRanked) == 0 {
		return nil, errNoAutomaticModel
	}

	model := restrictedRanked[0].Candidate.Model
	return []automaticModelSelection{{
		ProviderID: string(model.Ref.ProviderID),
		Model: model,
		Preference: preference,
		RequiresApproval: !consent,
		Cost: estimatedModelCost(model, inputEstimate, 1024, policy),
	}}, nil
}

func isModelPlanUnavailableError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr modelgateway.ProviderAPIError
	if !errors.As(err, &apiErr) || apiErr.HTTPStatusCode() != 403 {
		return false
	}
	message := strings.ToLower(strings.TrimSpace(apiErr.ProviderMessage()))
	// A generic 403 may indicate invalid credentials or a revoked account and
	// must not trigger cross-provider fallback. Only a model-specific plan
	// restriction is eligible for fallback.
	return strings.Contains(message, "model") &&
		strings.Contains(message, "not available") &&
		(strings.Contains(message, "plan") || strings.Contains(message, "upgrade") || strings.Contains(message, "access"))
}

func isRetryableAutomaticError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if isModelPlanUnavailableError(err) {
		return true
	}
	var apiErr modelgateway.ProviderAPIError
	if errors.As(err, &apiErr) {
		status := apiErr.HTTPStatusCode()
		return status == 408 || status == 425 || status == 429 || status >= 500 && status <= 599
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) {
		return networkErr.Timeout() || networkErr.Temporary()
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func estimatedModelCost(
	model modelgateway.Model,
	inputTokens, outputTokens int,
	policy executionpolicy.Policy,
) *usageledger.Cost {
	unit := strings.TrimSpace(model.Pricing.Currency)
	if unit == "" && policy.MaxEstimatedCost != nil {
		unit = policy.MaxEstimatedCost.Unit
	}
	if unit == "" {
		unit = "USD"
	}

	if model.Pricing.Status == modelgateway.PricingFree {
		return &usageledger.Cost{Amount: 0, Unit: unit}
	}
	if model.Pricing.Status != modelgateway.PricingPaid ||
		model.Pricing.InputPerMillion == nil ||
		model.Pricing.OutputPerMillion == nil ||
		strings.TrimSpace(model.Pricing.Currency) == "" {
		return nil
	}

	amount := (float64(inputTokens)*(*model.Pricing.InputPerMillion) +
		float64(outputTokens)*(*model.Pricing.OutputPerMillion)) / 1_000_000
	return &usageledger.Cost{Amount: amount, Unit: unit}
}
