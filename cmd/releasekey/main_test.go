package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/releasesecurity"
)

func TestRunManifestWritesCanonicalManifest(t *testing.T) {
	dir := t.TempDir()
	assetPath := filepath.Join(dir, "Agent-Hub.exe")
	outPath := filepath.Join(dir, "release-manifest.json")
	if err := os.WriteFile(assetPath, []byte("binary payload"), 0600); err != nil { t.Fatal(err) }
	args := []string{
		"manifest", "--version", "1.2.3", "--channel", "testing",
		"--asset", "Agent-Hub.exe="+assetPath,
		"--out", outPath,
	}
	var output bytes.Buffer
	if err := run(args, bytes.NewReader(nil), &output); err != nil { t.Fatal(err) }
	data, err := os.ReadFile(outPath)
	if err != nil { t.Fatal(err) }
	var decoded releasesecurity.Manifest
	if err := json.Unmarshal(data, &decoded); err != nil { t.Fatal(err) }
	canonical, err := json.Marshal(decoded)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(data, canonical) { t.Fatal("manifest output is not canonical compact JSON") }
	if output.Len() == 0 { t.Fatal("expected command confirmation output") }
}

func TestRunManifestDoesNotOverwriteOutput(t *testing.T) {
	dir := t.TempDir()
	assetPath := filepath.Join(dir, "Agent-Hub.exe")
	outPath := filepath.Join(dir, "release-manifest.json")
	if err := os.WriteFile(assetPath, []byte("binary payload"), 0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(outPath, []byte("preserve"), 0600); err != nil { t.Fatal(err) }
	args := []string{"manifest", "--version", "1.2.3", "--channel", "testing", "--asset", "Agent-Hub.exe="+assetPath, "--out", outPath}
	if err := run(args, bytes.NewReader(nil), &bytes.Buffer{}); err == nil { t.Fatal("expected existing output rejection") }
	data, err := os.ReadFile(outPath)
	if err != nil { t.Fatal(err) }
	if string(data) != "preserve" { t.Fatalf("existing output changed: %q", data) }
}

func TestRunKeygenRequiresExplicitPassphraseStdin(t *testing.T) {
	dir := t.TempDir()
	args := []string{"keygen", "--id", "key-a", "--private-out", filepath.Join(dir, "key.private.json"), "--public-out", filepath.Join(dir, "key.public.json")}
	if err := run(args, bytes.NewReader([]byte("a sufficiently long passphrase")), &bytes.Buffer{}); err == nil {
		t.Fatal("expected explicit --passphrase-stdin requirement")
	}
}

func TestOfflineSigningCLIEndToEnd(t *testing.T) {
	dir := t.TempDir()
	passphraseA := []byte("custodian-a long passphrase")
	passphraseB := []byte("custodian-b long passphrase")
	keyAPath := filepath.Join(dir, "key-a.private.json")
	pubAPath := filepath.Join(dir, "key-a.public.json")
	keyBPath := filepath.Join(dir, "key-b.private.json")
	pubBPath := filepath.Join(dir, "key-b.public.json")
	var output bytes.Buffer

	if err := run([]string{"keygen", "--id", "key-a", "--private-out", keyAPath, "--public-out", pubAPath, "--passphrase-stdin"}, bytes.NewReader(append(passphraseA, '\n')), &output); err != nil { t.Fatal(err) }
	if err := run([]string{"keygen", "--id", "key-b", "--private-out", keyBPath, "--public-out", pubBPath, "--passphrase-stdin"}, bytes.NewReader(append(passphraseB, '\n')), &output); err != nil { t.Fatal(err) }

	pubABytes, err := os.ReadFile(pubAPath); if err != nil { t.Fatal(err) }
	pubBBytes, err := os.ReadFile(pubBPath); if err != nil { t.Fatal(err) }
	var pubA, pubB releasesecurity.TrustedKey
	if err := json.Unmarshal(pubABytes, &pubA); err != nil { t.Fatal(err) }
	if err := json.Unmarshal(pubBBytes, &pubB); err != nil { t.Fatal(err) }
	pubC, _, err := ed25519.GenerateKey(rand.Reader); if err != nil { t.Fatal(err) }
	keyring := releasesecurity.Keyring{Epoch:1, Keys:[]releasesecurity.TrustedKey{
		pubA, pubB, {ID:"key-c", PublicKey:base64.StdEncoding.EncodeToString(pubC)},
	}}
	keyringBytes, err := json.Marshal(keyring); if err != nil { t.Fatal(err) }
	keyringPath := filepath.Join(dir, "trusted-keys.json")
	if err := os.WriteFile(keyringPath, keyringBytes, 0600); err != nil { t.Fatal(err) }

	assetPath := filepath.Join(dir, "Agent-Hub.exe")
	if err := os.WriteFile(assetPath, []byte("test release payload"), 0600); err != nil { t.Fatal(err) }
	manifestPath := filepath.Join(dir, "release-manifest.json")
	if err := run([]string{"manifest", "--version", "1.2.3", "--channel", "testing", "--asset", "Agent-Hub.exe="+assetPath, "--out", manifestPath}, bytes.NewReader(nil), &output); err != nil { t.Fatal(err) }

	signaturesPath := filepath.Join(dir, "release-manifest.signatures.json")
	signArgs := []string{"sign", "--manifest", manifestPath, "--key", keyAPath, "--keyring", keyringPath, "--signatures", signaturesPath, "--passphrase-stdin"}
	if err := run(signArgs, bytes.NewReader(append(passphraseA, '\n')), &output); err != nil { t.Fatal(err) }
	signArgs[4] = keyBPath
	if err := run(signArgs, bytes.NewReader(append(passphraseB, '\n')), &output); err != nil { t.Fatal(err) }

	verifyArgs := []string{"verify", "--manifest", manifestPath, "--signatures", signaturesPath, "--keyring", keyringPath}
	if err := run(verifyArgs, bytes.NewReader(nil), &output); err != nil { t.Fatal(err) }
	if !strings.Contains(output.String(), "Valid distinct signers: key-a, key-b") { t.Fatalf("verification output missing both signers: %s", output.String()) }
}
