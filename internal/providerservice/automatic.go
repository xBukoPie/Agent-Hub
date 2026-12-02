package providerservice

import (
	"context"
	"errors"
	"fmt"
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

// GenerateAutomaticChatStream selects a provider-neutral candidate only when
// the user explicitly sends a chat message. It never runs background probes.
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

	selection, err := s.selectAutomaticModel(
		parent, preferenceOverride, messages, consent, pinnedProviderID, pinnedModelID,
	)
	if err != nil {
		return ChatGenerationResult{Status: "error", Message: err.Error()}
	}
	if selection.RequiresApproval && !consent {
		return ChatGenerationResult{
			Status:     "approval_required",
			Message:    "Automatic routing found only paid or unknown-priced compatible models. Approval is required before using one.",
			ProviderID: selection.ProviderID,
			ModelID:    selection.Model.Ref.ID,
		}
	}

	result := s.generateChatStreamWithCost(
		parent, selection.ProviderID, selection.Model.Ref.ID, messages, consent, onChunk, selection.Cost,
	)
	result.ProviderID = selection.ProviderID
	result.ModelID = selection.Model.Ref.ID
	return result
}

func (s *Service) selectAutomaticModel(
	parent context.Context,
	preferenceOverride modelrouter.Preference,
	messages []modelgateway.Message,
	consent bool,
	pinnedProviderID string,
	pinnedModelID string,
) (automaticModelSelection, error) {
	if parent == nil {
		parent = context.Background()
	}
	if len(messages) == 0 {
		return automaticModelSelection{}, errors.New("at least one message is required")
	}

	policy := s.GetExecutionPolicy()
	if policy.Mode == executionpolicy.ModeManual {
		return automaticModelSelection{}, errors.New("automatic routing is disabled by the manual execution policy")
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
				return automaticModelSelection{}, fmt.Errorf("load routing preference: %w", err)
			}
			if settings.RoutingPreference != "" {
				preference = settings.RoutingPreference
			}
		}
	}
	if err := modelrouter.ValidatePreference(preference); err != nil {
		return automaticModelSelection{}, err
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
		return automaticModelSelection{}, errNoAutomaticModel
	}

	performance, err := s.ledger.ModelPerformance(time.Time{}, time.Time{})
	if err != nil {
		return automaticModelSelection{}, fmt.Errorf("read model performance history: %w", err)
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
	inputBytes := 0
	for _, message := range messages {
		inputBytes += len(message.Content)
	}
	inputEstimate := (inputBytes + 3) / 4
	if inputEstimate < 1 {
		inputEstimate = 1
	}
	requiredContext := inputEstimate + 1024

	for _, provider := range providers {
		if err := discoveryCtx.Err(); err != nil {
			break
		}
		adapter, adapterErr := s.adapter(provider)
		if adapterErr != nil {
			discoveryErrors = append(discoveryErrors, provider.ID+": "+safeError(adapterErr))
			continue
		}
		models, listErr := s.discoverModels(discoveryCtx, adapter)
		if listErr != nil {
			discoveryErrors = append(discoveryErrors, provider.ID+": "+safeError(listErr))
			continue
		}
		for _, model := range models {
			if model.ContextWindow > 0 && model.ContextWindow < requiredContext {
				continue
			}
			if model.Pricing.Status == "" {
				model.Pricing.Status = modelgateway.PricingUnknown
			}
			key := provider.ID + "\x00" + model.Ref.ID
			candidates = append(candidates, modelrouter.Candidate{
				Model:          model,
				ProviderEnabled: provider.Enabled,
				Evidence:       evidenceByModel[key],
			})
		}
	}

	if len(candidates) == 0 {
		if len(discoveryErrors) > 0 {
			return automaticModelSelection{}, fmt.Errorf(
				"%w; provider discovery errors: %s",
				errNoAutomaticModel,
				strings.Join(discoveryErrors, "; "),
			)
		}
		return automaticModelSelection{}, errNoAutomaticModel
	}

	// An approval retry must use the exact candidate shown in the confirmation
	// dialog. Re-discovery validates that it is still enabled and compatible,
	// and refreshes its pricing estimate before the execution policy is applied.
	if pinnedProviderID != "" || pinnedModelID != "" {
		if pinnedProviderID == "" || pinnedModelID == "" {
			return automaticModelSelection{}, errors.New("both pinned provider and model IDs are required")
		}
		pinnedRanked, rankErr := modelrouter.Rank(
			preference,
			candidates,
			modelrouter.Requirements{AllowPaid: true, AllowUnknownPricing: true},
		)
		if rankErr != nil {
			return automaticModelSelection{}, rankErr
		}
		for _, ranked := range pinnedRanked {
			model := ranked.Candidate.Model
			if string(model.Ref.ProviderID) != pinnedProviderID || model.Ref.ID != pinnedModelID {
				continue
			}
			restricted := model.Pricing.Status == modelgateway.PricingPaid ||
				model.Pricing.Status == modelgateway.PricingUnknown
			return automaticModelSelection{
				ProviderID:       pinnedProviderID,
				Model:            model,
				Preference:       preference,
				RequiresApproval: restricted && !consent,
				Cost:             estimatedModelCost(model, inputEstimate, 1024, policy),
			}, nil
		}
		return automaticModelSelection{}, errors.New(
			"the model selected for approval is no longer eligible; choose Auto again to refresh candidates",
		)
	}

	freeRanked, err := modelrouter.Rank(preference, candidates, modelrouter.Requirements{})
	if err != nil {
		return automaticModelSelection{}, err
	}
	if len(freeRanked) > 0 {
		model := freeRanked[0].Candidate.Model
		return automaticModelSelection{
			ProviderID: string(model.Ref.ProviderID),
			Model:      model,
			Preference: preference,
			Cost:       estimatedModelCost(model, inputEstimate, 1024, policy),
		}, nil
	}

	restrictedRanked, err := modelrouter.Rank(
		preference,
		candidates,
		modelrouter.Requirements{AllowPaid: true, AllowUnknownPricing: true},
	)
	if err != nil {
		return automaticModelSelection{}, err
	}
	if len(restrictedRanked) == 0 {
		return automaticModelSelection{}, errNoAutomaticModel
	}

	model := restrictedRanked[0].Candidate.Model
	return automaticModelSelection{
		ProviderID:       string(model.Ref.ProviderID),
		Model:            model,
		Preference:       preference,
		RequiresApproval: !consent,
		Cost:             estimatedModelCost(model, inputEstimate, 1024, policy),
	}, nil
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
