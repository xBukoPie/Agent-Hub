package providerservice

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/config"
	"github.com/xBukoPie/Agent-Hub/internal/credentials"
	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/provideradapter"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

type CredentialChecker interface { Get(context.Context,string)(string,error); Delete(context.Context,string) error }

type ProviderInfo struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	BaseURL string `json:"baseUrl"`
	OpenAICompatible *providerconfig.OpenAICompatibleConfig `json:"openAiCompatible,omitempty"`
	CloudflareWorkersAI *providerconfig.CloudflareWorkersAIConfig `json:"cloudflareWorkersAI,omitempty"`
	Enabled bool `json:"enabled"`
	HasCredential bool `json:"hasCredential"`
}

type SaveProviderInput struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	BaseURL string `json:"baseUrl"`
	OpenAICompatible *providerconfig.OpenAICompatibleConfig `json:"openAiCompatible,omitempty"`
	CloudflareWorkersAI *providerconfig.CloudflareWorkersAIConfig `json:"cloudflareWorkersAI,omitempty"`
	Enabled bool `json:"enabled"`
}

type ConnectionResult struct {
	ProviderID string `json:"providerId"`
	Status string `json:"status"`
	Message string `json:"message"`
	ModelCount int `json:"modelCount"`
}

type ModelTestResult struct {
	ProviderID string `json:"providerId"`
	ModelID string `json:"modelId"`
	Status string `json:"status"`
	Availability modelgateway.ModelAvailability `json:"availability"`
	Message string `json:"message"`
	TestedAt string `json:"testedAt"`
	InputTokens int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
}

type Service struct {
	mu sync.RWMutex
	executionGate chan struct{}
	store *providerconfig.Store
	credentials CredentialChecker
	logger *slog.Logger
	providers map[string]providerconfig.Provider
	adapters *provideradapter.Registry
	ledger *usageledger.Ledger
	policy executionpolicy.Policy
	settingsStore *config.Store
	capabilityEvidence *CapabilityEvidenceStore

	catalogMu sync.Mutex
	catalogCache map[string]modelCatalogCacheEntry
	catalogFlights map[string]*modelCatalogFlight
}

func New(store *providerconfig.Store, credentialStore CredentialChecker, logger *slog.Logger) *Service {
	adapters := provideradapter.NewRegistry()
	if err := adapters.Register(providerconfig.KindOpenAICompatible, provideradapter.OpenAICompatibleFactory{}); err != nil {
		panic(err) // A duplicate built-in registration is a programming error.
	}
	if err := adapters.Register(providerconfig.KindCloudflareWorkersAI, provideradapter.CloudflareWorkersAIFactory{}); err != nil {
		panic(err) // A duplicate built-in registration is a programming error.
	}
	return NewWithRegistry(store, credentialStore, logger, adapters)
}

// NewWithRegistry allows application startup wiring to supply additional
// provider adapters without exposing factory interfaces as Wails service methods.
func NewWithRegistry(store *providerconfig.Store, credentialStore CredentialChecker, logger *slog.Logger, adapters *provideradapter.Registry) *Service {
	if adapters == nil {
		adapters = provideradapter.NewRegistry()
	}
	return &Service{
		store: store, credentials: credentialStore, logger: logger,
		providers: map[string]providerconfig.Provider{}, adapters: adapters,
		ledger: usageledger.New(), policy: executionpolicy.Default(), executionGate: make(chan struct{}, 1),
		catalogCache: make(map[string]modelCatalogCacheEntry),
		catalogFlights: make(map[string]*modelCatalogFlight),
	}
}

// NewWithUsageLedger wires a persistent ledger into provider execution.
// The service owns the supplied ledger and closes it during shutdown.
func NewWithUsageLedger(store *providerconfig.Store, credentialStore CredentialChecker, logger *slog.Logger, ledger *usageledger.Ledger, policy executionpolicy.Policy) *Service {
	service := New(store, credentialStore, logger)
	if ledger != nil {
		service.ledger = ledger
	}
	if err := policy.Validate(); err == nil {
		service.policy = policy
	}
	return service
}

// SetSettingsStore connects policy persistence to the shared, non-secret settings file.
func (s *Service) SetSettingsStore(store *config.Store) {
	s.mu.Lock()
	s.settingsStore = store
	s.mu.Unlock()
}

// SetCapabilityEvidenceStore connects local runtime observations to model discovery.
func (s *Service) SetCapabilityEvidenceStore(store *CapabilityEvidenceStore) {
	s.mu.Lock()
	s.capabilityEvidence = store
	s.mu.Unlock()
}

func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	doc, err := s.store.Load()
	if err != nil {
		return err
	}

	s.mu.RLock()
	settingsStore := s.settingsStore
	s.mu.RUnlock()
	policy := s.GetExecutionPolicy()
	if settingsStore != nil {
		settings, err := settingsStore.Load()
		if err != nil {
			return fmt.Errorf("load execution policy settings: %w", err)
		}
		policy = settings.ExecutionPolicy
		if err := policy.Validate(); err != nil {
			return fmt.Errorf("invalid persisted execution policy: %w", err)
		}
	}

	s.mu.Lock()
	s.providers = make(map[string]providerconfig.Provider, len(doc.Providers))
	for _, provider := range doc.Providers {
		s.providers[provider.ID] = provider
	}
	s.policy = policy
	s.mu.Unlock()

	// The model catalog is derived, non-secret data. Restore only entries whose
	// provider configuration and one-way credential fingerprint still match.
	if err := s.loadPersistedModelCatalogs(); err != nil && s.logger != nil {
		s.logger.Warn("discarding unreadable model catalog cache", "error", err)
	}
	return nil
}

func (s *Service) ServiceShutdown() error {
	if s.ledger != nil {
		return s.ledger.Close()
	}
	return nil
}

// GetExecutionPolicy returns the active global policy without exposing credentials.
func (s *Service) GetExecutionPolicy() executionpolicy.Policy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	policy := s.policy
	if policy.MaxEstimatedCost != nil {
		cost := *policy.MaxEstimatedCost
		policy.MaxEstimatedCost = &cost
	}
	return policy
}

