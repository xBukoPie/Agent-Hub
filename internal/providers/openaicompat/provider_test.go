package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

type staticKey string

func (s staticKey) APIKey(context.Context) (string, error) { return string(s), nil }

type failingKey struct{}

func (failingKey) APIKey(context.Context) (string, error) { return "", errors.New("credential store unavailable") }

func newProvider(t *testing.T, serverURL string, key APIKeySource) *Provider {
	t.Helper()
	provider, err := New(Config{
		ID: "test",
		Name: "Test Provider",
		BaseURL: serverURL,
		APIKey: key,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return provider
}

func TestListModelsMapsProviderScopedModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("path = %q, want /v1/models", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer secret-token" {
			t.Fatalf("authorization header = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-a","object":"model","owned_by":"vendor"},{"id":"model-b"}]}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL+"/v1", staticKey("secret-token"))
	models, err := provider.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels() error = %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("got %d models, want 2", len(models))
	}
	if models[0].Ref != (modelgateway.ModelRef{ProviderID: "test", ID: "model-a"}) {
		t.Fatalf("first model ref = %#v", models[0].Ref)
	}
	if models[0].Availability != modelgateway.AvailabilityUnknown || models[0].Pricing.Status != modelgateway.PricingUnknown {
		t.Fatalf("model should not assume availability or pricing: %#v", models[0])
	}
}

func TestListModelsReadsExplicitToolCapabilityMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[
			{"id":"tools-supported","context_length":32768,"max_output_tokens":4096,"supported_parameters":["tools","tool_choice"]},
			{"id":"tools-unsupported","context_window":8192,"supported_parameters":["temperature","top_p"]},
			{"id":"capability-explicit","capabilities":{"tool_calling":true}},
			{"id":"metadata-unknown"}
		]}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL+"/v1", staticKey("key"))
	models, err := provider.ListModels(context.Background())
	if err != nil { t.Fatal(err) }
	if len(models) != 4 { t.Fatalf("got %d models, want 4", len(models)) }

	if models[0].ContextWindow != 32768 || models[0].MaxOutputTokens != 4096 {
		t.Fatalf("context/output metadata not mapped: %#v", models[0])
	}
	if len(models[0].CapabilityDetails) != 1 || models[0].CapabilityDetails[0].Verification != modelgateway.CapabilityDeclared {
		t.Fatalf("explicit supported_parameters metadata not recorded: %#v", models[0].CapabilityDetails)
	}
	if len(models[1].CapabilityDetails) != 1 || models[1].CapabilityDetails[0].Verification != modelgateway.CapabilityUnsupported {
		t.Fatalf("explicit absence from supported_parameters not recorded as unsupported: %#v", models[1].CapabilityDetails)
	}
	if len(models[2].CapabilityDetails) != 1 || models[2].CapabilityDetails[0].Verification != modelgateway.CapabilityDeclared {
		t.Fatalf("explicit capability flag not recorded: %#v", models[2].CapabilityDetails)
	}
	if len(models[3].CapabilityDetails) != 0 {
		t.Fatalf("missing capability metadata should remain unknown: %#v", models[3].CapabilityDetails)
	}
}

func TestListModelsReadsExplicitInputAndOutputModalities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[
			{"id":"vision-audio","architecture":{"input_modalities":["text","image","audio","video"],"output_modalities":["text","audio"]}},
			{"id":"image-output","architecture":{"input_modalities":["text"],"output_modalities":["text","image"]}},
			{"id":"unknown-modalities"}
		]}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL+"/v1", staticKey("key"))
	models, err := provider.ListModels(context.Background())
	if err != nil { t.Fatal(err) }
	if len(models) != 3 { t.Fatalf("models = %#v", models) }
	want := map[string]bool{
		"image-understanding/input": false,
		"audio-understanding/input": false,
		"video-understanding/input": false,
		"speech-generation/output": false,
	}
	for _, detail := range models[0].CapabilityDetails {
		key := string(detail.Operation)+"/"+string(detail.Direction)
		if _, ok := want[key]; ok && detail.Source == modelgateway.CapabilitySourceProviderAPI && detail.Verification == modelgateway.CapabilityDeclared {
			want[key] = true
		}
	}
	for key, found := range want { if !found { t.Errorf("missing declared modality %s: %#v", key, models[0].CapabilityDetails) } }
	if len(models[1].CapabilityDetails) != 1 || models[1].CapabilityDetails[0].Operation != modelgateway.OperationImageGeneration {
		t.Fatalf("image output declaration = %#v", models[1].CapabilityDetails)
	}
	if len(models[2].CapabilityDetails) != 0 {
		t.Fatalf("missing modality metadata must remain unknown: %#v", models[2].CapabilityDetails)
	}
}

func TestGenerateMapsChatCompletionAndUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chat-1","model":"model-a","choices":[{"index":0,"message":{"role":"assistant","content":"Hello there"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":4,"total_tokens":11}}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL+"/v1/", staticKey("key"))
	response, err := provider.Generate(context.Background(), modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: "test", ID: "model-a"},
		Messages: []modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Hi"}},
	})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if response.Text != "Hello there" || response.Usage.InputTokens != 7 || response.Usage.OutputTokens != 4 {
		t.Fatalf("response = %#v", response)
	}
	if response.Model.ID != "model-a" {
		t.Fatalf("response model = %#v", response.Model)
	}
}


func TestGenerateStreamEmitsIncrementalChunksAndUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil { t.Fatalf("decode request: %v", err) }
		if !body.Stream { t.Fatal("stream flag was not enabled") }
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok { t.Fatal("response writer does not support flushing") }
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Hello \"}}]}\n\n"))
		flusher.Flush()
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"world\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[],\"usage\":{\"prompt_tokens\":9,\"completion_tokens\":3}}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL+"/v1", staticKey("key"))
	var chunks []string
	response, err := provider.GenerateStream(context.Background(), modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID:"test", ID:"model-a"},
		Messages: []modelgateway.Message{{Role:modelgateway.RoleUser, Content:"Hi"}},
	}, func(chunk string) { chunks = append(chunks, chunk) })
	if err != nil { t.Fatalf("GenerateStream() error = %v", err) }
	if strings.Join(chunks, "") != "Hello world" || response.Text != "Hello world" {
		t.Fatalf("chunks = %#v, response = %#v", chunks, response)
	}
	if response.Usage.InputTokens != 9 || response.Usage.OutputTokens != 3 {
		t.Fatalf("usage = %#v", response.Usage)
	}
}

func TestGenerateStreamAcceptsProviderThatReturnsOneShotJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"model-a","choices":[{"message":{"content":"Complete response"}}],"usage":{"prompt_tokens":4,"completion_tokens":2}}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL, nil)
	var chunks []string
	response, err := provider.GenerateStream(context.Background(), modelgateway.GenerateRequest{
		Model:modelgateway.ModelRef{ProviderID:"test",ID:"model-a"},
		Messages:[]modelgateway.Message{{Role:modelgateway.RoleUser,Content:"Hi"}},
	}, func(chunk string) { chunks = append(chunks,chunk) })
	if err != nil { t.Fatalf("GenerateStream() error = %v",err) }
	if response.Text != "Complete response" || len(chunks) != 0 {
		t.Fatalf("one-shot response should not emit stream chunks: chunks = %#v, response = %#v",chunks,response)
	}
}

