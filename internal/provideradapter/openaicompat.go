package provideradapter

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/providers/openaicompat"
)

type OpenAICompatibleFactory struct{}

func (OpenAICompatibleFactory) New(provider providerconfig.Provider, resolve CredentialResolver) (modelgateway.Provider, error) {
	config, ok := provider.EffectiveOpenAICompatible()
	if !ok {
		return nil, errors.New("OpenAI-compatible provider configuration is missing")
	}
	var keySource openaicompat.APIKeySource
	if resolve != nil {
		keySource = openaicompat.APIKeySourceFunc(func(ctx context.Context) (string, error) {
			key, err := resolve(ctx, provider.ID)
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(key), nil
		})
	}
	adapter, err := openaicompat.New(openaicompat.Config{
		ID: modelgateway.ProviderID(provider.ID),
		Name: provider.Name,
		BaseURL: config.BaseURL,
		APIKey: keySource,
	})
	if err != nil {
		return nil, fmt.Errorf("configure OpenAI-compatible adapter: %w", err)
	}
	return adapter, nil
}