// UpdateExecutionPolicy validates and persists the global policy before activating it.
func (s *Service) UpdateExecutionPolicy(policy executionpolicy.Policy) (executionpolicy.Policy, error) {
	if err := policy.Validate(); err != nil {
		return executionpolicy.Policy{}, err
	}

	s.mu.RLock()
	settingsStore := s.settingsStore
	s.mu.RUnlock()
	if settingsStore == nil {
		return executionpolicy.Policy{}, errors.New("execution policy settings store is unavailable")
	}

	_, err := settingsStore.Update(func(settings *config.Settings) error {
		settings.ExecutionPolicy = policy
		return nil
	})
	if err != nil {
		return executionpolicy.Policy{}, fmt.Errorf("save execution policy: %w", err)
	}

	s.mu.Lock()
	s.policy = policy
	s.mu.Unlock()
	return s.GetExecutionPolicy(), nil
}

type UsageOverview struct {
	Window       string              `json:"window"`
	PeriodStart  time.Time           `json:"periodStart,omitempty"`
	PeriodEnd    time.Time           `json:"periodEnd"`
	Totals       usageledger.Totals  `json:"totals"`
	RecentRecords []usageledger.Record `json:"recentRecords"`
}

// GetUsageOverview reads local ledger data only. It does not contact providers.
func (s *Service) GetUsageOverview(window string) (UsageOverview, error) {
	start, end, normalized, err := usageWindowBounds(window, time.Now())
	if err != nil {
		return UsageOverview{}, err
	}
	records, err := s.ledger.EffectiveRecords(start, end)
	if err != nil {
		return UsageOverview{}, err
	}
	totals, err := s.ledger.Snapshot(start, end)
	if err != nil {
		return UsageOverview{}, err
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].OccurredAt.After(records[j].OccurredAt)
	})
	if len(records) > 25 {
		records = records[:25]
	}
	return UsageOverview{
		Window: normalized, PeriodStart: start, PeriodEnd: end,
		Totals: totals, RecentRecords: records,
	}, nil
}

func usageWindowBounds(window string, now time.Time) (time.Time, time.Time, string, error) {
	now = now.Local()
	end := now.Add(time.Nanosecond)
	switch executionpolicy.BudgetWindow(window) {
	case "", executionpolicy.WindowLifetime:
		return time.Time{}, end, string(executionpolicy.WindowLifetime), nil
	case executionpolicy.WindowDaily:
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		return start, end, string(executionpolicy.WindowDaily), nil
	case executionpolicy.WindowMonthly:
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		return start, end, string(executionpolicy.WindowMonthly), nil
	default:
		return time.Time{}, time.Time{}, "", fmt.Errorf("unsupported usage window %q", window)
	}
}

func (s *Service) ListProviders() ([]ProviderInfo,error) {
	s.mu.RLock()
	providers:=make([]providerconfig.Provider,0,len(s.providers))
	for _,provider:=range s.providers { providers=append(providers,provider) }
	s.mu.RUnlock()
	sort.Slice(providers,func(i,j int)bool{return providers[i].ID<providers[j].ID})
	result:=make([]ProviderInfo,0,len(providers))
	for _,provider:=range providers {
		hasCredential:=false
		if s.credentials!=nil {
			_,err:=s.credentials.Get(context.Background(),provider.ID)
			hasCredential=err==nil
			if err!=nil && !errors.Is(err,credentials.ErrNotFound) { return nil,fmt.Errorf("check credentials for provider %q: %w",provider.ID,err) }
		}
		result=append(result,ProviderInfo{ID:provider.ID,Name:provider.Name,Kind:provider.EffectiveKind(),BaseURL:provider.BaseURL,OpenAICompatible:provider.OpenAICompatible,CloudflareWorkersAI:provider.CloudflareWorkersAI,Enabled:provider.Enabled,HasCredential:hasCredential})
	}
	return result,nil
}

func (s *Service) SaveProvider(input SaveProviderInput) (ProviderInfo,error) {
	input.ID=strings.TrimSpace(input.ID)
	input.Name=strings.TrimSpace(input.Name)
	input.BaseURL=strings.TrimSpace(input.BaseURL)
	kind := strings.TrimSpace(input.Kind)
	if kind == "" { kind = providerconfig.KindOpenAICompatible }
	provider:=providerconfig.Provider{ID:input.ID,Name:input.Name,Kind:kind,BaseURL:input.BaseURL,Enabled:input.Enabled}
	if kind == providerconfig.KindOpenAICompatible {
		config := input.OpenAICompatible
		if config == nil { config = &providerconfig.OpenAICompatibleConfig{BaseURL:input.BaseURL} }
		if strings.TrimSpace(config.BaseURL) == "" { config.BaseURL = input.BaseURL }
		provider.OpenAICompatible = config
		provider.BaseURL = config.BaseURL
	}
	if kind == providerconfig.KindCloudflareWorkersAI {
		provider.CloudflareWorkersAI = input.CloudflareWorkersAI
	}
	if err:=providerconfig.Validate(provider); err!=nil { return ProviderInfo{},err }
	if kind == providerconfig.KindOpenAICompatible {
		config, _ := provider.EffectiveOpenAICompatible()
		parsed,err:=url.Parse(config.BaseURL)
		if err!=nil || (parsed.Scheme!="http" && parsed.Scheme!="https") || parsed.Host=="" || parsed.User!=nil || parsed.RawQuery!="" || parsed.Fragment!="" || strings.Contains(parsed.Path,"..") {
			return ProviderInfo{},errors.New("base URL must be an absolute HTTP or HTTPS URL without embedded credentials, query parameters, fragments, or parent path segments")
		}
	}
	if _,err:=s.adapters.New(provider, s.credentialResolver()); err!=nil { return ProviderInfo{},err }

	s.mu.Lock()
	defer s.mu.Unlock()
	next:=make(map[string]providerconfig.Provider,len(s.providers)+1)
	for id,item:=range s.providers { next[id]=item }
	next[provider.ID]=provider
	if s.capabilityEvidence != nil {
		if err := s.capabilityEvidence.Clear(provider.ID, ""); err != nil {
			return ProviderInfo{}, fmt.Errorf("clear stale capability evidence for updated provider: %w", err)
		}
	}
	if err:=s.persist(next); err!=nil { return ProviderInfo{},err }
	s.providers=next
	s.invalidateModelCatalog(provider.ID)
	return ProviderInfo{ID:provider.ID,Name:provider.Name,Kind:provider.EffectiveKind(),BaseURL:provider.BaseURL,OpenAICompatible:provider.OpenAICompatible,CloudflareWorkersAI:provider.CloudflareWorkersAI,Enabled:provider.Enabled},nil
}

