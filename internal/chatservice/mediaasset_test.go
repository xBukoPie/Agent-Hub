package chatservice

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/mediaasset"
)

func TestMediaAssetStoreIntegrationPreservesBytesAndReferenceMetadata(t *testing.T) {
	store, err := mediaasset.Open(filepath.Join(t.TempDir(), "media-assets"), 1024)
	if err != nil {
		t.Fatal(err)
	}

	service := &Service{}
	service.SetMediaAssetStore(store)

	original := []byte{0x00, 0x01, 0x7f, 0x80, 0xff}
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
}
