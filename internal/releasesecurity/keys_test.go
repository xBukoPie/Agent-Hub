package releasesecurity

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateAndLoadEncryptedSigningKey(t *testing.T) {
	dir := t.TempDir()
	privatePath := filepath.Join(dir, "key.private.json")
	publicPath := filepath.Join(dir, "key.public.json")
	passphrase := []byte("correct horse battery staple")
	trusted, err := GenerateSigningKey("key-a", privatePath, publicPath, passphrase)
	if err != nil { t.Fatal(err) }
	privateBytes, err := os.ReadFile(privatePath)
	if err != nil { t.Fatal(err) }
	id, privateKey, err := LoadSigningPrivateKey(privateBytes, passphrase)
	if err != nil { t.Fatal(err) }
	if id != "key-a" { t.Fatalf("unexpected key ID %q", id) }
	if got := base64.StdEncoding.EncodeToString(privateKey.Public().(ed25519.PublicKey)); got != trusted.PublicKey { t.Fatal("loaded private key does not match generated public key") }
	publicBytes, err := os.ReadFile(publicPath)
	if err != nil { t.Fatal(err) }
	var public TrustedKey
	if err := json.Unmarshal(publicBytes, &public); err != nil { t.Fatal(err) }
	if public != trusted { t.Fatalf("public key file mismatch: %+v != %+v", public, trusted) }
}

func TestLoadEncryptedSigningKeyRejectsWrongPassphraseAndTampering(t *testing.T) {
	dir := t.TempDir()
	privatePath := filepath.Join(dir, "key.private.json")
	publicPath := filepath.Join(dir, "key.public.json")
	if _, err := GenerateSigningKey("key-a", privatePath, publicPath, []byte("a sufficiently long passphrase")); err != nil { t.Fatal(err) }
	data, err := os.ReadFile(privatePath)
	if err != nil { t.Fatal(err) }
	if _, _, err := LoadSigningPrivateKey(data, []byte("a different sufficiently long passphrase")); err == nil { t.Fatal("expected wrong passphrase failure") }
	tampered := bytes.Replace(data, []byte("key-a"), []byte("key-b"), 1)
	if _, _, err := LoadSigningPrivateKey(tampered, []byte("a sufficiently long passphrase")); err == nil { t.Fatal("expected tampered key-file failure") }
}

func TestGenerateSigningKeyNeverOverwritesExistingFiles(t *testing.T) {
	dir := t.TempDir()
	privatePath := filepath.Join(dir, "key.private.json")
	publicPath := filepath.Join(dir, "key.public.json")
	if err := os.WriteFile(privatePath, []byte("keep"), 0600); err != nil { t.Fatal(err) }
	if _, err := GenerateSigningKey("key-a", privatePath, publicPath, []byte("a sufficiently long passphrase")); err == nil { t.Fatal("expected existing private path rejection") }
	data, err := os.ReadFile(privatePath)
	if err != nil { t.Fatal(err) }
	if string(data) != "keep" { t.Fatal("existing file was overwritten") }
}

func TestSignManifestBuildsThresholdAndRejectsDuplicateSigner(t *testing.T) {
	ring, signers := testKeyring(t)
	payload := validManifestBytes(t)
	one, err := SignManifest(payload, nil, ring, signers[0].id, signers[0].private)
	if err != nil { t.Fatal(err) }
	if _, _, err := VerifyManifest(payload, one, ring); err == nil { t.Fatal("one signature must not satisfy threshold") }
	two, err := SignManifest(payload, one, ring, signers[1].id, signers[1].private)
	if err != nil { t.Fatal(err) }
	_, verified, err := VerifyManifest(payload, two, ring)
	if err != nil { t.Fatal(err) }
	if len(verified) != 2 { t.Fatalf("expected two signers, got %v", verified) }
	if _, err := SignManifest(payload, two, ring, signers[0].id, signers[0].private); err == nil { t.Fatal("expected duplicate signer rejection") }
}

func TestSignManifestRejectsKeyNotInKeyring(t *testing.T) {
	ring, signers := testKeyring(t)
	payload := validManifestBytes(t)
	_, err := SignManifest(payload, nil, ring, "unknown-key", signers[0].private)
	if err == nil { t.Fatal("expected unknown signer rejection") }
}

func TestLoadSigningKeyRejectsShortPassphrase(t *testing.T) {
	dir := t.TempDir()
	privatePath := filepath.Join(dir, "key.private.json")
	publicPath := filepath.Join(dir, "key.public.json")
	if _, err := GenerateSigningKey("key-a", privatePath, publicPath, []byte("a sufficiently long passphrase")); err != nil { t.Fatal(err) }
	data, err := os.ReadFile(privatePath)
	if err != nil { t.Fatal(err) }
	if _, _, err := LoadSigningPrivateKey(data, []byte("short")); err == nil { t.Fatal("expected short passphrase rejection") }
}

func TestSignManifestRejectsInvalidExistingSignature(t *testing.T) {
	ring, signers := testKeyring(t)
	payload := validManifestBytes(t)
	bad, _ := json.Marshal(SignatureSet{Signatures: []Signature{{KeyID:signers[0].id, Signature:base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))}}})
	if _, err := SignManifest(payload, bad, ring, signers[1].id, signers[1].private); err == nil { t.Fatal("expected invalid existing signature rejection") }
}

func TestPBKDF2SHA256MatchesRFC6070StyleVector(t *testing.T) {
	got := fmt.Sprintf("%x", pbkdf2SHA256([]byte("password"), []byte("salt"), 1, 32))
	const want = "120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b"
	if got != want { t.Fatalf("PBKDF2 mismatch: got %s, want %s", got, want) }
}

func TestSignManifestRejectsNonCanonicalExistingSignatureSet(t *testing.T) {
	ring, signers := testKeyring(t)
	payload := validManifestBytes(t)
	one, err := SignManifest(payload, nil, ring, signers[0].id, signers[0].private)
	if err != nil { t.Fatal(err) }
	var set SignatureSet
	if err := json.Unmarshal(one, &set); err != nil { t.Fatal(err) }
	nonCanonical, err := json.MarshalIndent(set, "", "  ")
	if err != nil { t.Fatal(err) }
	if _, err := SignManifest(payload, nonCanonical, ring, signers[1].id, signers[1].private); err == nil {
		t.Fatal("expected noncanonical existing signature-set rejection")
	}
}