func (s *Service) SetProviderEnabled(providerID string,enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	provider,ok:=s.providers[providerID]
	if !ok { return fmt.Errorf("provider %q not found",providerID) }
	provider.Enabled=enabled
	next:=clone(s.providers)
	next[providerID]=provider
	if err:=s.persist(next); err!=nil { return err }
	s.providers=next
	s.invalidateModelCatalog(providerID)
	return nil
}

func (s *Service) DeleteProvider(providerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _,ok:=s.providers[providerID]; !ok { return fmt.Errorf("provider %q not found",providerID) }
	if s.capabilityEvidence != nil {
		if err := s.capabilityEvidence.Clear(providerID, ""); err != nil {
			return fmt.Errorf("clear capability evidence for deleted provider: %w", err)
		}
	}
	if s.credentials!=nil {
		if err:=s.credentials.Delete(context.Background(),providerID); err!=nil && !errors.Is(err,credentials.ErrNotFound) { return fmt.Errorf("delete provider credential: %w",err) }
	}
	next:=clone(s.providers)
	delete(next,providerID)
	if err:=s.persist(next); err!=nil { return err }
	s.providers=next
	s.invalidateModelCatalog(providerID)
	if s.logger!=nil { s.logger.Info("provider removed","provider_id",providerID) }
	return nil
}

func (s *Service) TestProviderConnection(providerID string) ConnectionResult {
	provider,ok:=s.get(providerID)
	if !ok { return ConnectionResult{ProviderID:providerID,Status:"not_found",Message:"Provider not found."} }
	if !provider.Enabled { return ConnectionResult{ProviderID:providerID,Status:"disabled",Message:"Enable this provider before testing its connection."} }
	models,err:=s.providerModels(context.Background(), provider, true)
	if err!=nil {
		status:="error"
		var apiErr modelgateway.ProviderAPIError
		if errors.As(err, &apiErr) && (apiErr.HTTPStatusCode() == http.StatusUnauthorized || apiErr.HTTPStatusCode() == http.StatusForbidden) { status = "authentication_required" }
		return ConnectionResult{ProviderID:providerID,Status:status,Message:safeError(err)}
	}
	return ConnectionResult{ProviderID:providerID,Status:"connected",Message:"Connection successful. Model discovery completed.",ModelCount:len(models)}
}

func (s *Service) ListProviderModels(providerID string) ([]modelgateway.Model,error) {
	provider,ok:=s.get(providerID)
	if !ok { return nil,fmt.Errorf("provider %q not found",providerID) }
	if !provider.Enabled { return nil,errors.New("provider is disabled") }
	return s.providerModels(context.Background(), provider, false)
}

// RefreshProviderModels performs model discovery only when explicitly requested by the user.
func (s *Service) RefreshProviderModels(providerID string) ([]modelgateway.Model, error) {
	provider, ok := s.get(providerID)
	if !ok {
		return nil, fmt.Errorf("provider %q not found", providerID)
	}
	if !provider.Enabled {
		return nil, errors.New("provider is disabled")
	}
	return s.providerModels(context.Background(), provider, true)
}

type ChatGenerationResult struct {
	Status string `json:"status"`
	Message string `json:"message"`
	Text string `json:"text,omitempty"`
	ProviderID string `json:"providerId,omitempty"`
	ModelID string `json:"modelId,omitempty"`
	InputTokens int `json:"inputTokens,omitempty"`
	OutputTokens int `json:"outputTokens,omitempty"`
	Retryable bool `json:"-"`
	ModelUnavailable bool `json:"-"`
}

// GenerateChat executes one text-chat request after enforcing the same policy
// and usage controls used by model tests. It never selects a fallback model.
func (s *Service) GenerateChat(parent context.Context, providerID, modelID string, messages []modelgateway.Message, consent bool) ChatGenerationResult {
	return s.generateChatStream(parent, providerID, modelID, messages, consent, nil)
}

// GenerateChatStream is a package-level orchestration helper rather than a
// bound Wails service method; callbacks are internal and never exposed to JS.
func GenerateChatStream(s *Service, parent context.Context, providerID, modelID string, messages []modelgateway.Message, consent bool, onChunk func(string)) ChatGenerationResult {
	if s == nil {
		return ChatGenerationResult{Status:"error", Message:"Provider service is unavailable."}
	}
	return s.generateChatStream(parent, providerID, modelID, messages, consent, onChunk)
}

// generateChatStream streams provider chunks when the adapter supports it.
// Providers without the optional streaming interface retain ordinary generation.
func (s *Service) generateChatStream(parent context.Context, providerID, modelID string, messages []modelgateway.Message, consent bool, onChunk func(string)) ChatGenerationResult {
	return s.generateChatStreamWithCost(parent, providerID, modelID, messages, consent, onChunk, nil)
}

