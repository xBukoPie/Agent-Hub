package chatservice

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/conversationstore"
	"github.com/xBukoPie/Agent-Hub/internal/credentials"
	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/providerservice"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

type testCredentials struct{}
func (testCredentials) Get(context.Context,string)(string,error) { return "",credentials.ErrNotFound }
func (testCredentials) Delete(context.Context,string) error { return nil }

func TestSendMessageApprovalAndLocalRestore(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" { http.NotFound(w,r); return }
		w.Header().Set("Content-Type","application/json")
		_,_ = w.Write([]byte(`{"model":"model-a","choices":[{"message":{"content":"A persisted answer."}}],"usage":{"prompt_tokens":6,"completion_tokens":4}}`))
	}))
	defer server.Close()

	provider := providerservice.NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(),"providers.json")),
		testCredentials{},nil,usageledger.New(),executionpolicy.Default(),
	)
	if err := provider.ServiceStartup(context.Background(),application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _,err := provider.SaveProvider(providerservice.SaveProviderInput{ID:"test",Name:"Test",BaseURL:server.URL+"/v1",Enabled:true}); err != nil { t.Fatal(err) }

	dbPath := filepath.Join(t.TempDir(),"conversations.db")
	store,err := conversationstore.Open(dbPath)
	if err != nil { t.Fatal(err) }
	service := New(store,provider)
	if err := service.ServiceStartup(context.Background(),application.ServiceOptions{}); err != nil { t.Fatal(err) }

	approval,err := service.SendMessage("","test","model-a","Remember this locally.",false)
	if err != nil { t.Fatal(err) }
	if approval.Status != "approval_required" { t.Fatalf("approval result = %#v",approval) }

	result,err := service.SendMessage("","test","model-a","Remember this locally.",true)
	if err != nil { t.Fatal(err) }
	if result.Status != "generated" || len(result.Conversation.Messages) != 2 { t.Fatalf("send result = %#v",result) }

	loaded,err := service.GetConversation(result.Conversation.ID)
	if err != nil { t.Fatal(err) }
	if loaded.Messages[0].Content != "Remember this locally." || loaded.Messages[1].Content != "A persisted answer." {
		t.Fatalf("restored conversation = %#v",loaded)
	}
	if err := service.DeleteConversation(result.Conversation.ID); err != nil { t.Fatal(err) }
	if _,err := service.GetConversation(result.Conversation.ID); !errors.Is(err,conversationstore.ErrNotFound) {
		t.Fatalf("deleted conversation lookup error = %v",err)
	}
	_ = store.Close()
}
