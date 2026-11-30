package providerconfig

import (
	"path/filepath"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	store:=NewStore(filepath.Join(t.TempDir(),"providers.json"))
	want:=Document{SchemaVersion:1,Providers:[]Provider{{ID:"openai",Name:"OpenAI",BaseURL:"https://api.openai.com/v1",Enabled:true}}}
	if err:=store.Save(want); err!=nil { t.Fatal(err) }
	got,err:=store.Load()
	if err!=nil { t.Fatal(err) }
	if len(got.Providers)!=1 || got.Providers[0]!=want.Providers[0] { t.Fatalf("Load() = %#v",got) }
}

func TestStoreRejectsDuplicateIDs(t *testing.T) {
	store:=NewStore(filepath.Join(t.TempDir(),"providers.json"))
	p:=Provider{ID:"provider",Name:"Provider",BaseURL:"https://example.com"}
	if err:=store.Save(Document{Providers:[]Provider{p,p}}); err==nil { t.Fatal("Save() expected duplicate ID error") }
}

func TestValidateRejectsInvalidProvider(t *testing.T) {
	tests:=[]Provider{
		{ID:"../x",Name:"Provider",BaseURL:"https://example.com"},
		{ID:"provider",Name:" ",BaseURL:"https://example.com"},
		{ID:"provider",Name:"Provider",BaseURL:""},
	}
	for _,provider:=range tests { if err:=Validate(provider); err==nil { t.Errorf("Validate(%#v) expected error",provider) } }
}
