package providerconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	store:=NewStore(filepath.Join(t.TempDir(),"providers.json"))
	want:=Document{SchemaVersion:2,Providers:[]Provider{{ID:"openai",Name:"OpenAI",Kind:KindOpenAICompatible,OpenAICompatible:&OpenAICompatibleConfig{BaseURL:"https://api.openai.com/v1"},BaseURL:"https://api.openai.com/v1",Enabled:true}}}
	if err:=store.Save(want); err!=nil { t.Fatal(err) }
	got,err:=store.Load()
	if err!=nil { t.Fatal(err) }
	if got.SchemaVersion != 2 || len(got.Providers)!=1 || got.Providers[0].EffectiveKind()!=KindOpenAICompatible {
		t.Fatalf("Load() = %#v",got)
	}
	config,ok:=got.Providers[0].EffectiveOpenAICompatible()
	if !ok || config.BaseURL!="https://api.openai.com/v1" { t.Fatalf("typed config = %#v, %v",config,ok) }
}

func TestStoreMigratesSchemaOneProvider(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"providers.json")
	legacy:=`{"schemaVersion":1,"providers":[{"id":"legacy","name":"Legacy","baseUrl":"https://example.com/v1","enabled":true}]}`
	if err:=os.WriteFile(path,[]byte(legacy),0o600); err!=nil { t.Fatal(err) }
	doc,err:=NewStore(path).Load()
	if err!=nil { t.Fatal(err) }
	if doc.SchemaVersion!=2 || len(doc.Providers)!=1 { t.Fatalf("document = %#v",doc) }
	provider:=doc.Providers[0]
	if provider.Kind!=KindOpenAICompatible || provider.OpenAICompatible==nil || provider.OpenAICompatible.BaseURL!="https://example.com/v1" {
		t.Fatalf("migrated provider = %#v",provider)
	}
}

func TestStoreRetainsUnknownAdapterKind(t *testing.T) {
	store:=NewStore(filepath.Join(t.TempDir(),"providers.json"))
	provider:=Provider{ID:"future",Name:"Future Provider",Kind:"future-native",Enabled:true}
	if err:=store.Save(Document{SchemaVersion:2,Providers:[]Provider{provider}}); err!=nil { t.Fatal(err) }
	doc,err:=store.Load()
	if err!=nil { t.Fatal(err) }
	if len(doc.Providers)!=1 || doc.Providers[0].Kind!="future-native" { t.Fatalf("providers = %#v",doc.Providers) }
}

func TestStoreRejectsDuplicateIDs(t *testing.T) {
	store:=NewStore(filepath.Join(t.TempDir(),"providers.json"))
	p:=Provider{ID:"provider",Name:"Provider",Kind:KindOpenAICompatible,OpenAICompatible:&OpenAICompatibleConfig{BaseURL:"https://example.com"}}
	if err:=store.Save(Document{SchemaVersion:2,Providers:[]Provider{p,p}}); err==nil { t.Fatal("Save() expected duplicate ID error") }
}

func TestValidateRejectsInvalidProvider(t *testing.T) {
	tests:=[]Provider{
		{ID:"../x",Name:"Provider",Kind:KindOpenAICompatible,OpenAICompatible:&OpenAICompatibleConfig{BaseURL:"https://example.com"}},
		{ID:"provider",Name:" ",Kind:KindOpenAICompatible,OpenAICompatible:&OpenAICompatibleConfig{BaseURL:"https://example.com"}},
		{ID:"provider",Name:"Provider",Kind:KindOpenAICompatible},
	}
	for _,provider:=range tests { if err:=Validate(provider); err==nil { t.Errorf("Validate(%#v) expected error",provider) } }
}

func TestCloudflareWorkersAIConfigurationValidation(t *testing.T) {
	valid := Provider{
		ID: "cloudflare", Name: "Cloudflare", Kind: KindCloudflareWorkersAI,
		CloudflareWorkersAI: &CloudflareWorkersAIConfig{AccountID: "0123456789abcdef0123456789abcdef"},
		Enabled: true,
	}
	if err := Validate(valid); err != nil {
		t.Fatalf("valid Cloudflare configuration rejected: %v", err)
	}
	invalid := valid
	invalid.CloudflareWorkersAI = &CloudflareWorkersAIConfig{AccountID: "not-an-account-id"}
	if err := Validate(invalid); err == nil {
		t.Fatal("invalid Cloudflare Account ID accepted")
	}
}
