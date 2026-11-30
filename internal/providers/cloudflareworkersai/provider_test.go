package cloudflareworkersai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

type rewriteTransport struct {
	target *url.URL
	base http.RoundTripper
}

func (t rewriteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	copy := request.Clone(request.Context())
	target := *request.URL
	target.Scheme = t.target.Scheme
	target.Host = t.target.Host
	copy.URL = &target
	return t.base.RoundTrip(copy)
}

func TestNewRejectsInvalidAccountID(t *testing.T) {
	_, err := New(Config{ID: "cf", Name: "Cloudflare", AccountID: "not-an-account-id"})
	if err == nil {
		t.Fatal("New() expected invalid Account ID error")
	}
}

func TestListModelsUsesCallableNameAndTextGenerationFilter(t *testing.T) {
	const accountID = "0123456789abcdef0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s", r.Method)
		}
		if r.URL.Path != "/client/v4/accounts/"+accountID+"/ai/models/search" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("task") != "Text Generation" || r.URL.Query().Get("per_page") != "100" || r.URL.Query().Get("page") != "1" {
			t.Fatalf("query = %v", r.URL.Query())
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatal("authorization header missing or incorrect")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(\`{
			"success": true,
			"result": [
				{"id":"internal-uuid","name":"@cf/meta/example-chat","description":"A text model","task":{"name":"Text Generation"}},
				{"id":"image-uuid","name":"@cf/example/image-model","description":"An image model","task":{"name":"Text-to-Image"}}
			]
		}\`))
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	client := &http.Client{Transport: rewriteTransport{target: target, base: http.DefaultTransport}}
	provider, err := New(Config{
		ID: "cf", Name: "Cloudflare", AccountID: accountID,
		Token: TokenSourceFunc(func(context.Context) (string, error) { return "test-token", nil }),
		HTTPClient: client,
	})
	if err != nil {
		t.Fatal(err)
	}
	models, err := provider.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %#v", models)
	}
	if models[0].Ref.ID != "@cf/meta/example-chat" || models[0].Name != "@cf/meta/example-chat" {
		t.Fatalf("model ID must use Cloudflare model name, got %#v", models[0])
	}
	if !models[0].CapabilitiesKnown || !models[0].Capabilities.TextInput || !models[0].Capabilities.TextOutput {
		t.Fatalf("text generation capabilities not mapped: %#v", models[0])
	}
}

func TestGenerateUsesCloudflareChatCompletionsEndpoint(t *testing.T) {
	const accountID = "0123456789abcdef0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/client/v4/accounts/"+accountID+"/ai/v1/chat/completions" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatal("authorization header missing or incorrect")
		}
		var body struct {
			Model string \`json:"model"\`
			Messages []struct {
				Role string \`json:"role"\`
				Content string \`json:"content"\`
			} \`json:"messages"\`
			MaxTokens int \`json:"max_tokens"\`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != "@cf/meta/example-chat" || body.MaxTokens != 12 || len(body.Messages) != 1 || body.Messages[0].Content != "Hello" {
			t.Fatalf("request body = %#v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(\`{"model":"@cf/meta/example-chat","choices":[{"message":{"content":"Hello back"}}],"usage":{"prompt_tokens":4,"completion_tokens":3}}\`))
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	client := &http.Client{Transport: rewriteTransport{target: target, base: http.DefaultTransport}}
	provider, err := New(Config{
		ID: "cf", Name: "Cloudflare", AccountID: accountID,
		Token: TokenSourceFunc(func(context.Context) (string, error) { return "test-token", nil }),
		HTTPClient: client,
	})
	if err != nil {
		t.Fatal(err)
	}
	maxTokens := 12
	response, err := provider.Generate(context.Background(), modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: "cf", ID: "@cf/meta/example-chat"},
		Messages: []modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Hello"}},
		MaxOutputTokens: &maxTokens,
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.Text != "Hello back" || response.Usage.InputTokens != 4 || response.Usage.OutputTokens != 3 {
		t.Fatalf("response = %#v", response)
	}
}

func TestCloudflareHTTPErrorImplementsProviderAPIError(t *testing.T) {
	err := decodeHTTPError(http.StatusUnauthorized, http.Header{}, []byte(\`{"errors":[{"code":10000,"message":"Invalid API token"}]}\`))
	var apiErr modelgateway.ProviderAPIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error does not implement ProviderAPIError: %T", err)
	}
	if apiErr.HTTPStatusCode() != http.StatusUnauthorized || apiErr.ProviderCode() != "10000" || !strings.Contains(apiErr.ProviderMessage(), "Invalid API token") {
		t.Fatalf("normalized error = %d / %s", apiErr.HTTPStatusCode(), apiErr.ProviderCode())
	}
}
