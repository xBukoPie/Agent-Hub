package releasesecurity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
	"time"
)

var (
	ErrInvalidManifest = errors.New("invalid release manifest")
	ErrInvalidKeyring = errors.New("invalid signing keyring")
	ErrInsufficientSignatures = errors.New("release does not have two valid signatures from distinct trusted keys")
	versionPattern = regexp.MustCompile("^\\d+\\.\\d+\\.\\d+(?:-[0-9A-Za-z.-]+)?$")
	assetNamePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$")
	digestPattern = regexp.MustCompile("^[a-f0-9]{64}$")
	keyIDPattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$")
)

func VerifyManifest(manifestBytes, signatureBytes []byte, keyring Keyring) (Manifest, []string, error) {
	var manifest Manifest
	if err := validateKeyring(keyring); err != nil { return manifest, nil, err }
	if len(manifestBytes) == 0 || len(manifestBytes) > MaxManifestBytes {
		return manifest, nil, fmt.Errorf("%w: size is outside the permitted range", ErrInvalidManifest)
	}
	if err := decodeCanonical(manifestBytes, &manifest); err != nil {
		return manifest, nil, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	if err := validateManifest(manifest); err != nil { return manifest, nil, err }
	signers, err := verifySignatures(manifestBytes, signatureBytes, keyring)
	if err != nil { return manifest, nil, err }
	return manifest, signers, nil
}

// VerifyTrustUpdate verifies a proposed keyring using the CURRENT keyring.
// Epochs increase monotonically; revoked IDs are permanent; key IDs cannot be rebound.
func VerifyTrustUpdate(current Keyring, updateBytes, signatureBytes []byte) (Keyring, []string, error) {
	var next Keyring
	if err := validateKeyring(current); err != nil { return next, nil, err }
	if len(updateBytes) == 0 || len(updateBytes) > MaxManifestBytes {
		return next, nil, fmt.Errorf("%w: trust update size is outside the permitted range", ErrInvalidKeyring)
	}
	if err := decodeCanonical(updateBytes, &next); err != nil {
		return next, nil, fmt.Errorf("%w: %v", ErrInvalidKeyring, err)
	}
	if err := validateKeyring(next); err != nil { return next, nil, err }
	if next.Epoch <= current.Epoch {
		return next, nil, fmt.Errorf("%w: trust epoch must increase", ErrInvalidKeyring)
	}

	oldKeys := make(map[string]string, len(current.Keys))
	for _, key := range current.Keys { oldKeys[key.ID] = key.PublicKey }
	oldRevoked := make(map[string]struct{}, len(current.RevokedKeyIDs))
	for _, id := range current.RevokedKeyIDs { oldRevoked[id] = struct{}{} }
	nextKeys := make(map[string]string, len(next.Keys))
	for _, key := range next.Keys {
		nextKeys[key.ID] = key.PublicKey
		if previous, existed := oldKeys[key.ID]; existed && previous != key.PublicKey {
			return next, nil, fmt.Errorf("%w: public key material cannot change under an existing key ID", ErrInvalidKeyring)
		}
		if _, revoked := oldRevoked[key.ID]; revoked {
			return next, nil, fmt.Errorf("%w: a revoked key ID cannot be reactivated", ErrInvalidKeyring)
		}
	}
	nextRevoked := make(map[string]struct{}, len(next.RevokedKeyIDs))
	for _, id := range next.RevokedKeyIDs { nextRevoked[id] = struct{}{} }
	for id := range oldRevoked {
		if _, retained := nextRevoked[id]; !retained {
			return next, nil, fmt.Errorf("%w: revoked-key history cannot be removed", ErrInvalidKeyring)
		}
	}
	for id := range oldKeys {
		if _, retained := nextKeys[id]; !retained {
			if _, revoked := nextRevoked[id]; !revoked {
				return next, nil, fmt.Errorf("%w: removed keys must be permanently revoked", ErrInvalidKeyring)
			}
		}
	}
	signers, err := verifySignatures(updateBytes, signatureBytes, current)
	if err != nil { return next, nil, err }
	return next, signers, nil
}

func VerifyAsset(reader io.Reader, asset Asset) error {
	if err := validateAsset(asset); err != nil { return err }
	hash := sha256.New()
	limited := io.LimitReader(reader, asset.Size+1)
	size, err := io.Copy(hash, limited)
	if err != nil { return fmt.Errorf("read release asset: %w", err) }
	if size != asset.Size {
		return fmt.Errorf("release asset size mismatch: expected %d bytes, received %d", asset.Size, size)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != asset.SHA256 { return errors.New("release asset SHA-256 digest mismatch") }
	return nil
}

func verifySignatures(payload, signatureBytes []byte, keyring Keyring) ([]string, error) {
	if len(signatureBytes) == 0 || len(signatureBytes) > MaxSignatureBytes { return nil, ErrInsufficientSignatures }
	var set SignatureSet
	if err := decodeStrict(signatureBytes, &set); err != nil { return nil, fmt.Errorf("invalid signature set: %w", err) }
	canonical, err := json.Marshal(set)
	if err != nil || !bytes.Equal(bytes.TrimSpace(signatureBytes), canonical) {
		return nil, errors.New("signature set is not canonical JSON")
	}
	if len(set.Signatures) == 0 || len(set.Signatures) > 16 { return nil, ErrInsufficientSignatures }

	keys := make(map[string]ed25519.PublicKey, len(keyring.Keys))
	for _, trusted := range keyring.Keys {
		decoded, _ := base64.StdEncoding.DecodeString(trusted.PublicKey)
		keys[trusted.ID] = ed25519.PublicKey(decoded)
	}
	revoked := make(map[string]struct{}, len(keyring.RevokedKeyIDs))
	for _, id := range keyring.RevokedKeyIDs { revoked[id] = struct{}{} }
	seen := make(map[string]struct{}, len(set.Signatures))
	valid := make([]string, 0, SignatureThreshold)
	for _, entry := range set.Signatures {
		if !keyIDPattern.MatchString(entry.KeyID) { return nil, ErrInsufficientSignatures }
		if _, duplicate := seen[entry.KeyID]; duplicate { return nil, errors.New("signature set contains a duplicate key ID") }
		seen[entry.KeyID] = struct{}{}
		if _, isRevoked := revoked[entry.KeyID]; isRevoked { continue }
		publicKey, trusted := keys[entry.KeyID]
		if !trusted { continue }
		signature, err := base64.StdEncoding.DecodeString(entry.Signature)
		if err != nil || len(signature) != ed25519.SignatureSize { continue }
		if ed25519.Verify(publicKey, payload, signature) { valid = append(valid, entry.KeyID) }
	}
	if len(valid) < SignatureThreshold { return nil, ErrInsufficientSignatures }
	return valid, nil
}

func validateKeyring(keyring Keyring) error {
	if keyring.Epoch == 0 || len(keyring.Keys) != RequiredActiveKeys {
		return fmt.Errorf("%w: exactly three active keys and a nonzero epoch are required", ErrInvalidKeyring)
	}
	seen := make(map[string]struct{}, len(keyring.Keys))
	seenPublicKeys := make(map[string]struct{}, len(keyring.Keys))
	for _, key := range keyring.Keys {
		if !keyIDPattern.MatchString(key.ID) { return fmt.Errorf("%w: invalid key ID", ErrInvalidKeyring) }
		if _, duplicate := seen[key.ID]; duplicate { return fmt.Errorf("%w: duplicate key ID", ErrInvalidKeyring) }
		seen[key.ID] = struct{}{}
		publicKey, err := base64.StdEncoding.DecodeString(key.PublicKey)
		if err != nil || len(publicKey) != ed25519.PublicKeySize || base64.StdEncoding.EncodeToString(publicKey) != key.PublicKey {
			return fmt.Errorf("%w: key %q is not a valid canonical Ed25519 public key", ErrInvalidKeyring, key.ID)
		}
		if _, duplicate := seenPublicKeys[string(publicKey)]; duplicate {
			return fmt.Errorf("%w: the same public key cannot be registered under multiple IDs", ErrInvalidKeyring)
		}
		seenPublicKeys[string(publicKey)] = struct{}{}
	}
	revoked := make(map[string]struct{}, len(keyring.RevokedKeyIDs))
	for _, id := range keyring.RevokedKeyIDs {
		if !keyIDPattern.MatchString(id) { return fmt.Errorf("%w: invalid revoked key ID", ErrInvalidKeyring) }
		if _, duplicate := revoked[id]; duplicate { return fmt.Errorf("%w: duplicate revoked key ID", ErrInvalidKeyring) }
		if _, active := seen[id]; active { return fmt.Errorf("%w: a key cannot be active and revoked", ErrInvalidKeyring) }
		revoked[id] = struct{}{}
	}
	return nil
}

func validateManifest(manifest Manifest) error {
	if manifest.SchemaVersion != 1 || !versionPattern.MatchString(manifest.Version) {
		return fmt.Errorf("%w: unsupported schema or invalid version", ErrInvalidManifest)
	}
	if manifest.Channel != "stable" && manifest.Channel != "testing" {
		return fmt.Errorf("%w: channel must be stable or testing", ErrInvalidManifest)
	}
	if _, err := time.Parse(time.RFC3339, manifest.PublishedAt); err != nil {
		return fmt.Errorf("%w: publishedAt must be RFC3339", ErrInvalidManifest)
	}
	if len(manifest.Assets) == 0 || len(manifest.Assets) > 20 {
		return fmt.Errorf("%w: asset count is outside the permitted range", ErrInvalidManifest)
	}
	seen := make(map[string]struct{}, len(manifest.Assets))
	for _, asset := range manifest.Assets {
		if err := validateAsset(asset); err != nil { return fmt.Errorf("%w: %v", ErrInvalidManifest, err) }
		if _, duplicate := seen[asset.Name]; duplicate { return fmt.Errorf("%w: duplicate asset name", ErrInvalidManifest) }
		seen[asset.Name] = struct{}{}
	}
	return nil
}

func validateAsset(asset Asset) error {
	if !assetNamePattern.MatchString(asset.Name) || asset.Name == "." || asset.Name == ".." ||
		path.Base(asset.Name) != asset.Name || strings.ContainsAny(asset.Name, "/\\:") {
		return errors.New("invalid asset filename")
	}
	if asset.Size <= 0 || asset.Size > MaxAssetBytes { return errors.New("asset size is outside the permitted range") }
	if !digestPattern.MatchString(asset.SHA256) { return errors.New("asset SHA-256 must be 64 lowercase hexadecimal characters") }
	return nil
}

func decodeCanonical(data []byte, target any) error {
	if err := decodeStrict(data, target); err != nil { return err }
	canonical, err := json.Marshal(target)
	if err != nil { return err }
	if !bytes.Equal(data, canonical) { return errors.New("payload is not in canonical JSON form") }
	return nil
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil { return err }
	if decoder.Decode(new(any)) != io.EOF { return errors.New("payload contains trailing JSON data") }
	return nil
}
