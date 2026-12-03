//go:build windows

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/releasesecurity"
	"github.com/xBukoPie/Agent-Hub/internal/updater"
)

func TestVerifyHandoffRequiresTwoTrustedSignaturesAndExactInstaller(t *testing.T) {
	keyring := releasesecurity.Keyring{Epoch: 1}
	privateKeys := make([]ed25519.PrivateKey, 3)
	for i := 0; i < 3; i++ {
		publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		privateKeys[i] = privateKey
		keyring.Keys = append(keyring.Keys, releasesecurity.TrustedKey{
			ID: []string{"key-a", "key-b", "key-c"}[i],
			PublicKey: base64.StdEncoding.EncodeToString(publicKey),
		})
	}
	payload := []byte("test signed installer")
	digest := sha256.Sum256(payload)
	manifest := releasesecurity.Manifest{
		SchemaVersion: 1,
		Version: "1.2.3",
		Channel: "stable",
		PublishedAt: "2026-12-03T12:00:00Z",
		Assets: []releasesecurity.Asset{{
			Name: "Agent-Hub-amd64-installer.exe",
			Size: int64(len(payload)),
			SHA256: hex.EncodeToString(digest[:]),
		}},
	}
	manifestBytes, err := releasesecurity.MarshalCanonical(manifest)
	if err != nil { t.Fatal(err) }
	signatures := releasesecurity.SignatureSet{}
	for i := 0; i < 2; i++ {
		signatures.Signatures = append(signatures.Signatures, releasesecurity.Signature{
			KeyID: []string{"key-a", "key-b"}[i],
			Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(privateKeys[i], manifestBytes)),
		})
	}
	signatureBytes, err := json.Marshal(signatures)
	if err != nil { t.Fatal(err) }

	installerPath := filepath.Join(t.TempDir(), "Agent-Hub-amd64-installer.exe")
	if err := os.WriteFile(installerPath, payload, 0600); err != nil { t.Fatal(err) }
	request := updater.HandoffRequest{
		Version: "1.2.3",
		AssetName: "Agent-Hub-amd64-installer.exe",
		Manifest: manifestBytes,
		Signatures: signatureBytes,
	}
	if err := verifyHandoff(request, installerPath, keyring); err != nil {
		t.Fatalf("valid handoff was rejected: %v", err)
	}

	if err := os.WriteFile(installerPath, []byte("tampered"), 0600); err != nil { t.Fatal(err) }
	if err := verifyHandoff(request, installerPath, keyring); err == nil {
		t.Fatal("tampered installer was accepted")
	}
}

func TestCopyDirectoryAndRestoreDirectory(t *testing.T) {
	root := t.TempDir()
	install := filepath.Join(root, "Agent Hub")
	backup := filepath.Join(root, "Agent Hub.rollback")
	if err := os.MkdirAll(filepath.Join(install, "resources"), 0700); err != nil { t.Fatal(err) }
	oldBytes := []byte("previous executable")
	if err := os.WriteFile(filepath.Join(install, "Agent-Hub.exe"), oldBytes, 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(install, "resources", "config.dat"), []byte("old config"), 0600); err != nil { t.Fatal(err) }

	if err := copyDirectory(install, backup); err != nil { t.Fatalf("create rollback copy: %v", err) }
	if err := os.WriteFile(filepath.Join(install, "Agent-Hub.exe"), []byte("failed replacement"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(install, "new-file.tmp"), []byte("partial update"), 0600); err != nil { t.Fatal(err) }

	if err := restoreDirectory(backup, install); err != nil { t.Fatalf("restore previous installation: %v", err) }
	restored, err := os.ReadFile(filepath.Join(install, "Agent-Hub.exe"))
	if err != nil { t.Fatal(err) }
	if string(restored) != string(oldBytes) { t.Fatal("rollback did not restore the previous executable") }
	if _, err := os.Stat(filepath.Join(install, "new-file.tmp")); !os.IsNotExist(err) {
		t.Fatal("rollback retained a partial-update file")
	}
	if config, err := os.ReadFile(filepath.Join(install, "resources", "config.dat")); err != nil || string(config) != "old config" {
		t.Fatal("rollback did not restore nested installation files")
	}
}
