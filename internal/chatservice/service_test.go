package chatservice

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/conversationstore"
	"github.com/xBukoPie/Agent-Hub/internal/credentials"
	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/providerservice"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

type testCredentials struct{}

func (testCredentials) Get(context.Context, string) (string, error) {
	return "", credentials.ErrNotFound
}
func (testCredentials) Delete(context.Context, string) error { return nil }

func TestCancelMessageStopsActiveGeneration(t *testing.T) {
	started := make(chan struct{}, 1)
	releaseHandler := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}

		started <- struct{}{}

		select {
		case <-r.Context().Done():
		case <-releaseHandler:
		}
	}))
	defer server.Close()

	provider := providerservice.NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		testCredentials{}, nil, usageledger.New(), executionpolicy.Default(),
	)
	if err := provider.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.SaveProvider(providerservice.SaveProviderInput{ID: "test", Name: "Test", BaseURL: server.URL + "/v1", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	store, err := conversationstore.Open(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil {
		t.Fatal(err)
	}
	service := New(store, provider)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}

	resultCh := make(chan SendMessageResult, 1)
	errCh := make(chan error, 1)
	go func() {
		result, err := service.SendMessage("cancel-me", "", "test", "model-a", "Please wait.", true)
		resultCh <- result
		errCh <- err
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("provider request did not start")
	}
	if !service.CancelMessage("cancel-me") {
		t.Fatal("active request was not found for cancellation")
	}

	select {
	case result := <-resultCh:
		if result.Status != "cancelled" {
			t.Fatalf("cancelled request status = %q, message = %q", result.Status, result.Message)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled request did not return")
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	if service.CancelMessage("cancel-me") {
		t.Fatal("completed request remained cancellable")
	}
	if summaries, err := service.ListConversations(); err != nil {
		t.Fatal(err)
	} else if len(summaries) != 0 {
		t.Fatalf("cancelled exchange should not be saved, got %d conversations", len(summaries))
	}

	close(releaseHandler)
	_ = store.Close()
}

func TestCancelStreamReturnsPartialTextWithoutSavingExchange(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("response writer does not support flushing")
		}
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"partial answer\"}}]}\n\n"))
		flusher.Flush()
		<-r.Context().Done()
	}))
	defer server.Close()

	provider := providerservice.NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		testCredentials{}, nil, usageledger.New(), executionpolicy.Default(),
	)
	if err := provider.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.SaveProvider(providerservice.SaveProviderInput{ID: "test", Name: "Test", BaseURL: server.URL + "/v1", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	store, err := conversationstore.Open(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil {
		t.Fatal(err)
	}
	chunks := make(chan string, 1)
	service := New(store, provider, func(_ string, data any) {
		payload, ok := data.(map[string]string)
		if ok {
			chunks <- payload["chunk"]
		}
	})

	resultCh := make(chan SendMessageResult, 1)
	errCh := make(chan error, 1)
	go func() {
		result, sendErr := service.SendMessage("partial-cancel", "", "test", "model-a", "Please stream.", true)
		resultCh <- result
		errCh <- sendErr
	}()
	select {
	case chunk := <-chunks:
		if chunk != "partial answer" {
			t.Fatalf("first chunk = %q", chunk)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first response chunk was not received by the chat service")
	}
	if !service.CancelMessage("partial-cancel") {
		t.Fatal("active streaming request could not be cancelled")
	}
	select {
	case result := <-resultCh:
		if result.Status != "cancelled" || result.PartialText != "partial answer" {
			t.Fatalf("cancelled result = %#v", result)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled streaming request did not return")
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	if summaries, err := service.ListConversations(); err != nil {
		t.Fatal(err)
	} else if len(summaries) != 0 {
		t.Fatalf("partial response should not be saved as a completed exchange: %#v", summaries)
	}
	_ = store.Close()
}

func TestSendMessageEmitsProviderStreamEvents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"live \"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"text\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()

	provider := providerservice.NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		testCredentials{}, nil, usageledger.New(), executionpolicy.Default(),
	)
	if err := provider.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.SaveProvider(providerservice.SaveProviderInput{ID: "test", Name: "Test", BaseURL: server.URL + "/v1", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	store, err := conversationstore.Open(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil {
		t.Fatal(err)
	}
	var eventNames []string
	var eventChunks []string
	service := New(store, provider, func(name string, data any) {
		eventNames = append(eventNames, name)
		payload, ok := data.(map[string]string)
		if !ok {
			t.Errorf("event payload type = %T", data)
			return
		}
		if payload["requestId"] != "stream-test" {
			t.Errorf("request ID = %q", payload["requestId"])
		}
		eventChunks = append(eventChunks, payload["chunk"])
	})

	result, err := service.SendMessage("stream-test", "", "test", "model-a", "Stream this.", true)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "generated" {
		t.Fatalf("result = %#v", result)
	}
	if strings.Join(eventChunks, "") != "live text" || len(eventNames) != 2 {
		t.Fatalf("events = %#v, chunks = %#v", eventNames, eventChunks)
	}
	if len(result.Conversation.Messages) != 2 || result.Conversation.Messages[1].Content != "live text" {
		t.Fatalf("saved conversation = %#v", result.Conversation)
	}
	_ = store.Close()
}

func TestSendMessageApprovalAndLocalRestore(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"model-a","choices":[{"message":{"content":"A persisted answer."}}],"usage":{"prompt_tokens":6,"completion_tokens":4}}`))
	}))
	defer server.Close()

	provider := providerservice.NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		testCredentials{}, nil, usageledger.New(), executionpolicy.Default(),
	)
	if err := provider.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.SaveProvider(providerservice.SaveProviderInput{ID: "test", Name: "Test", BaseURL: server.URL + "/v1", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "conversations.db")
	store, err := conversationstore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	service := New(store, provider)
	if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}

	approval, err := service.SendMessage("request-approval", "", "test", "model-a", "Remember this locally.", false)
	if err != nil {
		t.Fatal(err)
	}
	if approval.Status != "approval_required" {
		t.Fatalf("approval result = %#v", approval)
	}

	result, err := service.SendMessage("request-generate", "", "test", "model-a", "Remember this locally.", true)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "generated" || len(result.Conversation.Messages) != 2 {
		t.Fatalf("send result = %#v", result)
	}

	loaded, err := service.GetConversation(result.Conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Messages[0].Content != "Remember this locally." || loaded.Messages[1].Content != "A persisted answer." {
		t.Fatalf("restored conversation = %#v", loaded)
	}
	if err := service.DeleteConversation(result.Conversation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetConversation(result.Conversation.ID); !errors.Is(err, conversationstore.ErrNotFound) {
		t.Fatalf("deleted conversation lookup error = %v", err)
	}
	_ = store.Close()
}


func TestValidateImageAttachments(t *testing.T) {
	valid := []conversationstore.Attachment{{
		Name:"sample.png", MIMEType:"image/png", DataURL:"data:image/png;base64,aGVsbG8=",
	}}
	if err := validateImageAttachments(valid); err != nil { t.Fatalf("valid attachment rejected: %v", err) }
	invalidMIME := []conversationstore.Attachment{{Name:"vector.svg", MIMEType:"image/svg+xml", DataURL:"data:image/svg+xml;base64,PHN2Zz4="}}
	if err := validateImageAttachments(invalidMIME); err == nil { t.Fatal("expected SVG attachment to be rejected") }
	invalidData := []conversationstore.Attachment{{Name:"bad.png", MIMEType:"image/png", DataURL:"data:image/png;base64,not-base64!"}}
	if err := validateImageAttachments(invalidData); err == nil { t.Fatal("expected malformed data URL to be rejected") }
	tooMany := make([]conversationstore.Attachment, 5)
	for i := range tooMany { tooMany[i] = valid[0] }
	if err := validateImageAttachments(tooMany); err == nil { t.Fatal("expected more than four images to be rejected") }
	tooLarge := []conversationstore.Attachment{{Name:"large.png", MIMEType:"image/png", DataURL:"data:image/png;base64," + strings.Repeat("A", 7*1024*1024)}}
	if err := validateImageAttachments(tooLarge); err == nil { t.Fatal("expected oversized image to be rejected") }
}
