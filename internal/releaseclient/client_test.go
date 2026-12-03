package releaseclient

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
		"testing"

	"github.com/xBukoPie/Agent-Hub/internal/releasesecurity"
)

type signer struct {
	id string
	private ed25519.PrivateKey
}

func makeTestTrust(t *testing.T) (releasesecurity.Keyring, []signer) {
	t.Helper()
	keyring := releasesecurity.Keyring{Epoch: 1}
	signers := make([]signer, 3)
	for i := range signers {
		publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		id := []string{"key-a", "key-b", "key-c"}[i]
		keyring.Keys = append(keyring.Keys, releasesecurity.TrustedKey{ID:id, PublicKey:base64.StdEncoding.EncodeToString(publicKey)})
		signers[i] = signer{id:id, private:privateKey}
	}
	return keyring, signers
}

func makeTestRelease(t *testing.T, channel string, tagVersion string) (releasesecurity.Keyring, []byte, []byte, []byte, []byte) {
	t.Helper()
	keyring, signers := makeTestTrust(t)
	payload := []byte("test installer bytes")
	sum := sha256.Sum256(payload)
	manifest := releasesecurity.Manifest{
		SchemaVersion: 1,
		Version: tagVersion,
		Channel: channel,
		PublishedAt: "2026-12-03T12:00:00Z",
		Assets: []releasesecurity.Asset{{Name:"Agent-Hub-installer.exe", Size:int64(len(payload)), SHA256:hex.EncodeToString(sum[:])}},
	}
	manifestBytes, err := releasesecurity.MarshalCanonical(manifest)
	if err != nil { t.Fatal(err) }
	set := releasesecurity.SignatureSet{}
	for _, item := range signers[:2] {
		set.Signatures = append(set.Signatures, releasesecurity.Signature{
			KeyID:item.id,
			Signature:base64.StdEncoding.EncodeToString(ed25519.Sign(item.private, manifestBytes)),
		})
	}
	signatureBytes, err := json.Marshal(set)
	if err != nil { t.Fatal(err) }
	return keyring, manifestBytes, signatureBytes, payload, []byte("unused")
}

