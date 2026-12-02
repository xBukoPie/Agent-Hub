package mediaasset

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStoreRoundTripsOriginalBytesAndMetadata(t *testing.T) {
	root := t.TempDir()
	store, err := Open(root, 1024)
	if err != nil {
		t.Fatal(err)
	}

	original := []byte{0x00, 0x01, 0x02, 0x7f, 0x80, 0xff}
	asset, err := store.Import("recording.wav", "audio/wav", "audio", original)
	if err != nil {
		t.Fatal(err)
	}
	if asset.ID == "" || asset.OriginalName != "recording.wav" || asset.MIMEType != "audio/wav" || asset.Kind != "audio" {
		t.Fatalf("asset metadata = %#v", asset)
	}
	if asset.SizeBytes != int64(len(original)) || asset.SHA256 == "" || asset.CreatedAt.IsZero() {
		t.Fatalf("asset metadata is incomplete: %#v", asset)
	}

	gotAsset, gotBytes, err := store.Read(asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotAsset != asset {
		t.Fatalf("read metadata = %#v, want %#v", gotAsset, asset)
	}
	if !bytes.Equal(gotBytes, original) {
		t.Fatalf("read bytes = %v, want %v", gotBytes, original)
	}
}

func TestStoreAllowsDuplicateOriginalNamesWithoutCollision(t *testing.T) {
	store, err := Open(t.TempDir(), 1024)
	if err != nil {
		t.Fatal(err)
	}

	first, err := store.Import("clip.mp3", "audio/mpeg", "audio", []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Import("clip.mp3", "audio/mpeg", "audio", []byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID {
		t.Fatalf("duplicate names produced the same asset ID %q", first.ID)
	}
	_, firstBytes, err := store.Read(first.ID)
	if err != nil || string(firstBytes) != "first" {
		t.Fatalf("first asset = %q, %v", firstBytes, err)
	}
	_, secondBytes, err := store.Read(second.ID)
	if err != nil || string(secondBytes) != "second" {
		t.Fatalf("second asset = %q, %v", secondBytes, err)
	}
}

func TestStoreRejectsInvalidAssetIDsAndPathTraversal(t *testing.T) {
	root := t.TempDir()
	store, err := Open(root, 1024)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "escape")
	if err := os.WriteFile(outside, []byte("safe"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"", "../escape", "..\\escape", "/etc/passwd", "not-an-asset-id"} {
		if _, _, err := store.Read(id); !errors.Is(err, ErrInvalidID) {
			t.Errorf("Read(%q) error = %v, want ErrInvalidID", id, err)
		}
		if err := store.Delete(id); !errors.Is(err, ErrInvalidID) {
			t.Errorf("Delete(%q) error = %v, want ErrInvalidID", id, err)
		}
	}
	got, err := os.ReadFile(outside)
	if err != nil || string(got) != "safe" {
		t.Fatalf("path traversal changed outside file: %q, %v", got, err)
	}
}

func TestStoreEnforcesMaximumFileSize(t *testing.T) {
	store, err := Open(t.TempDir(), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Import("large.bin", "application/octet-stream", "other", []byte("12345")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Import() error = %v, want ErrTooLarge", err)
	}
}

func TestStoreDoesNotUseOriginalFilenameAsStoragePath(t *testing.T) {
	root := t.TempDir()
	store, err := Open(root, 1024)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := store.Import("../outside.wav", "audio/wav", "audio", []byte("audio"))
	if err != nil {
		t.Fatal(err)
	}
	if asset.OriginalName != "../outside.wav" {
		t.Fatalf("original filename = %q, want original value preserved", asset.OriginalName)
	}
	if _, err := os.Stat(filepath.Join(root, "outside.wav")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected file created from original filename: %v", err)
	}
}

func TestStoreDeleteRemovesAsset(t *testing.T) {
	store, err := Open(t.TempDir(), 1024)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := store.Import("temporary.mp4", "video/mp4", "video", []byte("video"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(asset.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Read(asset.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Read() after Delete() error = %v, want ErrNotFound", err)
	}
}


func TestStoreListsReusableAudioAndVideoAssetsNewestFirst(t *testing.T) {
	store, err := Open(t.TempDir(), 1024)
	if err != nil { t.Fatal(err) }
	audio, err := store.Import("voice.wav", "audio/wav", "audio", []byte("audio-bytes"))
	if err != nil { t.Fatal(err) }
	video, err := store.Import("clip.mp4", "video/mp4", "video", []byte("video-bytes"))
	if err != nil { t.Fatal(err) }
	assets, err := store.List()
	if err != nil { t.Fatal(err) }
	if len(assets) != 2 { t.Fatalf("listed %d assets, want 2", len(assets)) }
	byID := map[string]Asset{}
	for _, asset := range assets { byID[asset.ID] = asset }
	if byID[audio.ID].Kind != "audio" || byID[video.ID].Kind != "video" {
		t.Fatalf("listed assets = %#v", assets)
	}
	if assets[0].CreatedAt.Before(assets[1].CreatedAt) {
		t.Fatalf("assets are not newest-first: %#v", assets)
	}
}
