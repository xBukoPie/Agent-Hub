package releaseclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/releasesecurity"
)

const (
	defaultAPIBase = "https://api.github.com"
	manifestAssetName = "release-manifest.json"
	signatureAssetName = "release-manifest.signatures.json"
	maxReleaseMetadataBytes = 2 << 20
	maxReleaseListBytes = 8 << 20
)

var releaseTagPattern = regexp.MustCompile(`^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)

type Client struct {
	owner string
	repository string
	apiBase *url.URL
	allowedHosts map[string]struct{}
	httpClient *http.Client
	keyring releasesecurity.Keyring
}

type ReleaseAsset struct {
	Name string `json:"name"`
	Size int64 `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type ReleaseMetadata struct {
	ID int64 `json:"id"`
	TagName string `json:"tag_name"`
	Draft bool `json:"draft"`
	Body string `json:"body"`
	Prerelease bool `json:"prerelease"`
	PublishedAt string `json:"published_at"`
	Assets []ReleaseAsset `json:"assets"`
}

type VerifiedRelease struct {
	Metadata ReleaseMetadata
	Manifest releasesecurity.Manifest
	Signers []string
	ManifestBytes []byte
	SignatureBytes []byte

	assetURLs map[string]string
	verifiedManifestHash [32]byte
}

func NewGitHubClient(keyring releasesecurity.Keyring) (*Client, error) {
	return newClient("xBukoPie", "Agent-Hub", defaultAPIBase, []string{
		"api.github.com",
		"github.com",
		"objects.githubusercontent.com",
		"release-assets.githubusercontent.com",
		"github-releases.githubusercontent.com",
	}, keyring, &http.Client{})
}

func newClient(owner, repository, apiBase string, allowedHosts []string, keyring releasesecurity.Keyring, httpClient *http.Client) (*Client, error) {
	if owner == "" || repository == "" {
		return nil, errors.New("GitHub owner and repository are required")
	}
	base, err := url.Parse(apiBase)
	if err != nil || base.Host == "" || base.User != nil || (base.Scheme != "https" && !isLoopbackHTTP(base)) {
		return nil, errors.New("release API base must be HTTPS")
	}
	if err := validateKeyringForClient(keyring); err != nil {
		return nil, err
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	hosts := make(map[string]struct{}, len(allowedHosts)+1)
	for _, host := range allowedHosts {
		host = strings.ToLower(strings.TrimSpace(host))
		if host != "" {
			hosts[host] = struct{}{}
		}
	}
	hosts[strings.ToLower(base.Hostname())] = struct{}{}

	// Preserve the caller's transport and timeout, but never its redirect policy.
	copyClient := *httpClient
	copyClient.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("release download exceeded the redirect limit")
		}
		if err := validateURL(request.URL, hosts); err != nil {
			return fmt.Errorf("blocked release redirect: %w", err)
		}
		return nil
	}
	return &Client{
		owner: owner,
		repository: repository,
		apiBase: base,
		allowedHosts: hosts,
		httpClient: &copyClient,
		keyring: keyring,
	}, nil
}

func validateKeyringForClient(keyring releasesecurity.Keyring) error {
	// VerifyManifest performs the full keyring validation before trusting a payload.
	// Keep construction side-effect free; malformed keyrings fail closed on fetch.
	if keyring.Epoch == 0 || len(keyring.Keys) != releasesecurity.RequiredActiveKeys {
		return errors.New("release client requires a valid three-key trust configuration")
	}
	return nil
}