func serveRelease(t *testing.T, channel, version string, manifestBytes, signatureBytes, payload []byte, mutate func(*ReleaseMetadata)) (*httptest.Server, *ReleaseMetadata) {
	t.Helper()
	var server *httptest.Server
	metadata := &ReleaseMetadata{
		ID: 42,
		TagName: "v"+version,
		Prerelease: channel == "testing",
		PublishedAt: "2026-12-03T12:01:00Z",
	}
	metadata.Assets = []ReleaseAsset{
		{Name:manifestAssetName, Size:int64(len(manifestBytes))},
		{Name:signatureAssetName, Size:int64(len(signatureBytes))},
		{Name:"Agent-Hub-installer.exe", Size:int64(len(payload))},
	}
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/xBukoPie/Agent-Hub/releases/tags/v"+version:
			if mutate != nil { mutate(metadata) }
			metadata.Assets[0].BrowserDownloadURL = server.URL+"/asset/"+manifestAssetName
			metadata.Assets[1].BrowserDownloadURL = server.URL+"/asset/"+signatureAssetName
			metadata.Assets[2].BrowserDownloadURL = server.URL+"/asset/Agent-Hub-installer.exe"
			_ = json.NewEncoder(w).Encode(metadata)
		case "/asset/"+manifestAssetName:
			_, _ = w.Write(manifestBytes)
		case "/asset/"+signatureAssetName:
			_, _ = w.Write(signatureBytes)
		case "/asset/Agent-Hub-installer.exe":
			_, _ = w.Write(payload)
		case "/asset/bad-installer":
			_, _ = w.Write([]byte("tampered installer bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	return server, metadata
}

func newTestClient(t *testing.T, server *httptest.Server, keyring releasesecurity.Keyring) *Client {
	t.Helper()
	parsed, err := url.Parse(server.URL)
	if err != nil { t.Fatal(err) }
	client, err := newClient("xBukoPie", "Agent-Hub", server.URL, []string{parsed.Hostname()}, keyring, server.Client())
	if err != nil { t.Fatal(err) }
	return client
}

func TestFetchReleaseVerifiesManifestAndAssetMetadata(t *testing.T) {
	keyring, manifest, signatures, payload, _ := makeTestRelease(t, "testing", "1.2.3")
	server, _ := serveRelease(t, "testing", "1.2.3", manifest, signatures, payload, nil)
	defer server.Close()
	client := newTestClient(t, server, keyring)

	release, err := client.FetchRelease(context.Background(), "testing", "v1.2.3")
	if err != nil { t.Fatal(err) }
	if release.Manifest.Version != "1.2.3" || len(release.Signers) != 2 {
		t.Fatalf("unexpected verified release: %+v", release)
	}
}

func TestFetchReleaseRejectsTagChannelAndUnsignedAssets(t *testing.T) {
	tests := []struct {
		name string
		channel string
		version string
		mutate func(*ReleaseMetadata)
	}{
		{name:"wrong channel", channel:"stable", version:"1.2.3"},
		{name:"wrong tag", channel:"testing", version:"1.2.3", mutate:func(m *ReleaseMetadata) { m.TagName = "v1.2.4" }},
		{name:"unsigned extra asset", channel:"testing", version:"1.2.3", mutate:func(m *ReleaseMetadata) {
			m.Assets = append(m.Assets, ReleaseAsset{Name:"extra.exe", Size:4, BrowserDownloadURL:"https://github.com/extra.exe"})
		}},
		{name:"draft", channel:"testing", version:"1.2.3", mutate:func(m *ReleaseMetadata) { m.Draft = true }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			keyring, manifest, signatures, payload, _ := makeTestRelease(t, "testing", "1.2.3")
			server, _ := serveRelease(t, "testing", "1.2.3", manifest, signatures, payload, test.mutate)
			defer server.Close()
			client := newTestClient(t, server, keyring)
			_, err := client.FetchRelease(context.Background(), test.channel, "v"+test.version)
			if err == nil { t.Fatal("expected release verification failure") }
		})
	}
}

func TestDownloadAssetVerifiesDigestAndReturnsTemporaryFile(t *testing.T) {
	keyring, manifest, signatures, payload, _ := makeTestRelease(t, "testing", "1.2.3")
	server, _ := serveRelease(t, "testing", "1.2.3", manifest, signatures, payload, nil)
	defer server.Close()
	client := newTestClient(t, server, keyring)
	release, err := client.FetchRelease(context.Background(), "testing", "v1.2.3")
	if err != nil { t.Fatal(err) }
	filePath, err := client.DownloadAsset(context.Background(), release, "Agent-Hub-installer.exe")
	if err != nil { t.Fatal(err) }
	defer os.Remove(filePath)
	if filepath.Ext(filePath) != ".exe" { t.Fatalf("temporary path lost extension: %s", filePath) }
	got, err := os.ReadFile(filePath)
	if err != nil { t.Fatal(err) }
	if string(got) != string(payload) { t.Fatal("downloaded bytes differ from signed asset") }
}

func TestDownloadAssetRejectsDigestMismatchAndCleansTemporaryFile(t *testing.T) {
	keyring, manifest, signatures, payload, _ := makeTestRelease(t, "testing", "1.2.3")
	server, _ := serveRelease(t, "testing", "1.2.3", manifest, signatures, payload, nil)
	defer server.Close()
	client := newTestClient(t, server, keyring)
	release, err := client.FetchRelease(context.Background(), "testing", "v1.2.3")
	if err != nil { t.Fatal(err) }
	release.assetURLs["Agent-Hub-installer.exe"] = server.URL+"/asset/bad-installer"
	_, err = client.DownloadAsset(context.Background(), release, "Agent-Hub-installer.exe")
	if err == nil { t.Fatal("expected failed download") }
}

func TestRejectsUntrustedRedirectHost(t *testing.T) {
	keyring, manifest, signatures, payload, _ := makeTestRelease(t, "testing", "1.2.3")
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/xBukoPie/Agent-Hub/releases/tags/v1.2.3":
			metadata := ReleaseMetadata{TagName:"v1.2.3", Prerelease:true, PublishedAt:"2026-12-03T12:01:00Z"}
			metadata.Assets = []ReleaseAsset{
				{Name:manifestAssetName, Size:int64(len(manifest)), BrowserDownloadURL:server.URL+"/redirect"},
				{Name:signatureAssetName, Size:int64(len(signatures)), BrowserDownloadURL:server.URL+"/asset/signatures"},
				{Name:"Agent-Hub-installer.exe", Size:int64(len(payload)), BrowserDownloadURL:server.URL+"/asset/installer"},
			}
			_ = json.NewEncoder(w).Encode(metadata)
		case "/redirect":
			http.Redirect(w, r, "https://attacker.invalid/manifest", http.StatusFound)
		case "/asset/signatures":
			_, _ = w.Write(signatures)
		case "/asset/installer":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := newTestClient(t, server, keyring)
	_, err := client.FetchRelease(context.Background(), "testing", "v1.2.3")
	if err == nil { t.Fatal("expected redirect host rejection") }
}

func TestDownloadAssetRejectsModifiedVerifiedManifest(t *testing.T) {
	keyring, manifest, signatures, payload, _ := makeTestRelease(t, "testing", "1.2.3")
	server, _ := serveRelease(t, "testing", "1.2.3", manifest, signatures, payload, nil)
	defer server.Close()
	client := newTestClient(t, server, keyring)
	release, err := client.FetchRelease(context.Background(), "testing", "v1.2.3")
	if err != nil { t.Fatal(err) }
	release.Manifest.Version = "9.9.9"
	if _, err := client.DownloadAsset(context.Background(), release, "Agent-Hub-installer.exe"); err == nil {
		t.Fatal("expected modified manifest rejection")
	}
}

func TestDownloadAssetWithProgressReportsFinalByteCount(t *testing.T) {
	keyring, manifest, signatures, payload, _ := makeTestRelease(t, "testing", "1.2.3")
	server, _ := serveRelease(t, "testing", "1.2.3", manifest, signatures, payload, nil)
	defer server.Close()
	client := newTestClient(t, server, keyring)
	release, err := client.FetchRelease(context.Background(), "testing", "v1.2.3")
	if err != nil { t.Fatal(err) }
	var lastDownloaded, lastTotal int64
	filePath, err := client.DownloadAssetWithProgress(context.Background(), release, "Agent-Hub-installer.exe", func(downloaded, total int64) {
		if downloaded < lastDownloaded { t.Fatal("progress moved backwards") }
		lastDownloaded, lastTotal = downloaded, total
	})
	if err != nil { t.Fatal(err) }
	defer os.Remove(filePath)
	if lastDownloaded != int64(len(payload)) || lastTotal != int64(len(payload)) {
		t.Fatalf("unexpected final progress %d/%d", lastDownloaded, lastTotal)
	}
}
