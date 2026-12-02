package providerservice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func TestUserRequestedToolCallPersistsVerifiedCapability(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"tool-model"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			_, _ = w.Write([]byte(`{"model":"tool-model","choices":[{"message":{"content":"","tool_calls":[{"id":"call-1","type":"function","function":{"name":"tool_calculator","arguments":"{}"}}]}}],"usage":{"prompt_tokens":12,"completion_tokens":4}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store, err := OpenCapabilityEvidenceStore(filepath.Join(t.TempDir(), "model-capabilities.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		memoryCredentials{},
		nil,
		usageledger.New(),
		executionpolicy.Default(),
	)
	service.SetCapabilityEvidenceStore(store)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveProvider(SaveProviderInput{ID: "provider-a", Name: "Provider A", BaseURL: server.URL + "/v1", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	result := GenerateChatWithTools(
		service,
		context.Background(),
		"provider-a",
		"tool-model",
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Calculate 1 + 1."}},
		[]modelgateway.ToolDefinition{{
			Type: "function",
			Function: modelgateway.ToolFunction{Name: "tool_calculator", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		}},
		true,
	)
	if result.Status != "generated" || len(result.ToolCalls) != 1 {
		t.Fatalf("tool generation result = %#v", result)
	}
	models, err := service.ListProviderModels("provider-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %#v", models)
	}
	foundVerified := false
	for _, detail := range models[0].CapabilityDetails {
		if detail.Operation == modelgateway.OperationToolCalling &&
			detail.Source == modelgateway.CapabilitySourceRuntime &&
			detail.Verification == modelgateway.CapabilityVerified {
			foundVerified = true
		}
	}
	if !foundVerified {
		t.Fatalf("successful tool call did not verify capability: %#v", models[0].CapabilityDetails)
	}
	selection := SelectAutomaticToolModel(
		service,
		context.Background(),
		"",
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Calculate 2 + 2."}},
		[]modelgateway.ToolDefinition{{
			Type: "function",
			Function: modelgateway.ToolFunction{Name: "tool_calculator", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		}},
		true,
		"",
		"",
	)
	if selection.Status != "selected" || selection.ProviderID != "provider-a" || selection.ModelID != "tool-model" {
		t.Fatalf("runtime-verified model was not eligible for Auto tool routing: %#v", selection)
	}
}

func TestExplicitProviderToolRejectionPersistsUnsupportedEvidence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"text-only-model"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"unsupported_parameter","message":"This model does not support tool calling"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store, err := OpenCapabilityEvidenceStore(filepath.Join(t.TempDir(), "model-capabilities.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		memoryCredentials{},
		nil,
		usageledger.New(),
		executionpolicy.Default(),
	)
	service.SetCapabilityEvidenceStore(store)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveProvider(SaveProviderInput{ID: "provider-a", Name: "Provider A", BaseURL: server.URL + "/v1", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	result := GenerateChatWithTools(
		service,
		context.Background(),
		"provider-a",
		"text-only-model",
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Use the available tool."}},
		[]modelgateway.ToolDefinition{{
			Type: "function",
			Function: modelgateway.ToolFunction{Name: "tool_calculator", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		}},
		true,
	)
	if result.Status != "error" {
		t.Fatalf("tool generation result = %#v", result)
	}
	models, err := service.ListProviderModels("provider-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %#v", models)
	}
	foundUnsupported := false
	for _, detail := range models[0].CapabilityDetails {
		if detail.Operation == modelgateway.OperationToolCalling &&
			detail.Source == modelgateway.CapabilitySourceRuntime &&
			detail.Verification == modelgateway.CapabilityUnsupported {
			foundUnsupported = true
		}
	}
	if !foundUnsupported {
		t.Fatalf("explicit unsupported response was not recorded: %#v", models[0].CapabilityDetails)
	}
	selection := SelectAutomaticToolModel(
		service,
		context.Background(),
		"",
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Use a tool."}},
		[]modelgateway.ToolDefinition{{
			Type: "function",
			Function: modelgateway.ToolFunction{Name: "tool_calculator", Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		}},
		true,
		"",
		"",
	)
	if selection.Status == "selected" {
		t.Fatalf("runtime-unsupported model remained eligible for Auto tool routing: %#v", selection)
	}
}

func TestGenericProviderErrorsDoNotMarkToolCallingUnsupported(t *testing.T) {
	if isExplicitToolCallingUnsupported(testCapabilityAPIError{status: http.StatusBadRequest, message: "invalid request body"}) {
		t.Fatal("generic bad-request errors must not be treated as capability evidence")
	}
	if isExplicitToolCallingUnsupported(testCapabilityAPIError{status: http.StatusTooManyRequests, message: "tools are not supported"}) {
		t.Fatal("rate limits must not be treated as capability evidence")
	}
	if !isExplicitToolCallingUnsupported(testCapabilityAPIError{status: http.StatusBadRequest, message: "This model does not support tool calling"}) {
		t.Fatal("explicit tool-calling rejection should be recognized")
	}
}

type testCapabilityAPIError struct {
	status int
	message string
}

func (e testCapabilityAPIError) Error() string { return e.message }
func (e testCapabilityAPIError) HTTPStatusCode() int { return e.status }
func (e testCapabilityAPIError) ProviderCode() string { return "" }
func (e testCapabilityAPIError) ProviderMessage() string { return e.message }
func (e testCapabilityAPIError) RetryDelay() string { return "" }