// FetchLatest retrieves and verifies the newest release in the requested channel.
// A malformed newest release is returned as an error; the client does not silently
// fall back to an older package.
func (c *Client) FetchLatest(ctx context.Context, channel string) (VerifiedRelease, error) {
	if channel != "stable" && channel != "testing" {
		return VerifiedRelease{}, errors.New("release channel must be stable or testing")
	}
	var metadata ReleaseMetadata
	if channel == "stable" {
		if err := c.getJSON(ctx, c.apiURL("releases", "latest"), maxReleaseMetadataBytes, &metadata); err != nil {
			return VerifiedRelease{}, err
		}
	} else {
		var releases []ReleaseMetadata
		if err := c.getJSON(ctx, c.apiURL("releases")+"?per_page=100", maxReleaseListBytes, &releases); err != nil {
			return VerifiedRelease{}, err
		}
		candidates := make([]ReleaseMetadata, 0, len(releases))
		for _, release := range releases {
			if release.Prerelease && !release.Draft {
				candidates = append(candidates, release)
			}
		}
		if len(candidates) == 0 {
			return VerifiedRelease{}, errors.New("no published testing release was found")
		}
		var selected *ReleaseMetadata
		var selectedTime time.Time
		for i := range candidates {
			published, parseErr := time.Parse(time.RFC3339, candidates[i].PublishedAt)
			if parseErr != nil { continue }
			if selected == nil || published.After(selectedTime) {
				selected = &candidates[i]
				selectedTime = published
			}
		}
		if selected == nil {
			return VerifiedRelease{}, errors.New("testing releases have no valid publication timestamp")
		}
		metadata = *selected
	}
	return c.verifyMetadata(ctx, metadata, channel)
}

// FetchRelease retrieves a specific immutable GitHub release tag and verifies it.
func (c *Client) FetchRelease(ctx context.Context, channel, tag string) (VerifiedRelease, error) {
	if channel != "stable" && channel != "testing" {
		return VerifiedRelease{}, errors.New("release channel must be stable or testing")
	}
	if !releaseTagPattern.MatchString(tag) {
		return VerifiedRelease{}, errors.New("release tag is not a valid Agent Hub version tag")
	}
	var metadata ReleaseMetadata
	endpoint := c.apiURL("releases", "tags", tag)
	if err := c.getJSON(ctx, endpoint, maxReleaseMetadataBytes, &metadata); err != nil {
		return VerifiedRelease{}, err
	}
	return c.verifyMetadata(ctx, metadata, channel)
}

func (c *Client) verifyMetadata(ctx context.Context, metadata ReleaseMetadata, channel string) (VerifiedRelease, error) {
	if metadata.Draft {
		return VerifiedRelease{}, errors.New("draft releases cannot be installed")
	}
	if metadata.Prerelease != (channel == "testing") {
		return VerifiedRelease{}, errors.New("GitHub release prerelease flag does not match the requested channel")
	}
	if !releaseTagPattern.MatchString(metadata.TagName) {
		return VerifiedRelease{}, errors.New("GitHub release has an invalid version tag")
	}
	if _, err := time.Parse(time.RFC3339, metadata.PublishedAt); err != nil {
		return VerifiedRelease{}, errors.New("GitHub release has an invalid published_at timestamp")
	}

	if len(metadata.Assets) == 0 || len(metadata.Assets) > 22 {
		return VerifiedRelease{}, errors.New("GitHub release asset count is outside the permitted range")
	}
	assets := make(map[string]ReleaseAsset, len(metadata.Assets))
	for _, asset := range metadata.Assets {
		if asset.Name == "" || asset.Size <= 0 || asset.Size > releasesecurity.MaxAssetBytes {
			return VerifiedRelease{}, fmt.Errorf("GitHub release contains invalid asset metadata for %q", asset.Name)
		}
		if _, duplicate := assets[asset.Name]; duplicate {
			return VerifiedRelease{}, fmt.Errorf("GitHub release contains duplicate asset name %q", asset.Name)
		}
		parsed, err := url.Parse(asset.BrowserDownloadURL)
		if err != nil || validateURL(parsed, c.allowedHosts) != nil {
			return VerifiedRelease{}, fmt.Errorf("GitHub release asset %q has an untrusted download URL", asset.Name)
		}
		assets[asset.Name] = asset
	}
	manifestAsset, ok := assets[manifestAssetName]
	if !ok {
		return VerifiedRelease{}, errors.New("release is missing its signed manifest")
	}
	signatureAsset, ok := assets[signatureAssetName]
	if !ok {
		return VerifiedRelease{}, errors.New("release is missing its detached signature set")
	}

	manifestBytes, err := c.downloadSmall(ctx, manifestAsset, releasesecurity.MaxManifestBytes)
	if err != nil { return VerifiedRelease{}, fmt.Errorf("download release manifest: %w", err) }
	signatureBytes, err := c.downloadSmall(ctx, signatureAsset, releasesecurity.MaxSignatureBytes)
	if err != nil { return VerifiedRelease{}, fmt.Errorf("download release signatures: %w", err) }
	manifest, signers, err := releasesecurity.VerifyManifest(manifestBytes, signatureBytes, c.keyring)
	if err != nil { return VerifiedRelease{}, fmt.Errorf("release signature verification failed: %w", err) }
	if metadata.TagName != "v"+manifest.Version {
		return VerifiedRelease{}, errors.New("GitHub release tag does not match the signed manifest version")
	}
	if manifest.Channel != channel {
		return VerifiedRelease{}, errors.New("signed manifest channel does not match the requested channel")
	}

	assetURLs := make(map[string]string, len(manifest.Assets))
	signedNames := make(map[string]struct{}, len(manifest.Assets))
	for _, asset := range manifest.Assets {
		releaseAsset, exists := assets[asset.Name]
		if !exists {
			return VerifiedRelease{}, fmt.Errorf("signed asset %q is missing from GitHub release metadata", asset.Name)
		}
		if releaseAsset.Size != asset.Size {
			return VerifiedRelease{}, fmt.Errorf("GitHub asset size does not match signed manifest for %q", asset.Name)
		}
		assetURLs[asset.Name] = releaseAsset.BrowserDownloadURL
		signedNames[asset.Name] = struct{}{}
	}
	for name := range assets {
		if name == manifestAssetName || name == signatureAssetName { continue }
		if _, signed := signedNames[name]; !signed {
			return VerifiedRelease{}, fmt.Errorf("GitHub release contains unsigned payload asset %q", name)
		}
	}
	return VerifiedRelease{
		Metadata: metadata,
		Manifest: manifest,
		Signers: signers,
		ManifestBytes: append([]byte(nil), manifestBytes...),
		SignatureBytes: append([]byte(nil), signatureBytes...),
		assetURLs: assetURLs,
		verifiedManifestHash: sha256.Sum256(manifestBytes),
	}, nil
}

