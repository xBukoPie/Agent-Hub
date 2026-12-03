package releasesecurity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type AssetFile struct {
	Name string
	Path string
}

// CreateManifest hashes the supplied regular files and returns canonical manifest
// JSON. Asset names are sorted so identical inputs produce deterministic ordering.
func CreateManifest(version, channel string, files []AssetFile, publishedAt time.Time) ([]byte, error) {
	if len(files) == 0 || len(files) > 20 {
		return nil, errors.New("asset count must be between 1 and 20")
	}
	if publishedAt.IsZero() {
		return nil, errors.New("published timestamp is required")
	}
	seen := make(map[string]struct{}, len(files))
	assets := make([]Asset, 0, len(files))
	for _, input := range files {
		if !assetNamePattern.MatchString(input.Name) || input.Name == "." || input.Name == ".." || strings.ContainsAny(input.Name, "/\\:") {
			return nil, fmt.Errorf("invalid asset filename %q", input.Name)
		}
		if _, duplicate := seen[input.Name]; duplicate {
			return nil, fmt.Errorf("duplicate asset filename %q", input.Name)
		}
		seen[input.Name] = struct{}{}
		if strings.TrimSpace(input.Path) == "" {
			return nil, fmt.Errorf("asset %q has no source path", input.Name)
		}
		info, err := os.Lstat(input.Path)
		if err != nil {
			return nil, fmt.Errorf("inspect asset %q: %w", input.Name, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("asset %q must be a regular file, not a symlink or directory", input.Name)
		}
		if info.Size() <= 0 || info.Size() > MaxAssetBytes {
			return nil, fmt.Errorf("asset %q size is outside the permitted range", input.Name)
		}
		file, err := os.Open(input.Path)
		if err != nil {
			return nil, fmt.Errorf("open asset %q: %w", input.Name, err)
		}
		hash := sha256.New()
		size, copyErr := io.Copy(hash, io.LimitReader(file, MaxAssetBytes+1))
		closeErr := file.Close()
		if copyErr != nil {
			return nil, fmt.Errorf("hash asset %q: %w", input.Name, copyErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close asset %q: %w", input.Name, closeErr)
		}
		if size != info.Size() || size <= 0 || size > MaxAssetBytes {
			return nil, fmt.Errorf("asset %q changed or exceeded the permitted size while hashing", input.Name)
		}
		assets = append(assets, Asset{Name:input.Name, Size:size, SHA256:hex.EncodeToString(hash.Sum(nil))})
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i].Name < assets[j].Name })
	manifest := Manifest{
		SchemaVersion:1,
		Version:version,
		Channel:channel,
		PublishedAt:publishedAt.UTC().Format(time.RFC3339),
		Assets:assets,
	}
	if err := validateManifest(manifest); err != nil {
		return nil, err
	}
	return json.Marshal(manifest)
}

// WriteNewFile writes data only when the destination does not already exist.
func WriteNewFile(path string, data []byte) error {
	file, err := os.OpenFile(filepath.Clean(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		_ = file.Close()
		if !ok { _ = os.Remove(path) }
	}()
	if _, err := file.Write(data); err != nil { return err }
	if err := file.Sync(); err != nil { return err }
	if err := file.Close(); err != nil { return err }
	ok = true
	return nil
}
