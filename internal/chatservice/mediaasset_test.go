package chatservice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/conversationstore"
	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/mediaasset"
	"github.com/xBukoPie/Agent-Hub/internal/providerconfig"
	"github.com/xBukoPie/Agent-Hub/internal/providerservice"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

func TestMediaAssetStoreIntegrationPreservesBytesAndReferenceMetadata(t *testing.T) {
	store, err := mediaasset.Open(filepath.Join(t.TempDir(), "media-assets"), 1024)
	if err != nil {
		t.Fatal(err)
	}

	service := &Service{}
	service.SetMediaAssetStore(store)

	original := []byte{0xff, 0xfb, 0x90, 0x64, 0x00, 0x01, 0x02}
	reference, err := service.ImportMediaAsset("meeting.mp3", "audio/mpeg", "audio", original)
	if err != nil {
		t.Fatal(err)
	}
	if reference.ID == "" || reference.Name != "meeting.mp3" ||
		reference.MIMEType != "audio/mpeg" || reference.Kind != "audio" ||
		reference.SizeBytes != int64(len(original)) || reference.SHA256 == "" ||
		reference.CreatedAt.IsZero() {
		t.Fatalf("media asset reference is incomplete: %#v", reference)
	}

	asset, got, err := service.ReadMediaAsset(reference.ID)
	if err != nil {
		t.Fatal(err)
	}
	if asset.ID != reference.ID || asset.OriginalName != reference.Name ||
		asset.MIMEType != reference.MIMEType || asset.Kind != reference.Kind {
		t.Fatalf("stored asset metadata = %#v, reference = %#v", asset, reference)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("read bytes = %v, want exact original bytes %v", got, original)
	}
}

func TestMediaAssetOperationsFailWhenStoreIsNotInjected(t *testing.T) {
	service := &Service{}
	if _, err := service.ImportMediaAsset("clip.mp4", "video/mp4", "video", []byte("video")); err == nil {
		t.Fatal("expected import to fail without an injected media asset store")
	}
	if _, _, err := service.ReadMediaAsset("0123456789abcdef0123456789abcdef"); err == nil {
		t.Fatal("expected read to fail without an injected media asset store")
	}
	if _, err := service.ListMediaAssets(); err == nil {
		t.Fatal("expected list to fail without an injected media asset store")
	}
}

func TestAudioAttachmentCountIsLimitedByBackend(t *testing.T) {
	service := &Service{}
	references := make([]conversationstore.MediaAssetReference, 5)
	for index := range references {
		references[index].ID = "0123456789abcdef0123456789abcdef"
	}
	if _, err := service.toGatewayAudioAttachments(references); err == nil {
		t.Fatal("expected backend to reject more than four audio attachments")
	}
}

