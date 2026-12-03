package knowledge

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// VaultTreeEntry is metadata for one immediate child of a Vault directory.
// It intentionally excludes file contents and non-Markdown files.
type VaultTreeEntry struct {
	Name         string    `json:"name"`
	RelativePath string    `json:"relativePath"`
	Kind         string    `json:"kind"`
	Size         int64     `json:"size"`
	ModifiedAt   time.Time `json:"modifiedAt"`
}

// ListVaultTree lists one directory level for the explicit scope picker.
// Directory aliases and symlinks are omitted rather than followed.
func ListVaultTree(root, relativeDir string) ([]VaultTreeEntry, error) {
	if strings.TrimSpace(relativeDir) == "" {
		relativeDir = "."
	}
	relative, err := NormalizeScope(relativeDir)
	if err != nil {
		return nil, err
	}
	canonicalRoot, err := resolveVaultRoot(root)
	if err != nil {
		return nil, err
	}
	target := canonicalRoot
	if relative != "." {
		target = filepath.Join(canonicalRoot, filepath.FromSlash(relative))
	}
	resolvedTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return nil, fmt.Errorf("resolve Vault directory: %w", err)
	}
	if !withinRoot(canonicalRoot, resolvedTarget) || !samePath(target, resolvedTarget) {
		return nil, ErrScopeDenied
	}
	info, err := os.Stat(resolvedTarget)
	if err != nil {
		return nil, fmt.Errorf("inspect Vault directory: %w", err)
	}
	if !info.IsDir() {
		return nil, errors.New("selected Vault path is not a directory")
	}

	entries, err := os.ReadDir(resolvedTarget)
	if err != nil {
		return nil, fmt.Errorf("list Vault directory: %w", err)
	}
	result := make([]VaultTreeEntry, 0, len(entries))
	for _, entry := range entries {
		child := filepath.Join(resolvedTarget, entry.Name())
		resolved, resolveErr := filepath.EvalSymlinks(child)
		if resolveErr != nil {
			if errors.Is(resolveErr, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("resolve Vault entry: %w", resolveErr)
		}
		if !withinRoot(canonicalRoot, resolved) || !samePath(child, resolved) {
			continue
		}
		childInfo, statErr := os.Stat(resolved)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("inspect Vault entry: %w", statErr)
		}
		kind := ""
		if childInfo.IsDir() {
			kind = "directory"
		} else if childInfo.Mode().IsRegular() && strings.EqualFold(filepath.Ext(entry.Name()), ".md") {
			kind = "markdown"
		} else {
			continue
		}
		relativePath := entry.Name()
		if relative != "." {
			relativePath = filepath.ToSlash(filepath.Join(filepath.FromSlash(relative), entry.Name()))
		}
		result = append(result, VaultTreeEntry{
			Name: entry.Name(), RelativePath: relativePath, Kind: kind,
			Size: childInfo.Size(), ModifiedAt: childInfo.ModTime().UTC(),
		})
	}
	return result, nil
}
