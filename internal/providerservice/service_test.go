package providerservice

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/credentials"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
)

type memoryCredentials map[string]string
func(m memoryCredentials)Get(_ context.Context,id string)(string,error){v,ok:=m[id];if !ok{return "",credentials.ErrNotFound};return v,nil}
func(m memoryCredentials)Delete(_ context.Context,id string)error{delete(m,id);return nil}
func(m memoryCredentials)Set(_ context.Context,id,key string)error{m[id]=key;return nil}

func TestProviderLifecycleAndConnection(t *testing.T){
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path!="/v1/models"{http.NotFound(w,r);return}
		w.Header().Set("Content-Type","application/json")
		_,_=w.Write([]byte(`{"data":[{"id":"model-a"},{"id":"model-b"}]}`))
	}))
	defer server.Close()
	store:=providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json"))
	creds:=memoryCredentials{}
	service:=New(store,creds,nil)
	if err:=service.ServiceStartup(context.Background(),application.ServiceOptions{});err!=nil{t.Fatal(err)}
	_,err:=service.SaveProvider(SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true})
	if err!=nil{t.Fatal(err)}
	if got:=service.TestProviderConnection("test");got.Status!="connected"||got.ModelCount!=2{t.Fatalf("connection = %#v",got)}
	models,err:=service.ListProviderModels("test")
	if err!=nil||len(models)!=2{t.Fatalf("models = %#v, %v",models,err)}
	providers,err:=service.ListProviders()
	if err!=nil||len(providers)!=1||providers[0].HasCredential{t.Fatalf("providers = %#v, %v",providers,err)}
	if err:=service.SetProviderEnabled("test",false);err!=nil{t.Fatal(err)}
	if got:=service.TestProviderConnection("test");got.Status!="disabled"{t.Fatalf("disabled result = %#v",got)}
	if err:=service.DeleteProvider("test");err!=nil{t.Fatal(err)}
	providers,err=service.ListProviders()
	if err!=nil||len(providers)!=0{t.Fatalf("providers after delete = %#v, %v",providers,err)}
}

func TestConnectionReportsAuthenticationFailure(t *testing.T){
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusUnauthorized);_,_=w.Write([]byte(`{"error":{"message":"invalid key"}}`))}))
	defer server.Close()
	service:=New(providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json")),memoryCredentials{},nil)
	if err:=service.ServiceStartup(context.Background(),application.ServiceOptions{});err!=nil{t.Fatal(err)}
	_,err:=service.SaveProvider(SaveProviderInput{ID:"auth",Name:"Auth",BaseURL:server.URL,Enabled:true})
	if err!=nil{t.Fatal(err)}
	if got:=service.TestProviderConnection("auth");got.Status!="authentication_required"{t.Fatalf("connection = %#v",got)}
}

func TestSaveProviderRejectsUnsafeBaseURL(t *testing.T){
	service:=New(providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json")),memoryCredentials{},nil)
	for _,baseURL:=range []string{"file:///tmp","https://user:pass@example.com","https://example.com?key=secret"}{
		if _,err:=service.SaveProvider(SaveProviderInput{ID:"bad",Name:"Bad",BaseURL:baseURL,Enabled:true});err==nil{t.Errorf("SaveProvider(%q) expected error",baseURL)}
	}
}