func TestGetMediaAssetContentReturnsOriginalBytesForPlayback(t *testing.T) {
	store, err := mediaasset.Open(filepath.Join(t.TempDir(), "media-assets"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{}
	service.SetMediaAssetStore(store)
	original := []byte{0xff, 0xfb, 0x90, 0x64, 0x10, 0x20}
	reference, err := service.ImportMediaAsset("voice.mp3", "audio/mpeg", "audio", original)
	if err != nil {
		t.Fatal(err)
	}
	content, err := service.GetMediaAssetContent(reference.ID)
	if err != nil {
		t.Fatal(err)
	}
	if content.Asset.ID != reference.ID || content.Asset.OriginalName != reference.Name {
		t.Fatalf("playback asset metadata = %#v", content.Asset)
	}
	if !bytes.Equal(content.Data, original) {
		t.Fatalf("playback bytes = %v, want original %v", content.Data, original)
	}
}

func TestDeleteMediaAssetRemovesLocalAsset(t *testing.T) {
	store, err := mediaasset.Open(filepath.Join(t.TempDir(), "media-assets"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{}
	service.SetMediaAssetStore(store)
	reference, err := service.ImportMediaAsset("voice.mp3", "audio/mpeg", "audio", []byte{0xff, 0xfb, 0x90, 0x64})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteMediaAsset(reference.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.ReadMediaAsset(reference.ID); err == nil {
		t.Fatal("expected deleted media asset to be unavailable")
	}
}

func TestDeleteMediaAssetRejectsAssetsReferencedBySavedConversation(t *testing.T) {
	root := t.TempDir()
	assetStore, err := mediaasset.Open(filepath.Join(root, "media-assets"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	conversationDB, err := conversationstore.Open(filepath.Join(root, "conversations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conversationDB.Close()
	service := New(conversationDB, nil)
	service.SetMediaAssetStore(assetStore)
	reference, err := service.ImportMediaAsset("voice.mp3", "audio/mpeg", "audio", []byte{0xff, 0xfb, 0x90, 0x64})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conversationDB.SaveExchangeWithMediaAssets("", "provider", "model", "Summarize this audio", "Summary", nil, []conversationstore.MediaAssetReference{reference}, 0, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteMediaAsset(reference.ID); err == nil {
		t.Fatal("expected deletion of a conversation-referenced asset to be rejected")
	}
	if _, _, err := service.ReadMediaAsset(reference.ID); err != nil {
		t.Fatalf("referenced media asset was deleted: %v", err)
	}
}


func TestSendMessageWithMediaAssetsTransportsAudioAndPersistsOnlyReference(t *testing.T) {
	original := []byte{0xff, 0xfb, 0x90, 0x64, 0x10, 0x20, 0x30}
	requestError := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"audio-model","architecture":{"input_modalities":["text","audio"]}}]}`))
		case "/v1/chat/completions":
			var payload struct {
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
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				requestError <- "decode request: " + err.Error()
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if len(payload.Messages) != 1 || len(payload.Messages[0].Content) != 2 {
				requestError <- "unexpected message content structure"
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			audio := payload.Messages[0].Content[1]
			decoded, err := base64.StdEncoding.DecodeString(audio.InputAudio.Data)
			if err != nil || audio.Type != "input_audio" || audio.InputAudio.Format != "mp3" || !bytes.Equal(decoded, original) {
				requestError <- "audio payload did not preserve original MP3 bytes"
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"model":"audio-model","choices":[{"message":{"content":"The recording contains a meeting."}}],"usage":{"prompt_tokens":12,"completion_tokens":7}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	providerService := providerservice.NewWithUsageLedger(
		providerconfig.NewStore(filepath.Join(t.TempDir(), "providers.json")),
		testCredentials{}, nil, usageledger.New(), executionpolicy.Default(),
	)
	if err := providerService.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := providerService.SaveProvider(providerservice.SaveProviderInput{
		ID: "audio-provider", Name: "Audio Provider", BaseURL: server.URL + "/v1", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	conversationDB, err := conversationstore.Open(filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conversationDB.Close()
	assetStore, err := mediaasset.Open(filepath.Join(t.TempDir(), "media-assets"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	service := New(conversationDB, providerService)
	service.SetMediaAssetStore(assetStore)

	reference, err := service.ImportMediaAsset("meeting.mp3", "audio/mpeg", "audio", original)
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.SendMessageWithMediaAssets(
		"audio-request", "", "audio-provider", "audio-model",
		"Summarize this recording.", []conversationstore.MediaAssetReference{reference}, true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "generated" || result.Conversation.ID == "" {
		t.Fatalf("send result = %#v", result)
	}
	if len(result.Conversation.Messages) != 2 || len(result.Conversation.Messages[0].MediaAssets) != 1 {
		t.Fatalf("persisted conversation messages = %#v", result.Conversation.Messages)
	}
	if result.Conversation.Messages[0].MediaAssets[0].ID != reference.ID {
		t.Fatalf("persisted media reference = %#v, want %#v", result.Conversation.Messages[0].MediaAssets[0], reference)
	}
	if len(result.Conversation.Messages[1].MediaAssets) != 0 {
		t.Fatalf("assistant message unexpectedly contains media bytes or references: %#v", result.Conversation.Messages[1].MediaAssets)
	}
	select {
	case message := <-requestError:
		t.Fatal(message)
	default:
	}
}


func TestListMediaAssetsReturnsReusableWorkspaceMetadata(t *testing.T) {
	store, err := mediaasset.Open(filepath.Join(t.TempDir(), "media-assets"), 1024)
	if err != nil { t.Fatal(err) }
	service := &Service{}
	service.SetMediaAssetStore(store)
	wav := []byte{
		'R', 'I', 'F', 'F', 36, 0, 0, 0, 'W', 'A', 'V', 'E',
		'f', 'm', 't', ' ', 16, 0, 0, 0, 1, 0, 1, 0,
		0x40, 0x1f, 0, 0, 0x80, 0x3e, 0, 0, 2, 0, 16, 0,
		'd', 'a', 't', 'a', 0, 0, 0, 0,
	}
	audio, err := service.ImportMediaAsset("voice.wav", "audio/wav", "audio", wav)
	if err != nil { t.Fatal(err) }
	video, err := service.ImportMediaAsset("clip.mp4", "video/mp4", "video", []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'})
	if err != nil { t.Fatal(err) }
	listed, err := service.ListMediaAssets()
	if err != nil { t.Fatal(err) }
	if len(listed) != 2 { t.Fatalf("listed %d assets, want 2", len(listed)) }
	found := map[string]conversationstore.MediaAssetReference{}
	for _, asset := range listed { found[asset.ID] = asset }
	if found[audio.ID].Kind != "audio" || found[video.ID].Kind != "video" {
		t.Fatalf("workspace library metadata = %#v", listed)
	}
}


func TestImportMediaAssetRejectsVideoMIMEWithInvalidContainer(t *testing.T) {
	store, err := mediaasset.Open(filepath.Join(t.TempDir(), "media-assets"), 1024)
	if err != nil { t.Fatal(err) }
	service := &Service{}
	service.SetMediaAssetStore(store)
	if _, err := service.ImportMediaAsset("fake.mp4", "video/mp4", "video", []byte("not a video")); err == nil {
		t.Fatal("expected invalid MP4 container to be rejected")
	}
}
