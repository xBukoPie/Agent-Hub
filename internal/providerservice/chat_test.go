package providerservice

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)


func TestGenerateChatStreamForwardsProviderChunks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" { http.NotFound(w,r); return }
		w.Header().Set("Content-Type","text/event-stream")
		_,_ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"first \"}}]}\n\n"))
		_,_ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"second\"}}]}\n\n"))
		_,_ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()

	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json")),
		memoryCredentials{},nil,usageledger.New(),executionpolicy.Default(),
	)
	if err := service.ServiceStartup(context.Background(),application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _,err := service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true}); err != nil { t.Fatal(err) }

	var chunks []string
	result := GenerateChatStream(service, context.Background(),"test","model-a",[]modelgateway.Message{{Role:modelgateway.RoleUser,Content:"Hi"}},true,func(chunk string) {
		chunks = append(chunks,chunk)
	})
	if result.Status != "generated" || result.Text != "first second" {
		t.Fatalf("result = %#v",result)
	}
	if strings.Join(chunks,"") != result.Text || len(chunks) != 2 {
		t.Fatalf("chunks = %#v, result = %#v",chunks,result)
	}
}


func TestGenerateChatFallsBackWhenStreamingIsExplicitlyUnsupported(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests == 1 {
			w.Header().Set("Content-Type","application/json")
			w.WriteHeader(http.StatusBadRequest)
			_,_ = w.Write([]byte(`{"error":{"message":"streaming is not supported"}}`))
			return
		}
		w.Header().Set("Content-Type","application/json")
		_,_ = w.Write([]byte(`{"model":"model-a","choices":[{"message":{"content":"ordinary response"}}]}`))
	}))
	defer server.Close()

	ledger := usageledger.New()
	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json")),
		memoryCredentials{},nil,ledger,executionpolicy.Default(),
	)
	if err := service.ServiceStartup(context.Background(),application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _,err := service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true}); err != nil { t.Fatal(err) }

	var chunks []string
	result := GenerateChatStream(service, context.Background(),"test","model-a",[]modelgateway.Message{{Role:modelgateway.RoleUser,Content:"Hi"}},true,func(chunk string) {
		chunks = append(chunks,chunk)
	})
	if result.Status != "generated" || result.Text != "ordinary response" {
		t.Fatalf("result = %#v",result)
	}
	if requests != 2 || len(chunks) != 0 {
		t.Fatalf("non-streaming fallback should not emit live chunks: requests = %d, chunks = %#v",requests,chunks)
	}
	totals,err := ledger.Snapshot(time.Time{},time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 2 {
		t.Fatalf("ledger should count the rejected stream request and ordinary fallback: %#v",totals)
	}
}


func TestGenerateChatFallbackCannotExceedRequestBudget(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		requests++
		w.Header().Set("Content-Type","application/json")
		w.WriteHeader(http.StatusBadRequest)
		_,_ = w.Write([]byte(`{"error":{"message":"streaming is not supported"}}`))
	}))
	defer server.Close()

	policy := executionpolicy.Default()
	policy.MaxRequests = 1
	ledger := usageledger.New()
	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json")),
		memoryCredentials{},nil,ledger,policy,
	)
	if err := service.ServiceStartup(context.Background(),application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _,err := service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true}); err != nil { t.Fatal(err) }

	result := GenerateChatStream(service,context.Background(),"test","model-a",[]modelgateway.Message{{Role:modelgateway.RoleUser,Content:"Hi"}},true,nil)
	if result.Status != "blocked" {
		t.Fatalf("fallback should be blocked by the request ceiling: %#v",result)
	}
	if requests != 1 {
		t.Fatalf("provider received %d requests; fallback must not run after the ceiling is reached",requests)
	}
	totals,err := ledger.Snapshot(time.Time{},time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 1 {
		t.Fatalf("ledger requests = %d, want 1",totals.Requests)
	}
}

func TestGenerateChatRequiresApprovalBeforeSendingUnknownCostRequest(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/v1/chat/completions" { t.Fatalf("unexpected path: %s", r.URL.Path) }
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"model-a","choices":[{"message":{"content":"Hello from the model."}}],"usage":{"prompt_tokens":12,"completion_tokens":5}}`))
	}))
	defer server.Close()

	ledger := usageledger.New()
	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		memoryCredentials{}, nil, ledger, executionpolicy.Default(),
	)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true}); err != nil { t.Fatal(err) }

	messages := []modelgateway.Message{{Role:modelgateway.RoleUser,Content:"Hello"}}
	approval := service.GenerateChat(context.Background(),"test","model-a",messages,false)
	if approval.Status != "approval_required" { t.Fatalf("approval result = %#v", approval) }
	if requests != 0 { t.Fatalf("provider received %d requests before approval", requests) }
	totals, err := ledger.Snapshot(time.Time{},time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 0 { t.Fatalf("unapproved request was recorded as executed: %#v", totals) }

	result := service.GenerateChat(context.Background(),"test","model-a",messages,true)
	if result.Status != "generated" || result.Text != "Hello from the model." || result.InputTokens != 12 || result.OutputTokens != 5 {
		t.Fatalf("generation result = %#v", result)
	}
	if requests != 1 { t.Fatalf("provider received %d requests, want 1", requests) }
	totals, err = ledger.Snapshot(time.Time{},time.Time{})
	if err != nil { t.Fatal(err) }
	if totals.Requests != 1 || totals.InputTokens != 12 || totals.OutputTokens != 5 {
		t.Fatalf("usage ledger did not replace the estimate with actual usage: %#v", totals)
	}
}

func TestGenerateChatBudgetBlockNeverCallsProvider(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		t.Fatalf("provider should not be called after a budget block")
	}))
	defer server.Close()

	policy := executionpolicy.Default()
	policy.MaxTokens = 1
	ledger := usageledger.New()
	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		memoryCredentials{}, nil, ledger, policy,
	)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true}); err != nil { t.Fatal(err) }
	result := service.GenerateChat(context.Background(),"test","model-a",[]modelgateway.Message{{Role:modelgateway.RoleUser,Content:"Hello"}},true)
	if result.Status != "blocked" { t.Fatalf("result = %#v", result) }
	if requests != 0 { t.Fatalf("provider received %d requests after a budget block", requests) }
}

func TestPrivateNetworkProviderIsTreatedAsExternal(t *testing.T) {
	provider := providerconfig.Provider{
		ID: "lan", Name: "LAN model server", Kind: providerconfig.KindOpenAICompatible,
		OpenAICompatible: &providerconfig.OpenAICompatibleConfig{BaseURL: "http://192.168.1.50:1234/v1"},
	}
	if !providerUsesExternalService(provider) {
		t.Fatal("a private-network provider still sends data to another device and must be treated as external")
	}
	local := providerconfig.Provider{
		ID: "loopback", Name: "Local model", Kind: providerconfig.KindOpenAICompatible,
		OpenAICompatible: &providerconfig.OpenAICompatibleConfig{BaseURL: "http://127.0.0.1:1234/v1"},
	}
	if providerUsesExternalService(local) {
		t.Fatal("loopback provider should be treated as local to this device")
	}
}
