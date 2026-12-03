package releasesecurity

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	privateKeyFileVersion = 1
	privateKeyKDFIterations = 600000
	minimumPassphraseBytes = 16
)

type encryptedPrivateKey struct {
	Version    int    `json:"version"`
	KeyID      string `json:"keyId"`
	PublicKey  string `json:"publicKey"`
	KDF        string `json:"kdf"`
	Iterations int    `json:"iterations"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// GenerateSigningKey creates an encrypted Ed25519 private-key file and a public-key
// record. Both destinations must be new files; existing files are never overwritten.
func GenerateSigningKey(keyID, privatePath, publicPath string, passphrase []byte) (TrustedKey, error) {
	var trusted TrustedKey
	if !keyIDPattern.MatchString(keyID) { return trusted, errors.New("invalid key ID") }
	if len(passphrase) < minimumPassphraseBytes { return trusted, fmt.Errorf("passphrase must contain at least %d bytes", minimumPassphraseBytes) }
	if strings.TrimSpace(privatePath) == "" || strings.TrimSpace(publicPath) == "" { return trusted, errors.New("both output paths are required") }
	if filepath.Clean(privatePath) == filepath.Clean(publicPath) { return trusted, errors.New("private and public output paths must differ") }

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { return trusted, fmt.Errorf("generate Ed25519 key: %w", err) }
	defer zeroBytes(privateKey)
	trusted = TrustedKey{ID:keyID, PublicKey:base64.StdEncoding.EncodeToString(publicKey)}
	der, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil { return TrustedKey{}, fmt.Errorf("encode private key: %w", err) }
	defer zeroBytes(der)

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil { return TrustedKey{}, fmt.Errorf("generate encryption salt: %w", err) }
	key := pbkdf2SHA256(passphrase, salt, privateKeyKDFIterations, 32)
	defer zeroBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil { return TrustedKey{}, fmt.Errorf("initialize private-key encryption: %w", err) }
	gcm, err := cipher.NewGCM(block)
	if err != nil { return TrustedKey{}, fmt.Errorf("initialize private-key encryption: %w", err) }
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil { return TrustedKey{}, fmt.Errorf("generate encryption nonce: %w", err) }
	publicText := trusted.PublicKey
	aad := privateKeyAAD(keyID, publicText)
	ciphertext := gcm.Seal(nil, nonce, der, aad)
	envelope := encryptedPrivateKey{
		Version:privateKeyFileVersion, KeyID:keyID, PublicKey:publicText,
		KDF:"pbkdf2-sha256", Iterations:privateKeyKDFIterations,
		Salt:base64.StdEncoding.EncodeToString(salt),
		Nonce:base64.StdEncoding.EncodeToString(nonce),
		Ciphertext:base64.StdEncoding.EncodeToString(ciphertext),
	}
	privateBytes, err := json.Marshal(envelope)
	if err != nil { return TrustedKey{}, fmt.Errorf("encode encrypted private key: %w", err) }
	publicBytes, err := json.MarshalIndent(trusted, "", "  ")
	if err != nil { return TrustedKey{}, fmt.Errorf("encode public key: %w", err) }
	publicBytes = append(publicBytes, '\n')

	if err := writeNewFile(privatePath, privateBytes, 0600); err != nil { return TrustedKey{}, fmt.Errorf("write private key: %w", err) }
	if err := writeNewFile(publicPath, publicBytes, 0644); err != nil {
		_ = os.Remove(privatePath)
		return TrustedKey{}, fmt.Errorf("write public key: %w", err)
	}
	return trusted, nil
}

// LoadSigningPrivateKey decrypts an encrypted key file and verifies that the
// decrypted private key corresponds to the public key embedded in the envelope.
func LoadSigningPrivateKey(data, passphrase []byte) (string, ed25519.PrivateKey, error) {
	var envelope encryptedPrivateKey
	if err := decodeStrict(data, &envelope); err != nil { return "", nil, fmt.Errorf("invalid encrypted key file: %w", err) }
	canonical, err := json.Marshal(envelope)
	if err != nil || !bytes.Equal(canonical, data) { return "", nil, errors.New("encrypted key file is not canonical JSON") }
	if envelope.Version != privateKeyFileVersion || envelope.KDF != "pbkdf2-sha256" ||
		envelope.Iterations < 300000 || envelope.Iterations > 2000000 ||
		!keyIDPattern.MatchString(envelope.KeyID) {
		return "", nil, errors.New("unsupported or invalid encrypted key file parameters")
	}
	publicBytes, err := base64.StdEncoding.DecodeString(envelope.PublicKey)
	if err != nil || len(publicBytes) != ed25519.PublicKeySize || base64.StdEncoding.EncodeToString(publicBytes) != envelope.PublicKey {
		return "", nil, errors.New("encrypted key file contains an invalid public key")
	}
	salt, err := base64.StdEncoding.DecodeString(envelope.Salt)
	if err != nil || len(salt) != 16 { return "", nil, errors.New("encrypted key file contains an invalid salt") }
	nonce, err := base64.StdEncoding.DecodeString(envelope.Nonce)
	if err != nil { return "", nil, errors.New("encrypted key file contains an invalid nonce") }
	ciphertext, err := base64.StdEncoding.DecodeString(envelope.Ciphertext)
	if err != nil || len(ciphertext) < 32 { return "", nil, errors.New("encrypted key file contains invalid ciphertext") }
	if len(passphrase) < minimumPassphraseBytes { return "", nil, fmt.Errorf("passphrase must contain at least %d bytes", minimumPassphraseBytes) }
	key := pbkdf2SHA256(passphrase, salt, envelope.Iterations, 32)
	defer zeroBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil { return "", nil, errors.New("cannot initialize private-key decryption") }
	gcm, err := cipher.NewGCM(block)
	if err != nil { return "", nil, errors.New("cannot initialize private-key decryption") }
	if len(nonce) != gcm.NonceSize() { return "", nil, errors.New("encrypted key file contains an invalid nonce") }
	plain, err := gcm.Open(nil, nonce, ciphertext, privateKeyAAD(envelope.KeyID, envelope.PublicKey))
	if err != nil { return "", nil, errors.New("private key decryption failed; check the passphrase and key file") }
	defer zeroBytes(plain)
	parsed, err := x509.ParsePKCS8PrivateKey(plain)
	if err != nil { return "", nil, errors.New("decrypted data is not a valid PKCS#8 private key") }
	privateKey, ok := parsed.(ed25519.PrivateKey)
	if !ok || len(privateKey) != ed25519.PrivateKeySize { return "", nil, errors.New("decrypted key is not Ed25519") }
	if !bytes.Equal(privateKey.Public().(ed25519.PublicKey), publicBytes) {
		zeroBytes(privateKey)
		return "", nil, errors.New("private key does not match the embedded public key")
	}
	return envelope.KeyID, privateKey, nil
}

// SignManifest adds one valid active-key signature to a canonical manifest.
// Existing signatures must be valid, trusted, active, and from distinct keys.
// A single signature is allowed as an intermediate state; verification still
// requires the configured 2-of-3 threshold.
func SignManifest(manifestBytes, signatureBytes []byte, keyring Keyring, keyID string, privateKey ed25519.PrivateKey) ([]byte, error) {
	if err := validateKeyring(keyring); err != nil { return nil, err }
	var manifest Manifest
	if len(manifestBytes) == 0 || len(manifestBytes) > MaxManifestBytes { return nil, ErrInvalidManifest }
	if err := decodeCanonical(manifestBytes, &manifest); err != nil { return nil, fmt.Errorf("%w: %v", ErrInvalidManifest, err) }
	if err := validateManifest(manifest); err != nil { return nil, err }
	if len(privateKey) != ed25519.PrivateKeySize { return nil, errors.New("invalid Ed25519 private key") }
	var trusted *TrustedKey
	for i := range keyring.Keys { if keyring.Keys[i].ID == keyID { trusted = &keyring.Keys[i]; break } }
	if trusted == nil { return nil, errors.New("signing key ID is not active in the supplied keyring") }
	publicBytes, _ := base64.StdEncoding.DecodeString(trusted.PublicKey)
	if !bytes.Equal(privateKey.Public().(ed25519.PublicKey), publicBytes) { return nil, errors.New("private key does not match the active key ID") }

	var set SignatureSet
	if len(signatureBytes) > 0 {
		if len(signatureBytes) > MaxSignatureBytes { return nil, errors.New("existing signature set exceeds the permitted size") }
		if err := decodeStrict(signatureBytes, &set); err != nil { return nil, fmt.Errorf("invalid existing signature set: %w", err) }
		canonical, err := json.Marshal(set)
		if err != nil || !bytes.Equal(bytes.TrimSpace(signatureBytes), canonical) {
			return nil, errors.New("existing signature set is not canonical JSON")
		}
	}
	if len(set.Signatures) >= 16 { return nil, errors.New("signature set has reached its maximum entry count") }
	seen := make(map[string]struct{}, len(set.Signatures))
	for _, entry := range set.Signatures {
		if !keyIDPattern.MatchString(entry.KeyID) { return nil, errors.New("existing signature set contains an invalid key ID") }
		if _, duplicate := seen[entry.KeyID]; duplicate { return nil, errors.New("existing signature set contains a duplicate key ID") }
		seen[entry.KeyID] = struct{}{}
		if isRevokedKey(keyring, entry.KeyID) { return nil, fmt.Errorf("existing signature uses revoked key %q", entry.KeyID) }
		var existing *TrustedKey
		for i := range keyring.Keys { if keyring.Keys[i].ID == entry.KeyID { existing = &keyring.Keys[i]; break } }
		if existing == nil { return nil, fmt.Errorf("existing signature uses unknown key %q", entry.KeyID) }
		sig, err := base64.StdEncoding.DecodeString(entry.Signature)
		pub, _ := base64.StdEncoding.DecodeString(existing.PublicKey)
		if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(ed25519.PublicKey(pub), manifestBytes, sig) {
			return nil, fmt.Errorf("existing signature from key %q is invalid", entry.KeyID)
		}
	}
	if _, duplicate := seen[keyID]; duplicate { return nil, fmt.Errorf("key %q has already signed this manifest", keyID) }
	signature := ed25519.Sign(privateKey, manifestBytes)
	set.Signatures = append(set.Signatures, Signature{KeyID:keyID, Signature:base64.StdEncoding.EncodeToString(signature)})
	result, err := json.Marshal(set)
	if err != nil { return nil, fmt.Errorf("encode signature set: %w", err) }
	if len(result) > MaxSignatureBytes { return nil, errors.New("resulting signature set exceeds the permitted size") }
	return result, nil
}

func isRevokedKey(keyring Keyring, id string) bool {
	for _, revoked := range keyring.RevokedKeyIDs { if revoked == id { return true } }
	return false
}

func privateKeyAAD(id, publicKey string) []byte {
	return []byte("agenthub-ed25519-private-key-v1:" + id + ":" + publicKey)
}

func pbkdf2SHA256(password, salt []byte, iterations, keyLength int) []byte {
	const hashLength = 32
	blocks := (keyLength + hashLength - 1) / hashLength
	result := make([]byte, 0, blocks*hashLength)
	var counter [4]byte
	for block := 1; block <= blocks; block++ {
		counter[0] = byte(block >> 24); counter[1] = byte(block >> 16); counter[2] = byte(block >> 8); counter[3] = byte(block)
		mac := hmac.New(sha256.New, password)
		_, _ = mac.Write(salt); _, _ = mac.Write(counter[:])
		u := mac.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iterations; i++ {
			mac = hmac.New(sha256.New, password)
			_, _ = mac.Write(u)
			next := mac.Sum(nil)
			zeroBytes(u)
			u = next
			for j := range t { t[j] ^= u[j] }
		}
		result = append(result, t...)
		zeroBytes(u); zeroBytes(t)
	}
	return result[:keyLength]
}

func zeroBytes(value []byte) {
	for i := range value { value[i] = 0 }
}

func writeNewFile(path string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil { return err }
	ok := false
	defer func() { _ = file.Close(); if !ok { _ = os.Remove(path) } }()
	if _, err := file.Write(data); err != nil { return err }
	if err := file.Sync(); err != nil { return err }
	if err := file.Close(); err != nil { return err }
	ok = true
	return nil
}

