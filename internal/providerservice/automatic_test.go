package providerservice

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/modelrouter"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func TestAutomaticChatUsesObservedSpeedAndRequiresConsentForUnknownPricing(t *testing.T) {
	chatRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"model-slow"},{"id":"model-fast"}]}`))
		case "/v1/chat/completions":
			chatRequests++
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"automatic answer\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ledger := usageledger.New()
	now := time.Now().UTC()
	for _, record := range []usageledger.Record{
		{ID:"slow-observation", OccurredAt:now, ProviderID:"test", ModelID:"model-slow", Operation:"chat", Source:usageledger.SourceActual, Requests:1, Outcome:usageledger.OutcomeSuccess, LatencyMillis:3000},
		{ID:"fast-observation", OccurredAt:now, ProviderID:"test", ModelID:"model-fast", Operation:"chat", Source:usageledger.SourceActual, Requests:1, Outcome:usageledger.OutcomeSuccess, LatencyMillis:100},
	} {
		if err := ledger.Append(record); err != nil { t.Fatal(err) }
	}

	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		memoryCredentials{}, nil, ledger, executionpolicy.Default(),
	)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := service.SaveProvider(SaveProviderInput{ID:"test", Name:"Test", BaseURL:server.URL+"/v1", Enabled:true}); err != nil { t.Fatal(err) }

	messages := []modelgateway.Message{{Role:modelgateway.RoleUser, Content:"Choose a model automatically."}}
	approval := GenerateAutomaticChatStream(service, context.Background(), modelrouter.PreferenceSpeed, messages, false, nil, "", "")
	if approval.Status != "approval_required" || approval.ProviderID != "test" || approval.ModelID != "model-fast" {
		t.Fatalf("automatic preflight = %#v; expected consent for the fastest observed unknown-priced model", approval)
	}
	if chatRequests != 0 { t.Fatalf("sent %d chat requests before consent", chatRequests) }

	result := GenerateAutomaticChatStream(service, context.Background(), modelrouter.PreferenceSpeed, messages, true, nil, "", "")
	if result.Status != "generated" || result.ProviderID != "test" || result.ModelID != "model-fast" || result.Text != "automatic answer" {
		t.Fatalf("automatic generation = %#v", result)
	}
	if chatRequests != 1 { t.Fatalf("chat requests = %d, want 1", chatRequests) }
}

func TestAutomaticRoutingRespectsManualExecutionPolicy(t *testing.T) {
	policy := executionpolicy.Default()
	policy.Mode = executionpolicy.ModeManual
	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		memoryCredentials{}, nil, usageledger.New(), policy,
	)
	result := GenerateAutomaticChatStream(service, context.Background(), modelrouter.PreferenceBalance,
		[]modelgateway.Message{{Role:modelgateway.RoleUser, Content:"Hello"}}, true, nil, "", "")
	if result.Status != "error" {
		t.Fatalf("automatic routing should be rejected under manual policy: %#v", result)
	}
}

func TestSelectAutomaticToolModelRequiresExplicitToolMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[
				{"id":"unknown-tools"},
				{"id":"tool-capable","supported_parameters":["tools","tool_choice"],"context_length":32768}
			]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		memoryCredentials{}, nil, usageledger.New(), executionpolicy.Default(),
	)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true}); err != nil { t.Fatal(err) }

	messages := []modelgateway.Message{{Role:modelgateway.RoleUser,Content:"Use an available tool to complete this task."}}
	tools := []modelgateway.ToolDefinition{{
		Type:"function",
		Function:modelgateway.ToolFunction{Name:"read_file",Description:"Read a permitted file",Parameters:[]byte(`{"type":"object"}`)},
	}}
	result := SelectAutomaticToolModel(service, context.Background(), modelrouter.PreferenceBalance, messages, tools, false, "", "")
	if result.Status != "approval_required" || result.ProviderID != "test" || result.ModelID != "tool-capable" {
		t.Fatalf("tool routing selected unsupported/unknown model: %#v", result)
	}
	approved := SelectAutomaticToolModel(service, context.Background(), modelrouter.PreferenceBalance, messages, tools, true, result.ProviderID, result.ModelID)
	if approved.Status != "selected" || approved.ProviderID != result.ProviderID || approved.ModelID != result.ModelID {
		t.Fatalf("pinned approval did not select the exact candidate: %#v", approved)
	}
}
