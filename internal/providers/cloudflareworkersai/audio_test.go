package cloudflareworkersai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

func TestGenerateRejectsAudioAttachmentsBeforeSending(t *testing.T) {
	const accountID = "0123456789abcdef0123456789abcdef"
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
	}))
	defer server.Close()

	target, _ := url.Parse(server.URL)
	client := &http.Client{Transport: rewriteTransport{target: target, base: http.DefaultTransport}}
	provider, err := New(Config{
		ID: "cf", Name: "Cloudflare", AccountID: accountID,
		Token: TokenSourceFunc(func(context.Context) (string, error) { return "test-token", nil }),
		HTTPClient: client,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = provider.Generate(context.Background(), modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: "cf", ID: "@cf/meta/example-chat"},
		Messages: []modelgateway.Message{{
			Role: modelgateway.RoleUser,
			AudioAttachments: []modelgateway.AudioAttachment{{
				Name: "voice.wav", MIMEType: "audio/wav", Data: []byte("wav-bytes"),
			}},
		}},
	})
	if err == nil {
		t.Fatal("Cloudflare text adapter accepted audio")
	}
	if requests != 0 {
		t.Fatalf("Cloudflare received %d requests for unsupported audio", requests)
	}
}
