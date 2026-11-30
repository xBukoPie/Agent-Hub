package modelgateway

import (
	"context"
	"fmt"
	"strings"
)

type Router struct {
	registry *Registry
}

func NewRouter(registry *Registry) *Router {
	return &Router{registry: registry}
}

func (r *Router) ListModels(ctx context.Context, providerID ProviderID) ([]Model, error) {
	provider, exists := r.registry.Get(providerID)
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrProviderNotFound, providerID)
	}

	models, err := provider.ListModels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list models for provider %q: %w", providerID, err)
	}
	for _, model := range models {
		if model.Ref.ProviderID != providerID || strings.TrimSpace(model.Ref.ID) == "" {
			return nil, fmt.Errorf("%w: provider %q returned model %q", ErrModelProviderMismatch, providerID, model.Ref.ID)
		}
	}
	return models, nil
}

func (r *Router) Generate(ctx context.Context, request GenerateRequest) (GenerateResponse, error) {
	if err := validateGenerateRequest(request); err != nil {
		return GenerateResponse{}, err
	}

	provider, exists := r.registry.Get(request.Model.ProviderID)
	if !exists {
		return GenerateResponse{}, fmt.Errorf("%w: %s", ErrProviderNotFound, request.Model.ProviderID)
	}

	response, err := provider.Generate(ctx, request)
	if err != nil {
		return GenerateResponse{}, fmt.Errorf("generate with provider %q and model %q: %w", request.Model.ProviderID, request.Model.ID, err)
	}
	if response.Model == (ModelRef{}) {
		response.Model = request.Model
	} else if response.Model != request.Model {
		return GenerateResponse{}, fmt.Errorf("%w: requested %q, received %q", ErrModelProviderMismatch, request.Model.ID, response.Model.ID)
	}
	return response, nil
}

func validateGenerateRequest(request GenerateRequest) error {
	if strings.TrimSpace(string(request.Model.ProviderID)) == "" {
		return fmt.Errorf("%w: model provider ID is required", ErrInvalidRequest)
	}
	if strings.TrimSpace(request.Model.ID) == "" {
		return fmt.Errorf("%w: model ID is required", ErrInvalidRequest)
	}
	if len(request.Messages) == 0 {
		return fmt.Errorf("%w: at least one message is required", ErrInvalidRequest)
	}
	for index, message := range request.Messages {
		switch message.Role {
		case RoleSystem, RoleUser, RoleAssistant, RoleTool:
		default:
			return fmt.Errorf("%w: message %d has unsupported role %q", ErrInvalidRequest, index, message.Role)
		}
		if strings.TrimSpace(message.Content) == "" {
			return fmt.Errorf("%w: message %d has empty content", ErrInvalidRequest, index)
		}
	}
	if request.MaxOutputTokens != nil && *request.MaxOutputTokens <= 0 {
		return fmt.Errorf("%w: max output tokens must be positive", ErrInvalidRequest)
	}
	return nil
}
