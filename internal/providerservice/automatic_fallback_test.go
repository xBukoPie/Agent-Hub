package providerservice

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/modelrouter"
	"github.com/xBukoPie/Agent-Hub/internal/provideradapter"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

type fallbackTestFactory struct {
	models []modelgateway.Model
	mu sync.Mutex
	calls map[string]int
	failures map[string]int
	failureStatuses map[string]int
	failureMessages map[string]string
	partialOnError bool
}

func (f *fallbackTestFactory) New(provider providerconfig.Provider, _ provideradapter.CredentialResolver) (modelgateway.Provider, error) {
	return &fallbackTestProvider{id: provider.ID, factory: f}, nil
}

type fallbackTestProvider struct {
	id string
	factory *fallbackTestFactory
}

func (p *fallbackTestProvider) Descriptor() modelgateway.ProviderDescriptor {
	return modelgateway.ProviderDescriptor{ID: modelgateway.ProviderID(p.id), Name: "Local fallback test"}
}

func (p *fallbackTestProvider) ListModels(context.Context) ([]modelgateway.Model, error) {
	models := make([]modelgateway.Model, len(p.factory.models))
	copy(models, p.factory.models)
	return models, nil
}

func (p *fallbackTestProvider) Generate(_ context.Context, request modelgateway.GenerateRequest) (modelgateway.GenerateResponse, error) {
	f := p.factory
	f.mu.Lock()
	f.calls[request.Model.ID]++
	remaining := f.failures[request.Model.ID]
	if remaining > 0 {
		f.failures[request.Model.ID] = remaining - 1
	}
	status := f.failureStatuses[request.Model.ID]
	f.mu.Unlock()
	if remaining > 0 {
		if status == 0 {
			status = 503
		}
		return modelgateway.GenerateResponse{}, fallbackTestAPIError{status: status, message: f.failureMessages[request.Model.ID]}
	}
	return modelgateway.GenerateResponse{
		Model: request.Model,
		Text: "response from " + request.Model.ID,
		Usage: modelgateway.TokenUsage{InputTokens: 10, OutputTokens: 5},
	}, nil
}

func (p *fallbackTestProvider) GenerateStream(ctx context.Context, request modelgateway.GenerateRequest, onChunk func(string)) (modelgateway.GenerateResponse, error) {
	response, err := p.Generate(ctx, request)
	if err != nil {
		if p.factory.partialOnError && onChunk != nil {
			onChunk("partial output")
		}
		return response, err
	}
	if onChunk != nil {
		onChunk(response.Text)
	}
	return response, nil
}

type fallbackTestAPIError struct { status int; message string }

func (e fallbackTestAPIError) Error() string {
	if e.message != "" { return e.message }
	return fmt.Sprintf("test provider returned HTTP %d", e.status)
}
func (e fallbackTestAPIError) HTTPStatusCode() int { return e.status }
func (e fallbackTestAPIError) ProviderCode() string { return "test_error" }
func (e fallbackTestAPIError) ProviderMessage() string { return e.Error() }
func (e fallbackTestAPIError) RetryDelay() string { return "" }