func (s *Service) generateChatStreamWithCost(parent context.Context, providerID, modelID string, messages []modelgateway.Message, consent bool, onChunk func(string), estimatedCost *usageledger.Cost) ChatGenerationResult {
	result := ChatGenerationResult{Status:"error"}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 120*time.Second)
	defer cancel()
	if errors.Is(ctx.Err(), context.Canceled) {
		result.Status = "cancelled"
		result.Message = "Request cancelled before it was sent."
		return result
	}
	if strings.TrimSpace(modelID) == "" || len(messages) == 0 {
		result.Message = "A model and at least one message are required."
		return result
	}
	if len(messages) > 101 {
		result.Message = "This conversation is too long for the initial chat runtime. Start a new conversation or shorten its history."
		return result
	}
	inputBytes := 0
	imagePayloadBytes := 0
	imageCount := 0
	audioCount := 0
	videoCount := 0
	for _, message := range messages {
		if strings.TrimSpace(message.Content) == "" && len(message.Attachments) == 0 && len(message.AudioAttachments) == 0 && len(message.VideoAttachments) == 0 {
			result.Message = "A message must contain text or an attachment."
			return result
		}
		if len(message.Content) > 1_000_000 {
			result.Message = "A message exceeds the supported text size."
			return result
		}
		inputBytes += len(message.Content)
		for _, attachment := range message.Attachments {
			imagePayloadBytes += len(attachment.DataURL)
			imageCount++
		}
		for _, attachment := range message.AudioAttachments {
			if len(attachment.Data) == 0 {
				result.Message = "An audio attachment is empty."
				return result
			}
			audioCount++
			inputBytes += len(attachment.Name) + len(attachment.MIMEType)
		}
		for _, attachment := range message.VideoAttachments {
			if len(attachment.Data) == 0 { result.Message = "A video attachment is empty."; return result }
			videoCount++
			inputBytes += len(attachment.Name) + len(attachment.MIMEType)
		}
		if inputBytes > 1_000_000 || imagePayloadBytes > 14*1024*1024 {
			result.Message = "Conversation text or image payload exceeds the supported request limit."
			return result
		}
	}
	provider, ok := s.get(providerID)
	if !ok {
		result.Status = "not_found"
		result.Message = "Provider not found."
		return result
	}
	if !provider.Enabled {
		result.Status = "blocked"
		result.Message = "The selected provider is disabled."
		return result
	}
	adapter, err := s.adapter(provider)
	if err != nil {
		result.Message = safeError(err)
		return result
	}
	if audioCount > 0 {
		if err := s.validateAudioRequest(ctx, provider, adapter, modelID, messages); err != nil {
			result.Status = "unsupported"
			result.Message = err.Error()
			return result
		}
	}
	if videoCount > 0 {
		if err := s.validateVideoRequest(ctx, provider, adapter, modelID, messages); err != nil {
			result.Status = "unsupported"
			result.Message = err.Error()
			return result
		}
	}

	gateHeld := false
	select {
	case s.executionGate <- struct{}{}:
		gateHeld = true
		defer func() {
			if gateHeld {
				<-s.executionGate
			}
		}()
	case <-ctx.Done():
		result.Status = "cancelled"
		result.Message = "Request cancelled before it was sent."
		return result
	}

	inputEstimate := (inputBytes + 3) / 4 + imageCount*2048 + audioCount*8192 + videoCount*16384
	if inputEstimate < 1 { inputEstimate = 1 }
	const maxOutputTokens = 1024
	estimateID, err := usageRecordID()
	if err != nil {
		result.Message = "Could not create a usage record ID."
		return result
	}
	now := time.Now().UTC()
	external := providerUsesExternalService(provider)
	estimate := usageledger.Record{
		ID: estimateID, OccurredAt: now, ProviderID: providerID, ModelID: modelID,
		Operation: "chat", Source: usageledger.SourceEstimate, Requests: 1,
		InputTokens: int64(inputEstimate), OutputTokens: maxOutputTokens,
		ExternalProvider: external, ExternalData: external, Cost: estimatedCost,
	}
	policy := s.GetExecutionPolicy()
	windowStart, windowEnd, _, windowErr := usageWindowBounds(string(policy.BudgetWindow), now)
	if windowErr != nil {
		result.Message = "Could not resolve usage budget window: " + safeError(windowErr)
		return result
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		result.Status = "cancelled"
		result.Message = "Request cancelled before it was sent."
		return result
	}
	policy = s.GetExecutionPolicy()
	windowStart, windowEnd, _, windowErr = usageWindowBounds(string(policy.BudgetWindow), now)
	if windowErr != nil {
		result.Message = "Could not resolve current usage budget window: " + safeError(windowErr)
		return result
	}
	decision, err := s.ledger.ReserveEstimate(policy, windowStart, windowEnd, estimate, consent)
	// ReserveEstimate atomically checks and records the budget reservation.
	// Release the execution gate before network I/O so independent agent
	// tasks can call providers concurrently without racing the budget.
	<-s.executionGate
	gateHeld = false
	if err != nil {
		result.Message = "Could not evaluate and reserve execution usage: " + safeError(err)
		return result
	}
	if decision.Blocked {
		result.Status = "blocked"
		result.Message = "Execution policy blocked this request: " + strings.Join(decision.Reasons, ", ")
		return result
	}
	if decision.ApprovalRequired && !consent {
		result.Status = "approval_required"
		result.Message = "This request requires approval before it is sent to the selected provider. Pricing or data handling may be unknown."
		return result
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		if err := recordUnsentUsageReservation(s.ledger, estimateID, providerID, modelID, "chat", external); err != nil && s.logger != nil {
			s.logger.Error("failed to release cancelled chat usage reservation", "provider_id", providerID, "error", err)
		}
		result.Status = "cancelled"
		result.Message = "Request cancelled before it was sent."
		return result
	}

	maxTokens := maxOutputTokens
	request := modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID:modelgateway.ProviderID(providerID),ID:modelID},
		Messages: messages,
		MaxOutputTokens: &maxTokens,
	}
	generationStartedAt := time.Now()
	var response modelgateway.GenerateResponse
	var partial strings.Builder
	streamChunk := func(chunk string) {
		if chunk == "" { return }
		partial.WriteString(chunk)
		if onChunk != nil { onChunk(chunk) }
	}
	if streaming, ok := adapter.(modelgateway.StreamingProvider); ok {
		response, err = streaming.GenerateStream(ctx, request, streamChunk)
		if errors.Is(err, modelgateway.ErrStreamingUnsupported) && ctx.Err() == nil {
			// The endpoint explicitly rejected stream mode before returning a
			// completion. Account for that extra request and re-check the budget
			// before issuing the ordinary generation request.
			fallbackEstimateID, idErr := usageRecordID()
			if idErr != nil {
				result.Message = "Could not create a usage record for the non-streaming fallback."
				return result
			}
			fallbackNow := time.Now().UTC()
			fallbackEstimate := usageledger.Record{
				ID: fallbackEstimateID, OccurredAt: fallbackNow,
				ProviderID: providerID, ModelID: modelID,
				Operation: "chat-stream-fallback", Source: usageledger.SourceEstimate,
				Requests: 1, ExternalProvider: external, ExternalData: external, Cost: estimatedCost,
			}
			fallbackPolicy := s.GetExecutionPolicy()
			fallbackStart, fallbackEnd, _, fallbackWindowErr := usageWindowBounds(string(fallbackPolicy.BudgetWindow), fallbackNow)
			if fallbackWindowErr != nil {
				result.Message = "Could not resolve fallback usage budget window: " + safeError(fallbackWindowErr)
				return result
			}
			fallbackDecision, decisionErr := s.ledger.ReserveEstimate(fallbackPolicy, fallbackStart, fallbackEnd, fallbackEstimate, consent)
			if decisionErr != nil {
				result.Message = "Could not evaluate and reserve fallback usage: " + safeError(decisionErr)
				return result
			}
			if fallbackDecision.Blocked {
				result.Status = "blocked"
				result.Message = "Execution policy blocked the additional non-streaming fallback request: " + strings.Join(fallbackDecision.Reasons, ", ")
				return result
			}
			if fallbackDecision.ApprovalRequired && !consent {
				result.Status = "approval_required"
				result.Message = "The additional non-streaming fallback request requires approval."
				return result
			}
			if errors.Is(ctx.Err(), context.Canceled) {
				if releaseErr := recordUnsentUsageReservation(s.ledger, fallbackEstimateID, providerID, modelID, "chat-stream-fallback", external); releaseErr != nil && s.logger != nil {
					s.logger.Error("failed to release cancelled fallback usage reservation", "provider_id", providerID, "error", releaseErr)
				}
				result.Status = "cancelled"
				result.Message = "Request cancelled before the fallback request was sent."
				return result
			}
			response, err = adapter.Generate(ctx, request)
		}
	} else {
		response, err = adapter.Generate(ctx, request)
	}
	if err != nil {
		result.Text = partial.String()
		status := modelStatusForRuntimeError(err)
		if status != "" {
			if statusErr := s.updateModelStatus(providerID, modelID, status); statusErr != nil && s.logger != nil {
				s.logger.Warn("could not persist model failure status", "provider_id", providerID, "model_id", modelID, "error", statusErr)
			}
		}
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
			result.Status = "cancelled"
			result.Message = "Request cancelled. The provider may already have processed part or all of it."
			return result
		}
		recordChatOutcome(s.ledger, s.logger, estimateID, providerID, modelID, external, usageledger.OutcomeFailure, time.Since(generationStartedAt), modelgateway.TokenUsage{}, estimatedCost)
		result.Message = safeError(err)
		result.ModelUnavailable = isModelPlanUnavailableError(err)
		result.Retryable = !errors.Is(ctx.Err(), context.DeadlineExceeded) && isRetryableAutomaticError(err)
		return result
	}
	if response.Text == "" { response.Text = partial.String() }
	if strings.TrimSpace(response.Text) == "" {
		recordChatOutcome(s.ledger, s.logger, estimateID, providerID, modelID, external, usageledger.OutcomeFailure, time.Since(generationStartedAt), response.Usage, estimatedCost)
		result.Message = "The provider returned an empty response."
		result.Retryable = true
		return result
	}
	recordChatOutcome(s.ledger, s.logger, estimateID, providerID, modelID, external, usageledger.OutcomeSuccess, time.Since(generationStartedAt), response.Usage, estimatedCost)
	if statusErr := s.updateModelStatus(providerID, modelID, modelgateway.ModelStatusReady); statusErr != nil && s.logger != nil {
		s.logger.Warn("could not persist successful model status", "provider_id", providerID, "model_id", modelID, "error", statusErr)
	}
	result.Status = "generated"
	result.Message = "Generation completed."
	result.Text = response.Text
	result.ProviderID = providerID
	result.ModelID = modelID
	result.InputTokens = response.Usage.InputTokens
	result.OutputTokens = response.Usage.OutputTokens
	return result
}


