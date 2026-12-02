package openaicompat

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
)

func TestGenerateEncodesSupportedAudioAttachments(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content []struct {
					Type string `json:"type"`
					InputAudio struct {
						Data string `json:"data"`
						Format string `json:"format"`
					} `json:"input_audio"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Messages) != 1 || len(body.Messages[0].Content) != 2 {
			t.Fatalf("message content = %#v", body.Messages)
		}
		wav := body.Messages[0].Content[0]
		mp3 := body.Messages[0].Content[1]
		if wav.Type != "input_audio" || wav.InputAudio.Format != "wav" ||
			wav.InputAudio.Data != base64.StdEncoding.EncodeToString([]byte("wav-bytes")) {
			t.Fatalf("WAV part = %#v", wav)
		}
		if mp3.Type != "input_audio" || mp3.InputAudio.Format != "mp3" ||
			mp3.InputAudio.Data != base64.StdEncoding.EncodeToString([]byte("mp3-bytes")) {
			t.Fatalf("MP3 part = %#v", mp3)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"model-a","choices":[{"message":{"content":"Transcribed"}}]}`))
	}))
	defer server.Close()

	provider := newProvider(t, server.URL, nil)
	response, err := provider.Generate(context.Background(), modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: "test", ID: "model-a"},
		Messages: []modelgateway.Message{{
			Role: modelgateway.RoleUser,
			Content: "Transcribe these files.",
			AudioAttachments: []modelgateway.AudioAttachment{
				{Name: "voice.wav", MIMEType: "audio/wav", Data: []byte("wav-bytes")},
				{Name: "voice.mp3", MIMEType: "audio/mpeg", Data: []byte("mp3-bytes")},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.Text != "Transcribed" {
		t.Fatalf("response = %#v", response)
	}
}

func TestGenerateRejectsUnsupportedAudioFormatBeforeSending(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
	}))
	defer server.Close()

	provider := newProvider(t, server.URL, nil)
	_, err := provider.Generate(context.Background(), modelgateway.GenerateRequest{
		Model: modelgateway.ModelRef{ProviderID: "test", ID: "model-a"},
		Messages: []modelgateway.Message{{
			Role: modelgateway.RoleUser,
			AudioAttachments: []modelgateway.AudioAttachment{{
				Name: "voice.ogg", MIMEType: "audio/ogg", Data: []byte("ogg-bytes"),
			}},
		}},
	})
	if err == nil {
		t.Fatal("unsupported OGG audio was accepted")
	}
	if requests != 0 {
		t.Fatalf("provider received %d requests for an unsupported format", requests)
	}
}
