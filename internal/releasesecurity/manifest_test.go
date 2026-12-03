package releasesecurity

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCreateManifestHashesAndSortsAssets(t *testing.T) {
	dir := t.TempDir()
	a := []byte("installer payload")
	b := []byte("application payload")
	aPath := filepath.Join(dir, "installer.exe")
	bPath := filepath.Join(dir, "app.exe")
	if err := os.WriteFile(aPath, a, 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(bPath, b, 0600); err != nil { t.Fatal(err) }
	data, err := CreateManifest("1.2.3", "testing", []AssetFile{
		{Name:"Agent-Hub.exe", Path:bPath},
		{Name:"Agent-Hub-installer.exe", Path:aPath},
	}, time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
	if err != nil { t.Fatal(err) }
	var got Manifest
	if err := decodeCanonical(data, &got); err != nil { t.Fatal(err) }
	if got.Assets[0].Name != "Agent-Hub-installer.exe" || got.Assets[1].Name != "Agent-Hub.exe" {
		t.Fatalf("assets are not sorted: %+v", got.Assets)
	}
	sum := sha256.Sum256(b)
	if got.Assets[1].Size != int64(len(b)) || got.Assets[1].SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("unexpected asset metadata: %+v", got.Assets[1])
	}
}

func TestCreateManifestRejectsUnsafeAndDuplicateAssets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "asset.bin")
	if err := os.WriteFile(path, []byte("payload"), 0600); err != nil { t.Fatal(err) }
	at := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	if _, err := CreateManifest("1.0.0", "stable", []AssetFile{{Name:"../asset.bin", Path:path}}, at); err == nil {
		t.Fatal("expected unsafe filename rejection")
	}
	if _, err := CreateManifest("1.0.0", "stable", []AssetFile{{Name:"asset.bin", Path:path},{Name:"asset.bin", Path:path}}, at); err == nil {
		t.Fatal("expected duplicate filename rejection")
	}
}

func TestCreateManifestRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")
	link := filepath.Join(dir, "link.bin")
	if err := os.WriteFile(target, []byte("payload"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, link); err != nil { t.Skipf("symlinks unavailable: %v", err) }
	_, err := CreateManifest("1.0.0", "stable", []AssetFile{{Name:"asset.bin", Path:link}}, time.Now())
	if err == nil { t.Fatal("expected symlink rejection") }
}

func TestWriteNewFileDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := WriteNewFile(path, []byte("first")); err != nil { t.Fatal(err) }
	if err := WriteNewFile(path, []byte("second")); err == nil { t.Fatal("expected existing-file rejection") }
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(data) != "first" { t.Fatalf("existing file changed: %q", data) }
}