func recordUnsentUsageReservation(ledger *usageledger.Ledger, estimateID, providerID, modelID, operation string, external bool) error {
	actualID, err := usageRecordID()
	if err != nil {
		return err
	}
	return ledger.Append(usageledger.Record{
		ID: actualID,
		SupersedesID: estimateID,
		OccurredAt: time.Now().UTC(),
		ProviderID: providerID,
		ModelID: modelID,
		Operation: operation,
		Source: usageledger.SourceActual,
		Requests: 0,
		ExternalProvider: external,
		ExternalData: external,
	})
}

func providerUsesExternalService(provider providerconfig.Provider) bool {
	if provider.EffectiveKind() == providerconfig.KindCloudflareWorkersAI {
		return true
	}
	config, ok := provider.EffectiveOpenAICompatible()
	if !ok { return true }
	parsed, err := url.Parse(config.BaseURL)
	if err != nil { return true }
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || host == "::1" || host == "127.0.0.1" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return false
	}
	return true
}

// ChatToolGenerationResult represents one provider turn that may contain
// text or native function calls. Each turn is independently usage-accounted.
type ChatToolGenerationResult struct {
	Status string `json:"status"`
	Message string `json:"message"`
	Text string `json:"text,omitempty"`
	ToolCalls []modelgateway.ToolCall `json:"toolCalls,omitempty"`
	InputTokens int `json:"inputTokens,omitempty"`
	OutputTokens int `json:"outputTokens,omitempty"`
}

// GenerateChatWithTools uses only adapters that explicitly implement the
// optional native tool-calling contract. It never falls back to text-only
// generation after a tool-capability mismatch.
func GenerateChatWithTools(s *Service, parent context.Context, providerID, modelID string, messages []modelgateway.Message, tools []modelgateway.ToolDefinition, consent bool) ChatToolGenerationResult {
	if s == nil {
		return ChatToolGenerationResult{Status: "error", Message: "Provider service is unavailable."}
	}
	return s.generateChatWithTools(parent, providerID, modelID, messages, tools, consent)
}

