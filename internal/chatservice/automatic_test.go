package chatservice

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/conversationstore"
	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/providerservice"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func TestSendMessageSupportsAutomaticRoutingAndPersistsSelectedModel(t *testing.T) {
	chatRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"chat-model"}]}`))
		case "/v1/chat/completions":
			chatRequests++
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"routed response\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := providerservice.NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		testCredentials{}, nil, usageledger.New(), executionpolicy.Default(),
	)
	if err := provider.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := provider.SaveProvider(providerservice.SaveProviderInput{ID:"auto-provider", Name:"Auto Provider", BaseURL:server.URL+"/v1", Enabled:true}); err != nil { t.Fatal(err) }

	store, err := conversationstore.Open(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	service := New(store, provider)

	preflight, err := service.SendMessageAuto("auto-preflight", "", "", "", "Use automatic routing.", false)
	if err != nil { t.Fatal(err) }
	if preflight.Status != "approval_required" || preflight.SelectedProviderID != "auto-provider" || preflight.SelectedModelID != "chat-model" {
		t.Fatalf("automatic preflight = %#v", preflight)
	}
	if chatRequests != 0 { t.Fatalf("sent %d chat requests before consent", chatRequests) }

	result, err := service.SendMessageAuto("auto-approved", "", preflight.SelectedProviderID, preflight.SelectedModelID, "Use automatic routing.", true)
	if err != nil { t.Fatal(err) }
	if result.Status != "generated" || result.Conversation.ProviderID != "auto-provider" || result.Conversation.ModelID != "chat-model" {
		t.Fatalf("automatic chat result = %#v", result)
	}
	if len(result.Conversation.Messages) != 2 || result.Conversation.Messages[1].Content != "routed response" {
		t.Fatalf("saved automatic conversation = %#v", result.Conversation)
	}
	if chatRequests != 1 { t.Fatalf("chat requests = %d, want 1", chatRequests) }
}


func TestSendMessageAutoWithAttachmentsSelectsDeclaredVisionModel(t *testing.T) {
	chatRequests := 0
	var requestBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[
				{"id":"a-text-only","context_length":32768,"architecture":{"input_modalities":["text"]}},
				{"id":"b-vision","context_length":32768,"architecture":{"input_modalities":["text","image"]}}
			]}`))
		case "/v1/chat/completions":
			chatRequests++
			body, err := io.ReadAll(r.Body)
			if err != nil { t.Errorf("read chat request: %v", err) }
			requestBody = string(body)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"vision response\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := providerservice.NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		testCredentials{}, nil, usageledger.New(), executionpolicy.Default(),
	)
	if err := provider.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil { t.Fatal(err) }
	if _, err := provider.SaveProvider(providerservice.SaveProviderInput{ID:"auto-vision",Name:"Auto Vision",BaseURL:server.URL+"/v1",Enabled:true}); err != nil { t.Fatal(err) }

	store, err := conversationstore.Open(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	service := New(store, provider)
	attachments := []conversationstore.Attachment{{
		Name:"sample.png", MIMEType:"image/png", DataURL:"data:image/png;base64,aGVsbG8=",
	}}
	preflight, err := service.SendMessageAutoWithAttachments("vision-preflight", "", "", "", "Describe this.", attachments, false)
	if err != nil { t.Fatal(err) }
	if preflight.Status != "approval_required" || preflight.SelectedProviderID != "auto-vision" || preflight.SelectedModelID != "b-vision" {
		t.Fatalf("image-aware automatic preflight = %#v", preflight)
	}
	if chatRequests != 0 { t.Fatalf("sent %d image requests before approval", chatRequests) }

	result, err := service.SendMessageAutoWithAttachments("vision-approved", "", preflight.SelectedProviderID, preflight.SelectedModelID, "Describe this.", attachments, true)
	if err != nil { t.Fatal(err) }
	if result.Status != "generated" || result.SelectedModelID != "b-vision" {
		t.Fatalf("image-aware automatic generation = %#v", result)
	}
	if !strings.Contains(requestBody, "\"image_url\"") || !strings.Contains(requestBody, attachments[0].DataURL) {
		t.Fatalf("selected vision model did not receive the image content part: %s", requestBody)
	}
	if len(result.Conversation.Messages) != 2 || len(result.Conversation.Messages[0].Attachments) != 1 {
		t.Fatalf("image attachment was not persisted: %#v", result.Conversation.Messages)
	}
	if chatRequests != 1 { t.Fatalf("chat requests = %d, want 1", chatRequests) }

	// A later text-only turn in the same conversation must still require a
	// vision-capable model because the earlier image remains in its history.
	followup, err := service.SendMessage("vision-followup", result.Conversation.ID, "", "", "What about the background?", true)
	if err != nil { t.Fatal(err) }
	if followup.Status != "generated" || followup.SelectedModelID != "b-vision" {
		t.Fatalf("image-bearing conversation follow-up selected an incompatible model: %#v", followup)
	}
	if !strings.Contains(requestBody, "\"image_url\"") || !strings.Contains(requestBody, attachments[0].DataURL) {
		t.Fatalf("follow-up request omitted the prior image attachment: %s", requestBody)
	}
	if chatRequests != 2 { t.Fatalf("chat requests after follow-up = %d, want 2", chatRequests) }
}