func newFallbackTestService(t *testing.T, modelIDs []string, failures map[string]int, partialOnError bool) (*Service, *fallbackTestFactory) {
	t.Helper()
	models := make([]modelgateway.Model, 0, len(modelIDs))
	for _, id := range modelIDs {
		models = append(models, modelgateway.Model{
			Ref: modelgateway.ModelRef{ProviderID: "local", ID: id},
			Name: id,
			Capabilities: modelgateway.ModelCapabilities{TextInput: true, TextOutput: true},
			CapabilitiesKnown: true,
			Availability: modelgateway.AvailabilityAvailable,
			Pricing: modelgateway.ModelPricing{Status: modelgateway.PricingFree},
			ContextWindow: 8192,
		})
	}
	factory := &fallbackTestFactory{
		models: models,
		calls: make(map[string]int),
		failures: failures,
		failureStatuses: make(map[string]int),
		failureMessages: make(map[string]string),
		partialOnError: partialOnError,
	}
	registry := provideradapter.NewRegistry()
	if err := registry.Register(providerconfig.KindOpenAICompatible, factory); err != nil {
		t.Fatal(err)
	}
	service := NewWithRegistry(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		memoryCredentials{}, nil, registry,
	)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveProvider(SaveProviderInput{
		ID: "local", Name: "Local fallback test",
		Kind: providerconfig.KindOpenAICompatible,
		BaseURL: "http://127.0.0.1:11434/v1", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	return service, factory
}

func TestAutomaticChatFallsBackToNextFreeModelAfterRetryableFailure(t *testing.T) {
	service, factory := newFallbackTestService(t,
		[]string{"a-first", "b-second", "c-third"},
		map[string]int{"a-first": 1}, false,
	)
	result := GenerateAutomaticChatStream(
		service, context.Background(), modelrouter.PreferenceBalance,
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Hello"}},
		false, nil, "", "",
	)
	if result.Status != "generated" || result.ModelID != "b-second" || result.Text != "response from b-second" {
		t.Fatalf("automatic result = %#v", result)
	}
	if !strings.Contains(result.Message, "fallback") {
		t.Fatalf("fallback should be disclosed in the result message: %#v", result)
	}
	if factory.calls["a-first"] != 1 || factory.calls["b-second"] != 1 || factory.calls["c-third"] != 0 {
		t.Fatalf("model attempts = %#v", factory.calls)
	}
}

func TestAutomaticChatDoesNotFallbackAfterStreamingPartialOutput(t *testing.T) {
	service, factory := newFallbackTestService(t,
		[]string{"a-first", "b-second"},
		map[string]int{"a-first": 1}, true,
	)
	var streamed string
	result := GenerateAutomaticChatStream(
		service, context.Background(), modelrouter.PreferenceBalance,
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Hello"}},
		false, func(chunk string) { streamed += chunk }, "", "",
	)
	if result.Status != "error" || result.Text != "partial output" || streamed != "partial output" {
		t.Fatalf("partial failure result = %#v; streamed=%q", result, streamed)
	}
	if factory.calls["a-first"] != 1 || factory.calls["b-second"] != 0 {
		t.Fatalf("fallback must not run after visible partial output: %#v", factory.calls)
	}
}

func TestAutomaticChatDoesNotFallbackForNonRetryableProviderError(t *testing.T) {
	service, factory := newFallbackTestService(t,
		[]string{"a-first", "b-second"},
		map[string]int{"a-first": 1}, false,
	)
	factory.failureStatuses["a-first"] = 400
	result := GenerateAutomaticChatStream(
		service, context.Background(), modelrouter.PreferenceBalance,
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Hello"}},
		false, nil, "", "",
	)
	if result.Status != "error" || result.ModelID != "a-first" {
		t.Fatalf("non-retryable failure should stop on first model: %#v", result)
	}
	if factory.calls["a-first"] != 1 || factory.calls["b-second"] != 0 {
		t.Fatalf("non-retryable failure triggered fallback: %#v", factory.calls)
	}
	if isRetryableAutomaticError(fallbackTestAPIError{status: 400}) {
		t.Fatal("HTTP 400 must not be retryable")
	}
}

func TestAutomaticChatExhaustsAllEligibleFreeModels(t *testing.T) {
	service, factory := newFallbackTestService(t,
		[]string{"a-first", "b-second", "c-third", "d-fourth"},
		map[string]int{"a-first": 1, "b-second": 1, "c-third": 1, "d-fourth": 1},
		false,
	)
	result := GenerateAutomaticChatStream(
		service, context.Background(), modelrouter.PreferenceBalance,
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Hello"}},
		false, nil, "", "",
	)
	if result.Status != "error" {
		t.Fatalf("result = %#v", result)
	}
	if factory.calls["a-first"] != 1 || factory.calls["b-second"] != 1 ||
		factory.calls["c-third"] != 1 || factory.calls["d-fourth"] != 1 {
		t.Fatalf("fallback did not exhaust all eligible models: %#v", factory.calls)
	}
	if !strings.Contains(result.Message, "No eligible models remain available") ||
		!strings.Contains(result.Message, "all 4 eligible free model(s)") {
		t.Fatalf("exhaustion should be clearly reported: %#v", result)
	}
}

func TestAutomaticChatFallsBackOnCloudflareModelPlanRestriction(t *testing.T) {
	service, factory := newFallbackTestService(t,
		[]string{"a-cloudflare-restricted", "b-available"},
		map[string]int{"a-cloudflare-restricted": 1}, false,
	)
	factory.failureStatuses["a-cloudflare-restricted"] = 403
	factory.failureMessages["a-cloudflare-restricted"] = "Model @cf/example is not available on the Workers Free plan. Upgrade to access this model."
	result := GenerateAutomaticChatStream(
		service, context.Background(), modelrouter.PreferenceBalance,
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Hello"}},
		false, nil, "", "",
	)
	if result.Status != "generated" || result.ModelID != "b-available" {
		t.Fatalf("model-plan restriction should fall back: %#v", result)
	}
	if factory.calls["a-cloudflare-restricted"] != 1 || factory.calls["b-available"] != 1 {
		t.Fatalf("unexpected fallback attempts: %#v", factory.calls)
	}
}

func TestAutomaticChatPersistsModelPlanRestrictionAcrossRequests(t *testing.T) {
	service, factory := newFallbackTestService(t,
		[]string{"a-restricted", "b-available"},
		map[string]int{"a-restricted": 1}, false,
	)
	factory.failureStatuses["a-restricted"] = 403
	factory.failureMessages["a-restricted"] = "Model @cf/example is not available on the Workers Free plan. Upgrade to access this model."
	first := GenerateAutomaticChatStream(service, context.Background(), modelrouter.PreferenceBalance,
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "First request"}}, false, nil, "", "")
	if first.Status != "generated" || first.ModelID != "b-available" {
		t.Fatalf("first request = %#v", first)
	}
	models, err := service.ListProviderModels("local")
	if err != nil { t.Fatal(err) }
	if len(models) != 2 || models[0].Availability != modelgateway.AvailabilityUnavailable {
		t.Fatalf("model-specific restriction was not persisted in catalog: %#v", models)
	}
	second := GenerateAutomaticChatStream(service, context.Background(), modelrouter.PreferenceBalance,
		[]modelgateway.Message{{Role: modelgateway.RoleUser, Content: "Second request"}}, false, nil, "", "")
	if second.Status != "generated" || second.ModelID != "b-available" {
		t.Fatalf("second request = %#v", second)
	}
	if factory.calls["a-restricted"] != 1 {
		t.Fatalf("restricted model was retried after persisted unavailability: %#v", factory.calls)
	}
}

