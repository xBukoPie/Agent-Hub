package mediaasset

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrInvalidID = errors.New("invalid media asset ID")
	ErrNotFound  = errors.New("media asset not found")
	ErrTooLarge  = errors.New("media asset exceeds the configured size limit")
)

type Asset struct {
	ID           string    `json:"id"`
	OriginalName string    `json:"originalName"`
	MIMEType     string    `json:"mimeType"`
	Kind         string    `json:"kind"`
	SizeBytes    int64     `json:"sizeBytes"`
	SHA256       string    `json:"sha256"`
	CreatedAt    time.Time `json:"createdAt"`
}

type Store struct {
	root     string
	maxBytes int64
}

// Open creates a local asset store. maxBytes must be positive and applies to
// each imported file. Asset IDs are generated internally and never interpreted
// as caller-provided paths.
func Open(root string, maxBytes int64) (*Store, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("media asset storage directory is required")
	}
	if maxBytes <= 0 {
		return nil, errors.New("media asset maximum size must be positive")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve media asset directory: %w", err)
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return nil, fmt.Errorf("create media asset directory: %w", err)
	}
	if err := os.Chmod(absolute, 0o700); err != nil {
		return nil, fmt.Errorf("restrict media asset directory permissions: %w", err)
	}
	return &Store{root: absolute, maxBytes: maxBytes}, nil
}

// Import writes the original bytes without decoding or modifying them.
func (s *Store) Import(originalName, mimeType, kind string, data []byte) (Asset, error) {
	if s == nil || s.root == "" {
		return Asset{}, errors.New("media asset store is not initialized")
	}
	if len(data) == 0 {
		return Asset{}, errors.New("media asset cannot be empty")
	}
	if int64(len(data)) > s.maxBytes {
		return Asset{}, ErrTooLarge
	}
	originalName = strings.TrimSpace(originalName)
	mimeType = strings.TrimSpace(mimeType)
	kind = strings.TrimSpace(strings.ToLower(kind))
	if originalName == "" || mimeType == "" || kind == "" {
		return Asset{}, errors.New("media asset name, MIME type, and kind are required")
	}

	id, err := newAssetID()
	if err != nil {
		return Asset{}, err
	}
	digest := sha256.Sum256(data)
	asset := Asset{
		ID:           id,
		OriginalName: originalName,
		MIMEType:     mimeType,
		Kind:         kind,
		SizeBytes:    int64(len(data)),
		SHA256:       hex.EncodeToString(digest[:]),
		CreatedAt:    time.Now().UTC(),
	}

	if err := writeAtomic(s.dataPath(id), data); err != nil {
		return Asset{}, fmt.Errorf("write media asset bytes: %w", err)
	}
	metadata, err := json.Marshal(asset)
	if err != nil {
		_ = os.Remove(s.dataPath(id))
		return Asset{}, fmt.Errorf("encode media asset metadata: %w", err)
	}
	if err := writeAtomic(s.metadataPath(id), metadata); err != nil {
		_ = os.Remove(s.dataPath(id))
		return Asset{}, fmt.Errorf("write media asset metadata: %w", err)
	}
	return asset, nil
}

// Read returns the stored metadata and the exact original bytes.
func (s *Store) Read(id string) (Asset, []byte, error) {
	if s == nil || s.root == "" {
		return Asset{}, nil, errors.New("media asset store is not initialized")
	}
	if !validID(id) {
		return Asset{}, nil, ErrInvalidID
	}
	metadataBytes, err := os.ReadFile(s.metadataPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return Asset{}, nil, ErrNotFound
	}
	if err != nil {
		return Asset{}, nil, fmt.Errorf("read media asset metadata: %w", err)
	}
	var asset Asset
	if err := json.Unmarshal(metadataBytes, &asset); err != nil {
		return Asset{}, nil, fmt.Errorf("decode media asset metadata: %w", err)
	}
	if asset.ID != id || asset.SizeBytes < 0 || asset.SizeBytes > s.maxBytes {
		return Asset{}, nil, errors.New("media asset metadata is invalid")
	}
	file, err := os.Open(s.dataPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return Asset{}, nil, ErrNotFound
	}
	if err != nil {
		return Asset{}, nil, fmt.Errorf("open media asset bytes: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, s.maxBytes+1))
	if err != nil {
		return Asset{}, nil, fmt.Errorf("read media asset bytes: %w", err)
	}
	if int64(len(data)) != asset.SizeBytes || int64(len(data)) > s.maxBytes {
		return Asset{}, nil, errors.New("media asset size does not match its metadata")
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != asset.SHA256 {
		return Asset{}, nil, errors.New("media asset checksum does not match its metadata")
	}
	return asset, data, nil
}

// Delete removes an asset's bytes and metadata.
func (s *Store) Delete(id string) error {
	if s == nil || s.root == "" {
		return errors.New("media asset store is not initialized")
	}
	if !validID(id) {
		return ErrInvalidID
	}
	metadataPath := s.metadataPath(id)
	dataPath := s.dataPath(id)
	if _, err := os.Stat(metadataPath); errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("check media asset metadata: %w", err)
	}
	if err := os.Remove(dataPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove media asset bytes: %w", err)
	}
	if err := os.Remove(metadataPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove media asset metadata: %w", err)
	}
	return nil
}

func (s *Store) dataPath(id string) string {
	return filepath.Join(s.root, id+".asset")
}

func (s *Store) metadataPath(id string) string {
	return filepath.Join(s.root, id+".json")
}

func writeAtomic(destination string, data []byte) error {
	dir := filepath.Dir(destination)
	temp, err := os.CreateTemp(dir, ".asset-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempName, destination); err != nil {
		return err
	}
	return nil
}

func newAssetID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate media asset ID: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	decoded, err := hex.DecodeString(id)
	return err == nil && len(decoded) == 16 && strings.ToLower(id) == id
}
