package releasesecurity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
)

type testSigner struct { id string; private ed25519.PrivateKey }

func testKeyring(t *testing.T) (Keyring, []testSigner) {
	t.Helper()
	ring := Keyring{Epoch: 1}
	signers := make([]testSigner, 0, RequiredActiveKeys)
	for i := 0; i < RequiredActiveKeys; i++ {
		publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		id := string(rune('A' + i))
		ring.Keys = append(ring.Keys, TrustedKey{ID:id, PublicKey:base64.StdEncoding.EncodeToString(publicKey)})
		signers = append(signers, testSigner{id:id, private:privateKey})
	}
	return ring, signers
}

func signedSet(t *testing.T, payload []byte, signers ...testSigner) []byte {
	t.Helper()
	set := SignatureSet{}
	for _, signer := range signers {
		set.Signatures = append(set.Signatures, Signature{KeyID:signer.id, Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(signer.private, payload))})
	}
	data, err := json.Marshal(set)
	if err != nil { t.Fatal(err) }
	return data
}

func validManifestBytes(t *testing.T) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte("app"))
	manifest := Manifest{SchemaVersion:1, Version:"1.2.3", Channel:"testing", PublishedAt:"2026-12-03T12:00:00Z",
		Assets:[]Asset{{Name:"Agent-Hub.exe", Size:3, SHA256:hex.EncodeToString(sum[:])}}}
	data, err := MarshalCanonical(manifest)
	if err != nil { t.Fatal(err) }
	return data
}

func TestVerifyManifestAcceptsTwoDistinctTrustedSignatures(t *testing.T) {
	ring, signers := testKeyring(t)
	payload := validManifestBytes(t)
	manifest, valid, err := VerifyManifest(payload, signedSet(t, payload, signers[0], signers[2]), ring)
	if err != nil { t.Fatal(err) }
	if manifest.Version != "1.2.3" || len(valid) != 2 { t.Fatalf("unexpected result: version=%q signers=%v", manifest.Version, valid) }
}

func TestVerifyManifestRejectsSingleSignature(t *testing.T) {
	ring, signers := testKeyring(t)
	payload := validManifestBytes(t)
	_, _, err := VerifyManifest(payload, signedSet(t, payload, signers[0]), ring)
	if !errors.Is(err, ErrInsufficientSignatures) { t.Fatalf("expected threshold failure, got %v", err) }
}

func TestVerifyManifestRejectsDuplicateSigner(t *testing.T) {
	ring, signers := testKeyring(t)
	payload := validManifestBytes(t)
	signatures := signedSet(t, payload, signers[0])
	var set SignatureSet
	if err := json.Unmarshal(signatures, &set); err != nil { t.Fatal(err) }
	set.Signatures = append(set.Signatures, set.Signatures[0])
	signatures, _ = json.Marshal(set)
	_, _, err := VerifyManifest(payload, signatures, ring)
	if err == nil { t.Fatal("expected duplicate signer rejection") }
}

func TestVerifyManifestRejectsTamperedPayload(t *testing.T) {
	ring, signers := testKeyring(t)
	payload := validManifestBytes(t)
	signatures := signedSet(t, payload, signers[0], signers[1])
	tampered := bytes.Replace(payload, []byte("1.2.3"), []byte("1.2.4"), 1)
	_, _, err := VerifyManifest(tampered, signatures, ring)
	if !errors.Is(err, ErrInsufficientSignatures) { t.Fatalf("expected signature failure, got %v", err) }
}

func TestVerifyManifestRejectsNonCanonicalJSON(t *testing.T) {
	ring, signers := testKeyring(t)
	payload := append([]byte(" "), validManifestBytes(t)...)
	_, _, err := VerifyManifest(payload, signedSet(t, payload, signers[0], signers[1]), ring)
	if !errors.Is(err, ErrInvalidManifest) { t.Fatalf("expected canonical JSON rejection, got %v", err) }
}

