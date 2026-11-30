package provideradapter

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/providers/cloudflareworkersai"
)

type CloudflareWorkersAIFactory struct{}

func (CloudflareWorkersAIFactory) New(provider providerconfig.Provider, resolve CredentialResolver) (modelgateway.Provider, error) {
	config := provider.CloudflareWorkersAI
	if config == nil {
		return nil, errors.New("Cloudflare Workers AI configuration is missing")
	}
	var tokenSource cloudflareworkersai.TokenSource
	if resolve != nil {
		tokenSource = cloudflareworkersai.TokenSourceFunc(func(ctx context.Context) (string, error) {
			token, err := resolve(ctx, provider.ID)
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(token), nil
		})
	}
	adapter, err := cloudflareworkersai.New(cloudflareworkersai.Config{
		ID: modelgateway.ProviderID(provider.ID),
		Name: provider.Name,
		AccountID: config.AccountID,
		Token: tokenSource,
	})
	if err != nil {
		return nil, fmt.Errorf("configure Cloudflare Workers AI adapter: %w", err)
	}
	return adapter, nil
}
