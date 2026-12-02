package providerservice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/config"
	"github.com/xBukoPie/Agent-Hub/internal/credentials"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

type memoryCredentials map[string]string
func(m memoryCredentials)Get(_ context.Context,id string)(string,error){v,ok:=m[id];if !ok{return "",credentials.ErrNotFound};return v,nil}
func(m memoryCredentials)Delete(_ context.Context,id string)error{delete(m,id);return nil}
func(m memoryCredentials)Set(_ context.Context,id,key string)error{m[id]=key;return nil}

func TestProviderLifecycleAndConnection(t *testing.T){
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path!="/v1/models"{http.NotFound(w,r);return}
		w.Header().Set("Content-Type","application/json")
		_,_=w.Write([]byte(`{"data":[{"id":"model-a"},{"id":"model-b"}]}`))
	}))
	defer server.Close()
	store:=providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json"))
	creds:=memoryCredentials{}
	service:=New(store,creds,nil)
	if err:=service.ServiceStartup(context.Background(),application.ServiceOptions{});err!=nil{t.Fatal(err)}
	_,err:=service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true})
	if err!=nil{t.Fatal(err)}
	if got:=service.TestProviderConnection("test");got.Status!="connected"||got.ModelCount!=2{t.Fatalf("connection = %#v",got)}
	models,err:=service.ListProviderModels("test")
	if err!=nil||len(models)!=2{t.Fatalf("models = %#v, %v",models,err)}
	providers,err:=service.ListProviders()
	if err!=nil||len(providers)!=1||providers[0].HasCredential{t.Fatalf("providers = %#v, %v",providers,err)}
	if err:=service.SetProviderEnabled("test",false);err!=nil{t.Fatal(err)}
	if got:=service.TestProviderConnection("test");got.Status!="disabled"{t.Fatalf("disabled result = %#v",got)}
	if err:=service.DeleteProvider("test");err!=nil{t.Fatal(err)}
	providers,err=service.ListProviders()
	if err!=nil||len(providers)!=0{t.Fatalf("providers after delete = %#v, %v",providers,err)}
}

func TestTestProviderModelReportsAvailableAndUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var request struct {
			Model string `json:"model"`
			MaxTokens int `json:"max_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Model != "model-a" || request.MaxTokens != 8 {
			t.Fatalf("probe request = %#v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"model-a","choices":[{"message":{"content":"OK"}}],"usage":{"prompt_tokens":8,"completion_tokens":1}}`))
	}))
	defer server.Close()

	ledger := usageledger.New()
	service := NewWithUsageLedger(providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")), memoryCredentials{}, nil, ledger, executionpolicy.Default())
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveProvider(SaveProviderInput{ID: "test", Name: "Test", BaseURL: server.URL + "/v1", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	result := service.TestProviderModel("test", "model-a", true)
	if result.Status != "available" || result.Availability != "available" || result.InputTokens != 8 || result.OutputTokens != 1 || result.TestedAt == "" {
		t.Fatalf("model test = %#v", result)
	}
	totals, err := ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 1 || totals.InputTokens != 8 || totals.OutputTokens != 1 {
		t.Fatalf("actual usage was not recorded correctly: %#v", totals)
	}
}

func TestTestProviderModelDoesNotTreatRateLimitAsUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit reached","type":"rate_limit_error","code":"rate_limit"}}`))
	}))
	defer server.Close()

	service := New(providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")), memoryCredentials{}, nil)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveProvider(SaveProviderInput{ID: "test", Name: "Test", BaseURL: server.URL, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	result := service.TestProviderModel("test", "model-a", true)
	if result.Status != "rate_limited" || result.Availability != "unknown" {
		t.Fatalf("model test = %#v; rate limiting must not mark a model unavailable", result)
	}
}

func TestTestProviderModelReportsModelNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"model not found","code":"model_not_found"}}`))
	}))
	defer server.Close()

	service := New(providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")), memoryCredentials{}, nil)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveProvider(SaveProviderInput{ID: "test", Name: "Test", BaseURL: server.URL, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	result := service.TestProviderModel("test", "missing-model", true)
	if result.Status != "unavailable" || result.Availability != "unavailable" {
		t.Fatalf("model test = %#v", result)
	}
}

func TestConnectionReportsAuthenticationFailure(t *testing.T){
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusUnauthorized);_,_=w.Write([]byte(`{"error":{"message":"invalid key"}}`))}))
	defer server.Close()
	service:=New(providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json")),memoryCredentials{},nil)
	if err:=service.ServiceStartup(context.Background(),application.ServiceOptions{});err!=nil{t.Fatal(err)}
	_,err:=service.SaveProvider(SaveProviderInput{ID:"auth",Name:"Auth",BaseURL:server.URL,Enabled:true})
	if err!=nil{t.Fatal(err)}
	if got:=service.TestProviderConnection("auth");got.Status!="authentication_required"{t.Fatalf("connection = %#v",got)}
}

func TestSaveProviderRejectsUnsafeBaseURL(t *testing.T){
	service:=New(providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json")),memoryCredentials{},nil)
	for _,baseURL:=range []string{"file:///tmp","https://user:pass@example.com","https://example.com?key=secret"}{
		if _,err:=service.SaveProvider(SaveProviderInput{ID:"bad",Name:"Bad",BaseURL:baseURL,Enabled:true});err==nil{t.Errorf("SaveProvider(%q) expected error",baseURL)}
	}
}

func TestCloudflareProviderConfigurationLifecycle(t *testing.T) {
	service := New(providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")), memoryCredentials{}, nil)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	saved, err := service.SaveProvider(SaveProviderInput{
		ID: "cloudflare", Name: "Cloudflare Workers AI", Kind: providerconfig.KindCloudflareWorkersAI,
		CloudflareWorkersAI: &providerconfig.CloudflareWorkersAIConfig{AccountID: "0123456789abcdef0123456789abcdef"},
		Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Kind != providerconfig.KindCloudflareWorkersAI || saved.CloudflareWorkersAI == nil {
		t.Fatalf("saved provider = %#v", saved)
	}
	providers, err := service.ListProviders()
	if err != nil || len(providers) != 1 {
		t.Fatalf("providers = %#v, %v", providers, err)
	}
	if providers[0].CloudflareWorkersAI == nil || providers[0].CloudflareWorkersAI.AccountID != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("Cloudflare configuration not returned: %#v", providers[0])
	}
	if providers[0].HasCredential {
		t.Fatal("provider should not report a credential before one is stored")
	}
}


func TestTestProviderModelRequiresConsentBeforeSendingRequest(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		t.Fatalf("provider request must not be sent without consent")
	}))
	defer server.Close()
	ledger := usageledger.New()
	service := NewWithUsageLedger(providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")), memoryCredentials{}, nil, ledger, executionpolicy.Default())
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true}); err != nil { t.Fatal(err) }
	result := service.TestProviderModel("test", "model-a", false)
	if result.Status != "approval_required" { t.Fatalf("result = %#v", result) }
	if requests != 0 { t.Fatalf("sent %d provider requests without consent", requests) }
	totals, err := ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 0 { t.Fatalf("recorded usage before approval: %#v", totals) }
}


func TestTestProviderModelBlocksBeforeProviderRequestWhenBudgetExceeded(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		t.Fatalf("provider request must not be sent after budget block")
	}))
	defer server.Close()
	ledger := usageledger.New()
	policy := executionpolicy.Default()
	policy.MaxTokens = 10 // Test estimate is 16 input + 8 output tokens.
	service := NewWithUsageLedger(providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")), memoryCredentials{}, nil, ledger, policy)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true}); err != nil { t.Fatal(err) }
	result := service.TestProviderModel("test", "model-a", true)
	if result.Status != "blocked" { t.Fatalf("result = %#v", result) }
	if requests != 0 { t.Fatalf("sent %d provider requests after budget block", requests) }
	totals, err := ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 0 { t.Fatalf("recorded usage for a blocked request: %#v", totals) }
}


func TestExecutionPolicyPersistsAndUsageOverviewReadsLocalLedger(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	settingsStore := config.NewStore(settingsPath)
	ledger := usageledger.New()
	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		memoryCredentials{}, nil, ledger, executionpolicy.Default(),
	)
	service.SetSettingsStore(settingsStore)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}

	policy := executionpolicy.Default()
	policy.Mode = executionpolicy.ModeApproval
	policy.BudgetWindow = executionpolicy.WindowDaily
	policy.MaxRequests = 12
	policy.MaxTokens = 5000
	got, err := service.UpdateExecutionPolicy(policy)
	if err != nil {
		t.Fatalf("UpdateExecutionPolicy() error = %v", err)
	}
	if got.Mode != policy.Mode || got.BudgetWindow != policy.BudgetWindow ||
		got.MaxRequests != policy.MaxRequests || got.MaxTokens != policy.MaxTokens {
		t.Fatalf("updated policy = %#v, want %#v", got, policy)
	}

	reloaded, err := config.NewStore(settingsPath).Load()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.ExecutionPolicy.Mode != executionpolicy.ModeApproval ||
		reloaded.ExecutionPolicy.BudgetWindow != executionpolicy.WindowDaily {
		t.Fatalf("persisted policy = %#v", reloaded.ExecutionPolicy)
	}

	now := time.Now().UTC()
	if err := ledger.Append(usageledger.Record{
		ID: "usage-overview-test", OccurredAt: now, ProviderID: "local-test",
		Operation: "manual-check", Source: usageledger.SourceActual,
		Requests: 1, InputTokens: 10, OutputTokens: 5,
	}); err != nil {
		t.Fatal(err)
	}
	overview, err := service.GetUsageOverview("daily")
	if err != nil {
		t.Fatalf("GetUsageOverview() error = %v", err)
	}
	if overview.Window != "daily" || overview.Totals.Requests != 1 ||
		overview.Totals.InputTokens != 10 || len(overview.RecentRecords) != 1 {
		t.Fatalf("usage overview = %#v", overview)
	}
}

func TestUsageWindowBoundsRejectsUnknownWindow(t *testing.T) {
	if _, _, _, err := usageWindowBounds("weekly", time.Now()); err == nil {
		t.Fatal("usageWindowBounds() expected an error for an unsupported window")
	}
}

func TestGenerateChatWithToolsReservesAndRecordsActualUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var request struct {
			Tools []json.RawMessage `json:"tools"`
			ToolChoice string `json:"tool_choice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil { t.Fatal(err) }
		if len(request.Tools) != 1 || request.ToolChoice != "auto" {
			t.Fatalf("tool request = %#v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"model-a","choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call-1","type":"function","function":{"name":"tool_utility_calculator","arguments":"{\"expression\":\"6 * 7\"}"}}]}}],"usage":{"prompt_tokens":17,"completion_tokens":6}}`))
	}))
	defer server.Close()

	ledger := usageledger.New()
	service := NewWithUsageLedger(providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")), memoryCredentials{}, nil, ledger, executionpolicy.Default())
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := service.SaveProvider(SaveProviderInput{ID: "test", Name: "Test", BaseURL: server.URL + "/v1", Enabled: true}); err != nil { t.Fatal(err) }
	result := GenerateChatWithTools(service, context.Background(), "test", "model-a",
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Calculate 6 * 7."}},
		[]modelgateway.ToolDefinition{{Type: "function", Function: modelgateway.ToolFunction{
			Name: "tool_utility_calculator", Description: "Calculate.",
			Parameters: json.RawMessage(`{"type":"object","properties":{"expression":{"type":"string"}},"required":["expression"]}`),
		}}}, true)
	if result.Status != "generated" || len(result.ToolCalls) != 1 || result.InputTokens != 17 || result.OutputTokens != 6 {
		t.Fatalf("tool generation result = %#v", result)
	}
	totals, err := ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 1 || totals.InputTokens != 17 || totals.OutputTokens != 6 {
		t.Fatalf("tool generation usage = %#v", totals)
	}
}

func TestGenerateChatWithToolsDoesNotSendWithoutConsent(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		t.Fatal("tool-enabled provider request must not be sent without consent")
	}))
	defer server.Close()
	ledger := usageledger.New()
	service := NewWithUsageLedger(providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")), memoryCredentials{}, nil, ledger, executionpolicy.Default())
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := service.SaveProvider(SaveProviderInput{ID: "test", Name: "Test", BaseURL: server.URL + "/v1", Enabled: true}); err != nil { t.Fatal(err) }
	result := GenerateChatWithTools(service, context.Background(), "test", "model-a",
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Run a tool."}},
		[]modelgateway.ToolDefinition{{Type: "function", Function: modelgateway.ToolFunction{
			Name: "tool_utility_calculator", Description: "Calculate.",
			Parameters: json.RawMessage(`{"type":"object"}`),
		}}}, false)
	if result.Status != "approval_required" || requests != 0 {
		t.Fatalf("result = %#v; requests = %d", result, requests)
	}
	totals, err := ledger.Snapshot(time.Time{}, time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 0 { t.Fatalf("usage should not be reserved without consent: %#v", totals) }
}