func TestVerifyTrustUpdateRequiresTwoOldKeysAndMonotonicEpoch(t *testing.T) {
	current, signers := testKeyring(t)
	next := current
	next.Epoch = 2
	newPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	next.Keys = append([]TrustedKey(nil), current.Keys...)
	next.Keys[2] = TrustedKey{ID:"D", PublicKey:base64.StdEncoding.EncodeToString(newPublic)}
	next.RevokedKeyIDs = []string{"C"}
	payload, _ := MarshalCanonical(next)
	if _, _, err := VerifyTrustUpdate(current, payload, signedSet(t, payload, signers[0])); !errors.Is(err, ErrInsufficientSignatures) {
		t.Fatalf("expected threshold failure, got %v", err)
	}
	verified, valid, err := VerifyTrustUpdate(current, payload, signedSet(t, payload, signers[0], signers[1]))
	if err != nil { t.Fatal(err) }
	if verified.Epoch != 2 || len(valid) != 2 { t.Fatalf("unexpected trust update: %+v %v", verified, valid) }
}

func TestVerifyTrustUpdateRejectsEpochRollbackAndKeyIDReplacement(t *testing.T) {
	current, signers := testKeyring(t)
	rollback := current
	payload, _ := MarshalCanonical(rollback)
	if _, _, err := VerifyTrustUpdate(current, payload, signedSet(t, payload, signers[0], signers[1])); !errors.Is(err, ErrInvalidKeyring) {
		t.Fatalf("expected epoch rejection, got %v", err)
	}
	replacement := current
	replacement.Epoch++
	newPublic, _, _ := ed25519.GenerateKey(rand.Reader)
	replacement.Keys = append([]TrustedKey(nil), current.Keys...)
	replacement.Keys[0] = TrustedKey{ID:current.Keys[0].ID, PublicKey:base64.StdEncoding.EncodeToString(newPublic)}
	payload, _ = MarshalCanonical(replacement)
	if _, _, err := VerifyTrustUpdate(current, payload, signedSet(t, payload, signers[0], signers[1])); !errors.Is(err, ErrInvalidKeyring) {
		t.Fatalf("expected key ID replacement rejection, got %v", err)
	}
}


func TestVerifyManifestRejectsDuplicatePublicKeyMaterial(t *testing.T) {
	ring, _ := testKeyring(t)
	ring.Keys[1].PublicKey = ring.Keys[0].PublicKey
	payload := validManifestBytes(t)
	_, _, err := VerifyManifest(payload, nil, ring)
	if !errors.Is(err, ErrInvalidKeyring) {
		t.Fatalf("expected duplicate public key rejection, got %v", err)
	}
}

func TestVerifyManifestDoesNotCountRevokedSigner(t *testing.T) {
	ring, signers := testKeyring(t)
	_, revokedPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	ring.RevokedKeyIDs = []string{"D"}
	payload := validManifestBytes(t)
	revoked := testSigner{id:"D", private:revokedPrivate}
	_, _, err = VerifyManifest(payload, signedSet(t, payload, signers[0], revoked), ring)
	if !errors.Is(err, ErrInsufficientSignatures) {
		t.Fatalf("expected revoked signer not to count, got %v", err)
	}
}

func TestVerifyAssetChecksSizeAndDigest(t *testing.T) {
	content := []byte("installer")
	sum := sha256.Sum256(content)
	asset := Asset{Name:"Agent-Hub.exe", Size:int64(len(content)), SHA256:hex.EncodeToString(sum[:])}
	if err := VerifyAsset(bytes.NewReader(content), asset); err != nil { t.Fatal(err) }
	asset.Size--
	if err := VerifyAsset(bytes.NewReader(content), asset); err == nil { t.Fatal("expected size mismatch") }
}

func TestVerifyManifestRejectsNonCanonicalSignatureSet(t *testing.T) {
	ring, signers := testKeyring(t)
	payload := validManifestBytes(t)
	signatures := signedSet(t, payload, signers[0], signers[1])
	var set SignatureSet
	if err := json.Unmarshal(signatures, &set); err != nil { t.Fatal(err) }
	nonCanonical, err := json.MarshalIndent(set, "", "  ")
	if err != nil { t.Fatal(err) }
	if _, _, err := VerifyManifest(payload, nonCanonical, ring); err == nil {
		t.Fatal("expected noncanonical signature-set rejection")
	}
}