// DownloadAsset writes a manifest-authenticated asset to a temporary file.
// The returned file is complete and verified; the caller owns its cleanup.
func (c *Client) DownloadAsset(ctx context.Context, release VerifiedRelease, name string) (string, error) {
	return c.DownloadAssetWithProgress(ctx, release, name, nil)
}

// DownloadAssetWithProgress downloads a verified asset and reports monotonic byte progress.
func (c *Client) DownloadAssetWithProgress(ctx context.Context, release VerifiedRelease, name string, progress func(downloaded, total int64)) (string, error) {
	downloadCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	manifestBytes, err := releasesecurity.MarshalCanonical(release.Manifest)
	if err != nil || sha256.Sum256(manifestBytes) != release.verifiedManifestHash {
		return "", errors.New("verified release manifest was modified after signature validation")
	}
	var asset *releasesecurity.Asset
	for i := range release.Manifest.Assets {
		if release.Manifest.Assets[i].Name == name {
			asset = &release.Manifest.Assets[i]
			break
		}
	}
	if asset == nil {
		return "", errors.New("requested file is not listed in the verified release manifest")
	}
	downloadURL, ok := release.assetURLs[name]
	if !ok {
		return "", errors.New("verified release does not contain a trusted download URL for this asset")
	}
	parsed, err := url.Parse(downloadURL)
	if err != nil || validateURL(parsed, c.allowedHosts) != nil {
		return "", errors.New("release asset URL is not trusted")
	}
	ext := filepath.Ext(asset.Name)
	file, err := os.CreateTemp("", "agenthub-release-*"+ext)
	if err != nil { return "", fmt.Errorf("create temporary release file: %w", err) }
	filePath := file.Name()
	keep := false
	defer func() {
		_ = file.Close()
		if !keep { _ = os.Remove(filePath) }
	}()

	request, err := http.NewRequestWithContext(downloadCtx, http.MethodGet, downloadURL, nil)
	if err != nil { return "", err }
	request.Header.Set("User-Agent", "Agent-Hub-Updater")
	request.Header.Set("Accept", "application/octet-stream")
	response, err := c.httpClient.Do(request)
	if err != nil { return "", fmt.Errorf("download release asset: %w", err) }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download release asset returned HTTP %d", response.StatusCode)
	}
	written, err := copyWithProgress(file, io.LimitReader(response.Body, asset.Size+1), asset.Size, progress)
	if err != nil { return "", fmt.Errorf("write temporary release asset: %w", err) }
	if written != asset.Size {
		return "", fmt.Errorf("release asset size mismatch: expected %d bytes, received %d", asset.Size, written)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil { return "", err }
	if err := releasesecurity.VerifyAsset(file, *asset); err != nil {
		return "", fmt.Errorf("release asset verification failed: %w", err)
	}
	if err := file.Sync(); err != nil { return "", fmt.Errorf("flush verified release asset: %w", err) }
	if err := file.Close(); err != nil { return "", fmt.Errorf("close verified release asset: %w", err) }
	keep = true
	return filePath, nil
}

