package provideradapter

import (
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

func TestCloudflareWorkersAIFactoryRequiresTypedConfig(t *testing.T) {
	factory := CloudflareWorkersAIFactory{}
	_, err := factory.New(providerconfig.Provider{
		ID: "cloudflare", Name: "Cloudflare", Kind: providerconfig.KindCloudflareWorkersAI,
	}, nil)
	if err == nil {
		t.Fatal("factory expected missing configuration error")
	}
}

func TestCloudflareWorkersAIFactoryBuildsAdapter(t *testing.T) {
	adapter, err := (CloudflareWorkersAIFactory{}).New(providerconfig.Provider{
		ID: "cloudflare", Name: "Cloudflare", Kind: providerconfig.KindCloudflareWorkersAI,
		CloudflareWorkersAI: &providerconfig.CloudflareWorkersAIConfig{
			AccountID: "0123456789abcdef0123456789abcdef",
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if adapter.Descriptor().ID != "cloudflare" {
		t.Fatalf("descriptor = %#v", adapter.Descriptor())
	}
}