func TestAutomaticRetryClassifierDoesNotTreatGenericForbiddenAsModelUnavailable(t *testing.T) {
	if isRetryableAutomaticError(fallbackTestAPIError{status: 403, message: "Invalid API token"}) {
		t.Fatal("generic HTTP 403 must not trigger fallback")
	}
	if !isRetryableAutomaticError(fallbackTestAPIError{status: 403, message: "Model is not available on this plan. Upgrade to access this model."}) {
		t.Fatal("model-specific plan restriction should trigger fallback")
	}
}

func TestAutomaticRetryClassifierRejectsCancellationAndDeadlines(t *testing.T) {
	if isRetryableAutomaticError(context.Canceled) || isRetryableAutomaticError(context.DeadlineExceeded) {
		t.Fatal("cancellation and request deadlines must not be treated as retryable provider failures")
	}
	if !isRetryableAutomaticError(fallbackTestAPIError{status: 503}) ||
		!isRetryableAutomaticError(fallbackTestAPIError{status: 429}) {
		t.Fatal("HTTP 429 and 5xx provider failures should be retryable")
	}
}


func TestAutomaticImageRoutingExcludesTextOnlyModelsAndFallbacksOnlyToVisionModels(t *testing.T) {
	service, factory := newFallbackTestService(t,
		[]string{"a-text-only", "b-vision-first", "c-vision-second"},
		map[string]int{"b-vision-first":1},
		false,
	)
	visionDetail := modelgateway.CapabilityDetail{
		Operation:modelgateway.OperationImageUnderstanding,
		Direction:modelgateway.CapabilityInput,
		Modality:modelgateway.ModalityImage,
		Verification:modelgateway.CapabilityDeclared,
		Source:modelgateway.CapabilitySourceProviderAPI,
	}
	factory.models[1].CapabilityDetails = []modelgateway.CapabilityDetail{visionDetail}
	factory.models[2].CapabilityDetails = []modelgateway.CapabilityDetail{visionDetail}
	messages := []modelgateway.Message{{
		Role:modelgateway.RoleUser,
		Content:"What is in this picture?",
		Attachments:[]modelgateway.ImageAttachment{{Name:"test.png",MIMEType:"image/png",DataURL:"data:image/png;base64,aGVsbG8="}},
	}}
	result := GenerateAutomaticChatStream(service, context.Background(), modelrouter.PreferenceBalance, messages, false, nil, "", "")
	if result.Status != "generated" || result.ModelID != "c-vision-second" {
		t.Fatalf("image-aware fallback result = %#v", result)
	}
	if factory.calls["a-text-only"] != 0 || factory.calls["b-vision-first"] != 1 || factory.calls["c-vision-second"] != 1 {
		t.Fatalf("image routing attempted an incompatible model or skipped compatible fallback: %#v", factory.calls)
	}
}

func TestAutomaticImageRoutingFailsClosedWhenNoVisionModelIsDeclared(t *testing.T) {
	service, factory := newFallbackTestService(t, []string{"text-only"}, nil, false)
	messages := []modelgateway.Message{{
		Role:modelgateway.RoleUser,
		Content:"Describe this image.",
		Attachments:[]modelgateway.ImageAttachment{{Name:"test.png",MIMEType:"image/png",DataURL:"data:image/png;base64,aGVsbG8="}},
	}}
	result := GenerateAutomaticChatStream(service, context.Background(), modelrouter.PreferenceBalance, messages, true, nil, "", "")
	if result.Status != "error" || !strings.Contains(result.Message, "no compatible model") {
		t.Fatalf("expected fail-closed result when no vision model is declared: %#v", result)
	}
	if factory.calls["text-only"] != 0 {
		t.Fatalf("text-only model received an image request: %#v", factory.calls)
	}
}
