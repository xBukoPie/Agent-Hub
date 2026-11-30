package provideradapter

import (
	"context"
	"errors"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

type testFactory struct{}

func (testFactory) New(providerconfig.Provider, CredentialResolver) (modelgateway.Provider, error) {
	return testProvider{}, nil
}

type testProvider struct{}

func (testProvider) Descriptor() modelgateway.ProviderDescriptor {
	return modelgateway.ProviderDescriptor{ID:"test",Name:"Test"}
}
func (testProvider) ListModels(context.Context) ([]modelgateway.Model,error) { return nil,nil }
func (testProvider) Generate(context.Context,modelgateway.GenerateRequest)(modelgateway.GenerateResponse,error) {
	return modelgateway.GenerateResponse{},nil
}

func TestRegistryCreatesRegisteredAdapter(t *testing.T) {
	registry:=NewRegistry()
	if err:=registry.Register("test",testFactory{}); err!=nil { t.Fatal(err) }
	adapter,err:=registry.New(providerconfig.Provider{ID:"test",Name:"Test",Kind:"test"},nil)
	if err!=nil { t.Fatal(err) }
	if adapter.Descriptor().ID!="test" { t.Fatalf("adapter descriptor = %#v",adapter.Descriptor()) }
}

func TestRegistryRejectsDuplicateAndUnknownKinds(t *testing.T) {
	registry:=NewRegistry()
	if err:=registry.Register("test",testFactory{}); err!=nil { t.Fatal(err) }
	if err:=registry.Register("test",testFactory{}); !errors.Is(err,ErrAdapterAlreadyRegistered) {
		t.Fatalf("duplicate registration error = %v",err)
	}
	_,err:=registry.New(providerconfig.Provider{ID:"future",Name:"Future",Kind:"future"},nil)
	if !errors.Is(err,ErrUnknownAdapterKind) { t.Fatalf("unknown kind error = %v",err) }
}