func TestGenerateSendsOptionalParameters(t *testing.T) {
	temperature := 0.25
	maxTokens := 128
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Temperature *float64 `json:"temperature"`
			MaxTokens *int `json:"max_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body.Temperature == nil || *body.Temperature != temperature || body.MaxTokens == nil || *body.MaxTokens != maxTokens {
			t.Fatalf("optional parameters = %#v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"model-a","choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL, nil)
	_, err := provider.Generate(context.Background(), modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: "test", ID: "model-a"},
		Messages: []modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Hi"}},
		Temperature: &temperature,
		MaxOutputTokens: &maxTokens,
	})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
}

func TestHTTPErrorPreservesStatusAndProviderMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit reached","type":"rate_limit_error","code":"rate_limit"}}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL, nil)
	_, err := provider.ListModels(context.Background())
	var providerErr *HTTPError
	if !errors.As(err, &providerErr) {
		t.Fatalf("error %T = %v, want *HTTPError", err, err)
	}
	if providerErr.StatusCode != http.StatusTooManyRequests || !strings.Contains(providerErr.Message, "rate limit reached") {
		t.Fatalf("provider error = %#v", providerErr)
	}
}

func TestCredentialFailureIsReturned(t *testing.T) {
	provider := newProvider(t, "http://127.0.0.1:1", failingKey{})
	_, err := provider.ListModels(context.Background())
	if err == nil || !strings.Contains(err.Error(), "credential store unavailable") {
		t.Fatalf("ListModels() error = %v", err)
	}
}

func TestNewRejectsInvalidConfiguration(t *testing.T) {
	tests := []Config{
		{ID: "test", Name: "Test", BaseURL: "file:///tmp"},
		{ID: "test", Name: "Test", BaseURL: "http://api.example.com/v1"},
		{ID: "test", Name: "Test", BaseURL: "https://example.com/path?token=secret"},
		{ID: "", Name: "Test", BaseURL: "https://example.com"},
		{ID: "test", Name: "", BaseURL: "https://example.com"},
	}
	for _, config := range tests {
		if _, err := New(config); err == nil {
			t.Errorf("New(%#v) expected error", config)
		}
	}
}

func TestListModelsRejectsMissingModelID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"object":"model"}]}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL, nil)
	if _, err := provider.ListModels(context.Background()); err == nil {
		t.Fatal("ListModels() expected malformed model error")
	}
}

func TestGenerateRejectsEmptyChoices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"model-a","choices":[]}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL, nil)
	_, err := provider.Generate(context.Background(), modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: "test", ID: "model-a"},
		Messages: []modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Hi"}},
	})
	if err == nil {
		t.Fatal("Generate() expected empty choices error")
	}
}

func TestRequestCancellationIsPropagated(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()

	provider := newProvider(t, server.URL, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := provider.ListModels(ctx)
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; err == nil {
		t.Fatal("ListModels() expected cancellation error")
	}
}

func TestGenerateWithToolsSendsFunctionSchemasAndMapsToolCalls(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Tools []struct {
				Type string `json:"type"`
				Function struct {
					Name string `json:"name"`
					Parameters map[string]any `json:"parameters"`
				} `json:"function"`
			} `json:"tools"`
			ToolChoice string `json:"tool_choice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil { t.Fatal(err) }
		if len(request.Tools) != 1 || request.Tools[0].Function.Name != "tool_utility_calculator" ||
			request.ToolChoice != "auto" || request.Tools[0].Type != "function" {
			t.Fatalf("tool request mapping = %#v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"model-a","choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call-1","type":"function","function":{"name":"tool_utility_calculator","arguments":"{\"expression\":\"6 * 7\"}"}}]}}],"usage":{"prompt_tokens":21,"completion_tokens":8}}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL+"/v1", nil)
	response, err := provider.GenerateWithTools(context.Background(), modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: "test", ID: "model-a"},
		Messages: []modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Calculate 6 * 7."}},
		Tools: []modelgateway.ToolDefinition{{
			Type: "function",
			Function: modelgateway.ToolFunction{
				Name: "tool_utility_calculator", Description: "Calculate arithmetic.",
				Parameters: json.RawMessage(`{"type":"object","properties":{"expression":{"type":"string"}},"required":["expression"],"additionalProperties":false}`),
			},
		}},
	})
	if err != nil { t.Fatalf("GenerateWithTools() error = %v", err) }
	if len(response.ToolCalls) != 1 || response.ToolCalls[0].ID != "call-1" ||
		response.ToolCalls[0].Function.Name != "tool_utility_calculator" ||
		response.ToolCalls[0].Function.Arguments != `{"expression":"6 * 7"}` {
		t.Fatalf("tool calls = %#v", response.ToolCalls)
	}
	if response.Usage.InputTokens != 21 || response.Usage.OutputTokens != 8 {
		t.Fatalf("usage = %#v", response.Usage)
	}
}


func TestGenerateMapsImageAttachments(t *testing.T) {
	const imageDataURL = "data:image/png;base64,aGVsbG8="
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		var payload struct {
			Messages []struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
					ImageURL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if len(payload.Messages) != 1 || len(payload.Messages[0].Content) != 2 {
			t.Fatalf("message content = %#v", payload.Messages)
		}
		if payload.Messages[0].Content[0].Type != "text" || payload.Messages[0].Content[0].Text != "Describe this." {
			t.Fatalf("text part = %#v", payload.Messages[0].Content[0])
		}
		imagePart := payload.Messages[0].Content[1]
		if imagePart.Type != "image_url" || imagePart.ImageURL.URL != imageDataURL {
			t.Fatalf("image part = %#v", imagePart)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"vision-model","choices":[{"message":{"content":"A test image."}}]}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL+"/v1", staticKey("key"))
	response, err := provider.Generate(context.Background(), modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID:"test", ID:"vision-model"},
		Messages: []modelgateway.Message{{
			Role:modelgateway.RoleUser,
			Content:"Describe this.",
			Attachments:[]modelgateway.ImageAttachment{{
				Name:"sample.png", MIMEType:"image/png", DataURL:imageDataURL,
			}},
		}},
	})
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if response.Text != "A test image." {
		t.Fatalf("response text = %q", response.Text)
	}
}
