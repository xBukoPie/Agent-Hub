package providerservice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/credentials"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/providers/openaicompat"
)

type CredentialChecker interface { Get(context.Context,string)(string,error); Delete(context.Context,string) error }

type ProviderInfo struct {
	ID string `json:"id"`
	Name string `json:"name"`
	BaseURL string `json:"baseUrl"`
	Enabled bool `json:"enabled"`
	HasCredential bool `json:"hasCredential"`
	Kind string `json:"kind"`
}

type SaveProviderInput struct {
	ID string `json:"id"`
	Name string `json:"name"`
	BaseURL string `json:"baseUrl"`
	Enabled bool `json:"enabled"`
}

type ConnectionResult struct {
	ProviderID string `json:"providerId"`
	Status string `json:"status"`
	Message string `json:"message"`
	ModelCount int `json:"modelCount"`
}

type Service struct {
	mu sync.RWMutex
	store *providerconfig.Store
	credentials CredentialChecker
	logger *slog.Logger
	providers map[string]providerconfig.Provider
}

func New(store *providerconfig.Store, credentialStore CredentialChecker, logger *slog.Logger) *Service {
	return &Service{store:store,credentials:credentialStore,logger:logger,providers:map[string]providerconfig.Provider{}}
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
		result=append(result,ProviderInfo{ID:provider.ID,Name:provider.Name,BaseURL:provider.BaseURL,Enabled:provider.Enabled,HasCredential:hasCredential,Kind:"openai-compatible"})
	}
	return result,nil
}

func (s *Service) SaveProvider(input SaveProviderInput) (ProviderInfo,error) {
	input.ID=strings.TrimSpace(input.ID)
	input.Name=strings.TrimSpace(input.Name)
	input.BaseURL=strings.TrimSpace(input.BaseURL)
	provider:=providerconfig.Provider{ID:input.ID,Name:input.Name,BaseURL:input.BaseURL,Enabled:input.Enabled}
	if err:=providerconfig.Validate(provider); err!=nil { return ProviderInfo{},err }
	parsed,err:=url.Parse(provider.BaseURL)
	if err!=nil || (parsed.Scheme!="http" && parsed.Scheme!="https") || parsed.Host=="" || parsed.User!=nil || parsed.RawQuery!="" || parsed.Fragment!="" || strings.Contains(parsed.Path,"..") {
		return ProviderInfo{},errors.New("base URL must be an absolute HTTP or HTTPS URL without embedded credentials, query parameters, fragments, or parent path segments")
	}
	if _,err:=openaicompat.New(openaicompat.Config{ID:modelgateway.ProviderID(provider.ID),Name:provider.Name,BaseURL:provider.BaseURL}); err!=nil { return ProviderInfo{},err }

	s.mu.Lock()
	defer s.mu.Unlock()
	next:=make(map[string]providerconfig.Provider,len(s.providers)+1)
	for id,item:=range s.providers { next[id]=item }
	next[provider.ID]=provider
	if err:=s.persist(next); err!=nil { return ProviderInfo{},err }
	s.providers=next
	return ProviderInfo{ID:provider.ID,Name:provider.Name,BaseURL:provider.BaseURL,Enabled:provider.Enabled,Kind:"openai-compatible"},nil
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
		var httpErr *openaicompat.HTTPError
		if errors.As(err,&httpErr) && (httpErr.StatusCode==401 || httpErr.StatusCode==403) { status="authentication_required" }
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

func (s *Service) adapter(provider providerconfig.Provider)(*openaicompat.Provider,error) {
	var source openaicompat.APIKeySource
	if s.credentials!=nil {
		source=openaicompat.APIKeySourceFunc(func(ctx context.Context)(string,error){
			key,err:=s.credentials.Get(ctx,provider.ID)
			if errors.Is(err,credentials.ErrNotFound) { return "",nil }
			return key,err
		})
	}
	return openaicompat.New(openaicompat.Config{ID:modelgateway.ProviderID(provider.ID),Name:provider.Name,BaseURL:provider.BaseURL,APIKey:source})
}

func (s *Service) persist(providers map[string]providerconfig.Provider) error {
	items:=make([]providerconfig.Provider,0,len(providers))
	for _,provider:=range providers { items=append(items,provider) }
	sort.Slice(items,func(i,j int)bool{return items[i].ID<items[j].ID})
	if err:=s.store.Save(providerconfig.Document{SchemaVersion:1,Providers:items}); err!=nil { return fmt.Errorf("persist providers: %w",err) }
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
