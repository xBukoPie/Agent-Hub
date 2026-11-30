package modelgateway

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type testProvider struct {
	descriptor ProviderDescriptor
	models     []Model
	response   GenerateResponse
	request    GenerateRequest
}

func (p *testProvider) Descriptor() ProviderDescriptor { return p.descriptor }

func (p *testProvider) ListModels(context.Context) ([]Model, error) {
	return append([]Model(nil), p.models...), nil
}

func (p *testProvider) Generate(_ context.Context, request GenerateRequest) (GenerateResponse, error) {
	p.request = request
	return p.response, nil
}

func newTestProvider(id ProviderID) *testProvider {
	return &testProvider{
		descriptor: ProviderDescriptor{ID: id, Name: string(id) + " provider"},
		models: []Model{{
			Ref: ModelRef{ProviderID: id, ID: "model-1"},
			Name: "Test Model",
			Availability: AvailabilityUnknown,
			Pricing: Pricing{Status: PricingUnknown},
		}},
		response: GenerateResponse{
			Text: "hello from provider",
			Usage: TokenUsage{InputTokens: 2, OutputTokens: 3},
		},
	}
}

func TestRegistryRegisterAndGet(t *testing.T) {
	registry := NewRegistry()
	provider := newTestProvider("test")

	if err := registry.Register(provider); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	got, ok := registry.Get("test")
	if !ok {
		t.Fatal("Get() did not find registered provider")
	}
	if got.Descriptor() != provider.descriptor {
		t.Fatalf("Get() descriptor = %#v, want %#v", got.Descriptor(), provider.descriptor)
	}
}

func TestRegistryRejectsDuplicateProvider(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register(newTestProvider("test")); err != nil {
		t.Fatalf("first Register() error = %v", err)
	}
	if err := registry.Register(newTestProvider("test")); !errors.Is(err, ErrProviderAlreadyRegistered) {
		t.Fatalf("second Register() error = %v, want %v", err, ErrProviderAlreadyRegistered)
	}
}

func TestRegistryRejectsInvalidDescriptor(t *testing.T) {
	registry := NewRegistry()
	provider := newTestProvider("")
	if err := registry.Register(provider); !errors.Is(err, ErrInvalidProvider) {
		t.Fatalf("Register() error = %v, want %v", err, ErrInvalidProvider)
	}
}

func TestRegistryListIsSorted(t *testing.T) {
	registry := NewRegistry()
	for _, id := range []ProviderID{"zeta", "alpha", "middle"} {
		if err := registry.Register(newTestProvider(id)); err != nil {
			t.Fatalf("Register(%q) error = %v", id, err)
		}
	}

	got := registry.List()
	want := []ProviderDescriptor{
		{ID: "alpha", Name: "alpha provider"},
		{ID: "middle", Name: "middle provider"},
		{ID: "zeta", Name: "zeta provider"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List() = %#v, want %#v", got, want)
	}
}

func TestRouterListsModelsForProvider(t *testing.T) {
	registry := NewRegistry()
	provider := newTestProvider("test")
	if err := registry.Register(provider); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	models, err := NewRouter(registry).ListModels(context.Background(), "test")
	if err != nil {
		t.Fatalf("ListModels() error = %v", err)
	}
	if !reflect.DeepEqual(models, provider.models) {
		t.Fatalf("ListModels() = %#v, want %#v", models, provider.models)
	}
}

func TestRouterRejectsModelsBelongingToAnotherProvider(t *testing.T) {
	registry := NewRegistry()
	provider := newTestProvider("test")
	provider.models[0].Ref.ProviderID = "other"
	if err := registry.Register(provider); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	_, err := NewRouter(registry).ListModels(context.Background(), "test")
	if !errors.Is(err, ErrModelProviderMismatch) {
		t.Fatalf("ListModels() error = %v, want %v", err, ErrModelProviderMismatch)
	}
}

func TestRouterRoutesGenerationToSelectedProvider(t *testing.T) {
	registry := NewRegistry()
	provider := newTestProvider("test")
	if err := registry.Register(provider); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	request := GenerateRequest{
		Model: ModelRef{ProviderID: "test", ID: "model-1"},
		Messages: []Message{{Role: RoleUser, Content: "hello"}},
	}
	got, err := NewRouter(registry).Generate(context.Background(), request)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if !reflect.DeepEqual(provider.request, request) {
		t.Fatalf("provider received request %#v, want %#v", provider.request, request)
	}
	if got.Model != request.Model {
		t.Fatalf("response model = %#v, want %#v", got.Model, request.Model)
	}
	if got.Text != "hello from provider" {
		t.Fatalf("response text = %q", got.Text)
	}
}

func TestRouterRejectsUnknownProvider(t *testing.T) {
	_, err := NewRouter(NewRegistry()).Generate(context.Background(), GenerateRequest{
		Model: ModelRef{ProviderID: "missing", ID: "model-1"},
		Messages: []Message{{Role: RoleUser, Content: "hello"}},
	})
	if !errors.Is(err, ErrProviderNotFound) {
		t.Fatalf("Generate() error = %v, want %v", err, ErrProviderNotFound)
	}
}

func TestRouterRejectsInvalidGenerationRequest(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register(newTestProvider("test")); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	tests := []struct {
		name string
		request GenerateRequest
	}{
		{name: "missing provider", request: GenerateRequest{Model: ModelRef{ID: "model-1"}, Messages: []Message{{Role: RoleUser, Content: "hi"}}}},
		{name: "missing model", request: GenerateRequest{Model: ModelRef{ProviderID: "test"}, Messages: []Message{{Role: RoleUser, Content: "hi"}}}},
		{name: "missing messages", request: GenerateRequest{Model: ModelRef{ProviderID: "test", ID: "model-1"}}},
		{name: "empty message", request: GenerateRequest{Model: ModelRef{ProviderID: "test", ID: "model-1"}, Messages: []Message{{Role: RoleUser, Content: "  "}}}},
		{name: "invalid role", request: GenerateRequest{Model: ModelRef{ProviderID: "test", ID: "model-1"}, Messages: []Message{{Role: "operator", Content: "hi"}}}},
	}

	router := NewRouter(registry)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := router.Generate(context.Background(), test.request); !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("Generate() error = %v, want %v", err, ErrInvalidRequest)
			}
		})
	}
}

func TestRouterRejectsProviderResponseForDifferentModel(t *testing.T) {
	registry := NewRegistry()
	provider := newTestProvider("test")
	provider.response.Model = ModelRef{ProviderID: "test", ID: "different-model"}
	if err := registry.Register(provider); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	_, err := NewRouter(registry).Generate(context.Background(), GenerateRequest{
		Model: ModelRef{ProviderID: "test", ID: "model-1"},
		Messages: []Message{{Role: RoleUser, Content: "hello"}},
	})
	if !errors.Is(err, ErrModelProviderMismatch) {
		t.Fatalf("Generate() error = %v, want %v", err, ErrModelProviderMismatch)
	}
}