func (s *Service) generateChatWithTools(parent context.Context, providerID, modelID string, messages []modelgateway.Message, tools []modelgateway.ToolDefinition, consent bool) ChatToolGenerationResult {
	result := ChatToolGenerationResult{Status: "error", ToolCalls: []modelgateway.ToolCall{}}
	if s.ledger == nil {
		result.Message = "Provider usage service is unavailable."
		return result
	}
	if parent == nil { parent = context.Background() }
	ctx, cancel := context.WithTimeout(parent, 120*time.Second)
	defer cancel()
	if strings.TrimSpace(modelID) == "" || len(messages) == 0 {
		result.Message = "A model and at least one message are required."
		return result
	}
	if len(messages) > 101 || len(tools) == 0 || len(tools) > 16 {
		result.Message = "Tool-enabled requests exceed the supported message or tool count."
		return result
	}
	inputBytes := 0
	audioCount := 0
	videoCount := 0
	for _, message := range messages {
		if len(message.Content) > 1_000_000 || len(message.ToolCalls) > 16 {
			result.Message = "A message exceeds the supported size or tool-call count."
			return result
		}
		inputBytes += len(message.Content)
		for _, attachment := range message.AudioAttachments {
			if len(attachment.Data) == 0 {
				result.Message = "An audio attachment is empty."
				return result
			}
			audioCount++
			inputBytes += len(attachment.Name) + len(attachment.MIMEType)
		}
		for _, attachment := range message.VideoAttachments {
			if len(attachment.Data) == 0 { result.Message = "A video attachment is empty."; return result }
			videoCount++
			inputBytes += len(attachment.Name) + len(attachment.MIMEType)
		}
		for _, call := range message.ToolCalls {
			if len(call.ID) > 128 || len(call.Function.Name) > 128 || len(call.Function.Arguments) > 32*1024 {
				result.Message = "A prior tool call exceeds the supported identifier or argument limit."
				return result
			}
			inputBytes += len(call.ID) + len(call.Function.Name) + len(call.Function.Arguments)
		}
		if inputBytes > 1_000_000 {
			result.Message = "Conversation context exceeds the 1 MB request limit."
			return result
		}
	}
	toolBytes := 0
	for _, tool := range tools {
		if tool.Type != "function" || strings.TrimSpace(tool.Function.Name) == "" || len(tool.Function.Parameters) == 0 {
			result.Message = "A tool definition is invalid."
			return result
		}
		toolBytes += len(tool.Function.Parameters) + len(tool.Function.Description) + len(tool.Function.Name)
		if toolBytes > 128*1024 {
			result.Message = "Tool definitions exceed the 128 KiB request limit."
			return result
		}
	}
	provider, ok := s.get(providerID)
	if !ok { result.Status = "not_found"; result.Message = "Provider not found."; return result }
	if !provider.Enabled { result.Status = "blocked"; result.Message = "The selected provider is disabled."; return result }
	adapter, err := s.adapter(provider)
	if err != nil { result.Message = safeError(err); return result }
	if audioCount > 0 {
		if err := s.validateAudioRequest(ctx, provider, adapter, modelID, messages); err != nil {
			result.Status = "unsupported"
			result.Message = err.Error()
			return result
		}
	}
	if videoCount > 0 {
		if err := s.validateVideoRequest(ctx, provider, adapter, modelID, messages); err != nil {
			result.Status = "unsupported"
			result.Message = err.Error()
			return result
		}
	}
	providerFingerprint, fingerprintErr := s.providerCatalogFingerprint(provider)
	if fingerprintErr != nil && s.logger != nil {
		s.logger.Warn("could not fingerprint provider for runtime capability evidence", "provider_id", providerID, "error", fingerprintErr)
	}
	toolProvider, ok := adapter.(modelgateway.ToolCallingProvider)
	if !ok {
		result.Status = "unsupported"
		result.Message = "The selected provider adapter does not support native tool calling."
		return result
	}
	gateHeld := false
	select {
	case s.executionGate <- struct{}{}:
		gateHeld = true
		defer func() {
			if gateHeld {
				<-s.executionGate
			}
		}()
	case <-ctx.Done():
		result.Status = "cancelled"; result.Message = "Request cancelled before it was sent."; return result
	}
	inputEstimate := (inputBytes + toolBytes + 3) / 4 + audioCount*8192
	if inputEstimate < 1 { inputEstimate = 1 }
	const maxOutputTokens = 1024
	estimateID, err := usageRecordID()
	if err != nil { result.Message = "Could not create a usage record ID."; return result }
	now := time.Now().UTC()
	external := providerUsesExternalService(provider)
	estimate := usageledger.Record{
		ID: estimateID, OccurredAt: now, ProviderID: providerID, ModelID: modelID,
		Operation: "agent-tool-chat", Source: usageledger.SourceEstimate, Requests: 1,
		InputTokens: int64(inputEstimate), OutputTokens: maxOutputTokens,
		ExternalProvider: external, ExternalData: external,
	}
	policy := s.GetExecutionPolicy()
	start, end, _, err := usageWindowBounds(string(policy.BudgetWindow), now)
	if err != nil { result.Message = "Could not resolve usage budget window: " + safeError(err); return result }
	policy = s.GetExecutionPolicy()
	start, end, _, err = usageWindowBounds(string(policy.BudgetWindow), now)
	if err != nil { result.Message = "Could not resolve current usage budget window: " + safeError(err); return result }
	reservation, err := s.ledger.ReserveEstimate(policy, start, end, estimate, consent)
	// The ledger reservation is atomic; do not hold the global gate while
	// waiting for the provider response.
	<-s.executionGate
	gateHeld = false
	if err != nil { result.Message = "Could not reserve estimated usage: " + safeError(err); return result }
	if reservation.Blocked {
		result.Status = "blocked"; result.Message = "Execution policy blocked this request: " + strings.Join(reservation.Reasons, ", "); return result
	}
	if reservation.ApprovalRequired && !consent {
		result.Status = "approval_required"; result.Message = "This provider request requires user approval before it is sent."; return result
	}
	if ctx.Err() != nil {
		if releaseErr := recordUnsentUsageReservation(s.ledger, estimateID, providerID, modelID, "agent-tool-chat", external); releaseErr != nil && s.logger != nil {
			s.logger.Error("failed to release cancelled tool-chat reservation", "provider_id", providerID, "error", releaseErr)
		}
		result.Status = "cancelled"; result.Message = "Request cancelled before it was sent."; return result
	}
	maxTokens := maxOutputTokens
	response, err := toolProvider.GenerateWithTools(ctx, modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: modelgateway.ProviderID(providerID), ID: modelID},
		Messages: messages, MaxOutputTokens: &maxTokens, Tools: tools, ToolChoice: "auto",
	})
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
			result.Status = "cancelled"; result.Message = "Request cancelled. The provider may already have processed it."; return result
		}
		if isExplicitToolCallingUnsupported(err) {
			s.recordToolCallingCapability(providerID, modelID, providerFingerprint, modelgateway.CapabilityUnsupported)
		}
		result.Message = safeError(err); return result
	}
	if hasValidToolCallEnvelope(response.ToolCalls) {
		s.recordToolCallingCapability(providerID, modelID, providerFingerprint, modelgateway.CapabilityVerified)
	}
	if len(response.ToolCalls) > 8 {
		result.Message = "The model returned more than the 8-call per-turn limit."; return result
	}
	if strings.TrimSpace(response.Text) == "" && len(response.ToolCalls) == 0 {
		result.Message = "The provider returned neither text nor tool calls."; return result
	}
	if response.Usage.InputTokens > 0 || response.Usage.OutputTokens > 0 {
		actualID, idErr := usageRecordID()
		if idErr == nil {
			actual := usageledger.Record{
				ID: actualID, SupersedesID: estimateID, OccurredAt: time.Now().UTC(),
				ProviderID: providerID, ModelID: modelID, Operation: "agent-tool-chat",
				Source: usageledger.SourceActual, Requests: 1,
				InputTokens: int64(response.Usage.InputTokens), OutputTokens: int64(response.Usage.OutputTokens),
				ExternalProvider: external, ExternalData: external,
			}
			if appendErr := s.ledger.Append(actual); appendErr != nil && s.logger != nil {
				s.logger.Error("failed to record actual tool-chat usage", "provider_id", providerID, "model_id", modelID, "error", appendErr)
			}
		} else if s.logger != nil {
			s.logger.Error("failed to create actual tool-chat usage record ID", "provider_id", providerID, "error", idErr)
		}
	}
	result.Status = "generated"
	result.Message = "Tool-enabled generation completed."
	result.Text = response.Text
	result.ToolCalls = response.ToolCalls
	result.InputTokens = response.Usage.InputTokens
	result.OutputTokens = response.Usage.OutputTokens
	return result
}