func (c *Client) downloadSmall(ctx context.Context, asset ReleaseAsset, limit int64) ([]byte, error) {
	downloadCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if asset.Size > limit {
		return nil, errors.New("metadata asset exceeds its size limit")
	}
	request, err := http.NewRequestWithContext(downloadCtx, http.MethodGet, asset.BrowserDownloadURL, nil)
	if err != nil { return nil, err }
	request.Header.Set("User-Agent", "Agent-Hub-Updater")
	request.Header.Set("Accept", "application/octet-stream")
	response, err := c.httpClient.Do(request)
	if err != nil { return nil, err }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("metadata download returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil { return nil, err }
	if int64(len(data)) != asset.Size || int64(len(data)) > limit {
		return nil, errors.New("metadata asset size does not match GitHub release metadata")
	}
	return data, nil
}

func (c *Client) getJSON(ctx context.Context, endpoint string, limit int64, target any) error {
	requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil { return err }
	request.Header.Set("User-Agent", "Agent-Hub-Updater")
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	response, err := c.httpClient.Do(request)
	if err != nil { return fmt.Errorf("retrieve GitHub release metadata: %w", err) }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub release metadata returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil { return err }
	if int64(len(data)) > limit { return errors.New("GitHub release metadata exceeded its size limit") }
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(target); err != nil { return fmt.Errorf("decode GitHub release metadata: %w", err) }
	if decoder.Decode(new(any)) != io.EOF { return errors.New("GitHub release metadata contains trailing JSON") }
	return nil
}

func (c *Client) apiURL(parts ...string) string {
	joined := path.Join(append([]string{c.apiBase.Path, "repos", c.owner, c.repository}, parts...)...)
	copy := *c.apiBase
	copy.Path = joined
	copy.RawPath = ""
	return copy.String()
}

func validateURL(target *url.URL, allowedHosts map[string]struct{}) error {
	if target == nil || target.User != nil || target.Hostname() == "" {
		return errors.New("invalid URL")
	}
	host := strings.ToLower(target.Hostname())
	if _, ok := allowedHosts[host]; !ok {
		return fmt.Errorf("host %q is not on the release allowlist", host)
	}
	if target.Scheme != "https" && !isLoopbackHTTP(target) {
		return errors.New("release URLs must use HTTPS")
	}
	if target.Port() != "" && !isLoopbackHTTP(target) {
		return errors.New("unexpected port in release URL")
	}
	return nil
}

func isLoopbackHTTP(target *url.URL) bool {
	if target == nil || target.Scheme != "http" {
		return false
	}
	host := strings.ToLower(target.Hostname())
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func copyWithProgress(dst io.Writer, src io.Reader, total int64, progress func(downloaded, total int64)) (int64, error) {
	buffer := make([]byte, 128*1024)
	var written int64
	for {
		count, readErr := src.Read(buffer)
		if count > 0 {
			n, writeErr := dst.Write(buffer[:count])
			written += int64(n)
			if progress != nil { progress(written, total) }
			if writeErr != nil { return written, writeErr }
			if n != count { return written, io.ErrShortWrite }
			if written > total { return written, errors.New("download exceeded the signed asset size") }
		}
		if readErr == io.EOF { return written, nil }
		if readErr != nil { return written, readErr }
	}
}
