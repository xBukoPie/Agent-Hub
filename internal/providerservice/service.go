package providerservice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/credentials"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/provideradapter"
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
	store *providerconfig.Store
	credentials CredentialChecker
	logger *slog.Logger
	providers map[string]providerconfig.Provider
	adapters *provideradapter.Registry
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
	return &Service{store:store,credentials:credentialStore,logger:logger,providers:map[string]providerconfig.Provider{},adapters:adapters}
}

func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	doc,err:=s.store.Load()
	if err!=nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	s.providers=make(map[string]providerconfig.Provider,len(doc.Providers))
	for _,provider:=range doc.Providers { s.providers[provider.ID]=provider }
	return nil
}

func (s *Service) ServiceShutdown() error { return nil }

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
	if err:=s.persist(next); err!=nil { return ProviderInfo{},err }
	s.providers=next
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
	return nil
}

func (s *Service) DeleteProvider(providerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _,ok:=s.providers[providerID]; !ok { return fmt.Errorf("provider %q not found",providerID) }
	if s.credentials!=nil {
		if err:=s.credentials.Delete(context.Background(),providerID); err!=nil && !errors.Is(err,credentials.ErrNotFound) { return fmt.Errorf("delete provider credential: %w",err) }
	}
	next:=clone(s.providers)
	delete(next,providerID)
	if err:=s.persist(next); err!=nil { return err }
	s.providers=next
	if s.logger!=nil { s.logger.Info("provider removed","provider_id",providerID) }
	return nil
}

func (s *Service) TestProviderConnection(providerID string) ConnectionResult {
	provider,ok:=s.get(providerID)
	if !ok { return ConnectionResult{ProviderID:providerID,Status:"not_found",Message:"Provider not found."} }
	if !provider.Enabled { return ConnectionResult{ProviderID:providerID,Status:"disabled",Message:"Enable this provider before testing its connection."} }
	adapter,err:=s.adapter(provider)
	if err!=nil { return ConnectionResult{ProviderID:providerID,Status:"error",Message:safeError(err)} }
	models,err:=s.discoverModels(context.Background(),adapter)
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
	adapter,err:=s.adapter(provider)
	if err!=nil { return nil,err }
	return s.discoverModels(context.Background(),adapter)
}

// TestProviderModel performs one small, explicit generation request. Callers
// must make the possible provider usage/cost clear before invoking this method.
func (s *Service) TestProviderModel(providerID, modelID string) ModelTestResult {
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
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	maxTokens := 8
	response, err := adapter.Generate(ctx, modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: modelgateway.ProviderID(providerID), ID: result.ModelID},
		Messages: []modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Reply with the single word OK."}},
		MaxOutputTokens: &maxTokens,
	})
	result.TestedAt = time.Now().UTC().Format(time.RFC3339)
	if err != nil {
		result.Status, result.Message = classifyModelTestError(err)
		if result.Status == "unavailable" {
			result.Availability = modelgateway.AvailabilityUnavailable
		}
		return result
	}
	result.Status = "available"
	result.Availability = modelgateway.AvailabilityAvailable
	result.Message = "A generation request succeeded."
	result.InputTokens = response.Usage.InputTokens
	result.OutputTokens = response.Usage.OutputTokens
	return result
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