// TestProviderModel performs one small, explicit generation request. The
// consent argument must be true after the user has been told this request may
// consume quota or incur charges. Policy and budget checks are repeated here
// so callers cannot bypass them by invoking the backend directly.
func (s *Service) TestProviderModel(providerID, modelID string, consent bool) ModelTestResult {
	result := ModelTestResult{
		ProviderID: providerID,
		ModelID: strings.TrimSpace(modelID),
		Availability: modelgateway.AvailabilityUnknown,
	}
	if result.ModelID == "" {
		result.Status = "error"
		result.Message = "A model ID is required."
		return result
	}
	provider, ok := s.get(providerID)
	if !ok {
		result.Status = "not_found"
		result.Message = "Provider not found."
		return result
	}
	if !provider.Enabled {
		result.Status = "disabled"
		result.Message = "Enable this provider before testing a model."
		return result
	}
	adapter, err := s.adapter(provider)
	if err != nil {
		result.Status = "error"
		result.Message = safeError(err)
		return result
	}

	s.executionGate <- struct{}{}
	defer func() { <-s.executionGate }()

	estimateID, err := usageRecordID()
	if err != nil {
		result.Status = "error"
		result.Message = "Could not create a usage record ID."
		return result
	}
	now := time.Now().UTC()
	estimate := usageledger.Record{
		ID: estimateID, OccurredAt: now, ProviderID: providerID, ModelID: result.ModelID,
		Operation: "model-test", Source: usageledger.SourceEstimate,
		Requests: 1, InputTokens: 16, OutputTokens: 8, ExternalProvider: true,
	}
	policy := s.GetExecutionPolicy()
	windowStart, windowEnd, _, windowErr := usageWindowBounds(string(policy.BudgetWindow), now)
	if windowErr != nil {
		result.Status = "error"
		result.Message = "Could not resolve usage budget window: " + safeError(windowErr)
		return result
	}
	decision, err := s.ledger.Evaluate(policy, windowStart, windowEnd, estimate)
	if err != nil {
		result.Status = "error"
		result.Message = "Could not evaluate execution policy: " + safeError(err)
		return result
	}
	if decision.Blocked {
		result.Status = "blocked"
		result.Message = "The execution policy blocked this test: " + strings.Join(decision.Reasons, ", ")
		return result
	}
	if !consent {
		result.Status = "approval_required"
		result.Message = "This test sends a generation request and may consume quota or incur charges. Explicit user confirmation is required."
		return result
	}
	policy = s.GetExecutionPolicy()
	windowStart, windowEnd, _, windowErr = usageWindowBounds(string(policy.BudgetWindow), now)
	if windowErr != nil {
		result.Status = "error"
		result.Message = "Could not resolve current usage budget window: " + safeError(windowErr)
		return result
	}
	decision, err = s.ledger.ReserveEstimate(policy, windowStart, windowEnd, estimate, true)
	if err != nil {
		result.Status = "error"
		result.Message = "Could not reserve estimated usage; request was not sent: " + safeError(err)
		return result
	}
	if decision.Blocked {
		result.Status = "blocked"
		result.Message = "The execution policy blocked this test: " + strings.Join(decision.Reasons, ", ")
		return result
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	maxTokens := 8
	response, err := adapter.Generate(ctx, modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: modelgateway.ProviderID(providerID), ID: result.ModelID},
		Messages: []modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Reply with the single word OK."}},
		MaxOutputTokens: &maxTokens,
	})
	result.TestedAt = time.Now().UTC().Format(time.RFC3339)
	if err == nil {
		actualID, idErr := usageRecordID()
		if idErr == nil {
			actual := usageledger.Record{
				ID: actualID, SupersedesID: estimateID, OccurredAt: time.Now().UTC(),
				ProviderID: providerID, ModelID: result.ModelID, Operation: "model-test",
				Source: usageledger.SourceActual, Requests: 1,
				InputTokens: int64(response.Usage.InputTokens),
				OutputTokens: int64(response.Usage.OutputTokens),
				ExternalProvider: true,
			}
			if appendErr := s.ledger.Append(actual); appendErr != nil && s.logger != nil {
				s.logger.Error("failed to record actual model test usage", "provider_id", providerID, "model_id", result.ModelID, "error", appendErr)
			}
		} else if s.logger != nil {
			s.logger.Error("failed to create actual usage record ID", "provider_id", providerID, "error", idErr)
		}
	}
	// On provider failure, keep the estimate. The request count remains useful,
	// while unknown token usage is not misrepresented as actual usage.
	if err != nil {
		result.Status, result.Message = classifyModelTestError(err)
		if lifecycle := modelStatusForRuntimeError(err); lifecycle != "" {
			if statusErr := s.updateModelStatus(providerID, result.ModelID, lifecycle); statusErr != nil && s.logger != nil {
				s.logger.Warn("could not persist model test failure status", "provider_id", providerID, "model_id", result.ModelID, "error", statusErr)
			}
		}
		if result.Status == "unavailable" {
			result.Availability = modelgateway.AvailabilityUnavailable
		}
		return result
	}
	result.Status = "available"
	result.Availability = modelgateway.AvailabilityAvailable
	if statusErr := s.updateModelStatus(providerID, result.ModelID, modelgateway.ModelStatusReady); statusErr != nil && s.logger != nil {
		s.logger.Warn("could not persist successful model test status", "provider_id", providerID, "model_id", result.ModelID, "error", statusErr)
	}
	result.Message = "A generation request succeeded."
	result.InputTokens = response.Usage.InputTokens
	result.OutputTokens = response.Usage.OutputTokens
	return result
}

