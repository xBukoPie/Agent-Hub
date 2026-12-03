package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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