func usageRecordID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func classifyModelTestError(err error) (string, string) {
	var apiErr modelgateway.ProviderAPIError
	if errors.As(err, &apiErr) {
		message := safeError(err)
		switch {
		case apiErr.HTTPStatusCode() == http.StatusUnauthorized || apiErr.HTTPStatusCode() == http.StatusForbidden:
			return "authentication_required", message
		case apiErr.HTTPStatusCode() == http.StatusTooManyRequests:
			return "rate_limited", message
		case strings.EqualFold(apiErr.ProviderCode(), "model_not_found") ||
			strings.Contains(strings.ToLower(apiErr.ProviderMessage()), "model not found") ||
			strings.Contains(strings.ToLower(apiErr.ProviderMessage()), "model does not exist"):
			return "unavailable", message
		default:
			return "error", message
		}
	}
	return "error", safeError(err)
}

func (s *Service) discoverModels(ctx context.Context, adapter modelgateway.Provider) ([]modelgateway.Model,error) {
	registry:=modelgateway.NewRegistry()
	if err:=registry.Register(adapter); err!=nil { return nil,err }
	return modelgateway.NewRouter(registry).ListModels(ctx,adapter.Descriptor().ID)
}

func (s *Service) get(id string)(providerconfig.Provider,bool) {
	s.mu.RLock(); defer s.mu.RUnlock()
	provider,ok:=s.providers[id]
	return provider,ok
}

func (s *Service) credentialResolver() provideradapter.CredentialResolver {
	if s.credentials == nil { return nil }
	return func(ctx context.Context, providerID string) (string, error) {
		key, err := s.credentials.Get(ctx, providerID)
		if errors.Is(err, credentials.ErrNotFound) { return "", nil }
		return key, err
	}
}

func (s *Service) adapter(provider providerconfig.Provider)(modelgateway.Provider,error) {
	return s.adapters.New(provider, s.credentialResolver())
}

func (s *Service) persist(providers map[string]providerconfig.Provider) error {
	items:=make([]providerconfig.Provider,0,len(providers))
	for _,provider:=range providers { items=append(items,provider) }
	sort.Slice(items,func(i,j int)bool{return items[i].ID<items[j].ID})
	if err:=s.store.Save(providerconfig.Document{SchemaVersion:2,Providers:items}); err!=nil { return fmt.Errorf("persist providers: %w",err) }
	return nil
}

func clone(source map[string]providerconfig.Provider)map[string]providerconfig.Provider {
	result:=make(map[string]providerconfig.Provider,len(source))
	for id,provider:=range source { result[id]=provider }
	return result
}

func safeError(err error) string {
	message:=strings.TrimSpace(err.Error())
	if len(message)>500 { message=message[:500] }
	return message
}

func modelStatusForRuntimeError(err error) modelgateway.ModelStatus {
	if err == nil { return "" }
	if isModelPlanUnavailableError(err) || isExplicitModelNotFoundError(err) {
		return modelgateway.ModelStatusUnavailable
	}
	if isModelQuotaExhaustedError(err) {
		return modelgateway.ModelStatusExhausted
	}
	if isRetryableAutomaticError(err) {
		return modelgateway.ModelStatusTemporaryError
	}
	return ""
}

func isExplicitModelNotFoundError(err error) bool {
	var apiErr modelgateway.ProviderAPIError
	if !errors.As(err, &apiErr) { return false }
	code := strings.ToLower(strings.TrimSpace(apiErr.ProviderCode()))
	message := strings.ToLower(strings.TrimSpace(apiErr.ProviderMessage()))
	return code == "model_not_found" || (apiErr.HTTPStatusCode() == http.StatusNotFound &&
		(strings.Contains(message, "model not found") || strings.Contains(message, "model does not exist")))
}

// Only provider messages that explicitly describe exhausted quota/credits are
// terminal. Generic HTTP 429 rate limiting remains temporary and retryable.
func isModelQuotaExhaustedError(err error) bool {
	var apiErr modelgateway.ProviderAPIError
	if !errors.As(err, &apiErr) || apiErr.HTTPStatusCode() != http.StatusTooManyRequests { return false }
	message := strings.ToLower(strings.TrimSpace(apiErr.ProviderMessage()))
	return strings.Contains(message, "quota exceeded") ||
		strings.Contains(message, "quota exhausted") ||
		strings.Contains(message, "credits exhausted") ||
		strings.Contains(message, "insufficient credits") ||
		strings.Contains(message, "usage limit reached") ||
		strings.Contains(message, "monthly limit reached")
}
