package knowledge

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	slashpath "path"
)

var (
	ErrInvalidPath = errors.New("knowledge path must be a safe relative path")
	ErrScopeDenied = errors.New("knowledge path is outside the selected Project scopes")
	ErrNotMarkdown = errors.New("knowledge file must be a Markdown file")
	ErrNotRegularFile = errors.New("knowledge path is not a regular file")
	ErrFileTooLarge = errors.New("knowledge file exceeds the read limit")
	ErrTooManyFiles = errors.New("Vault contains more Markdown files than the browsing limit")
)

const (
	MaxMarkdownBytes = int64(2 * 1024 * 1024)
	MaxListedFiles   = 1000
)

type MarkdownFile struct {
	RelativePath string    `json:"relativePath"`
	Size         int64     `json:"size"`
	ModifiedAt   time.Time `json:"modifiedAt"`
}

// NormalizeScope converts an explicitly selected Vault-relative folder or note
// path to slash-separated form. "." explicitly means the Vault root; an empty
// scope list still grants no access.
func NormalizeScope(value string) (string, error) {
	return normalizeRelativePath(value, true)
}

// NormalizeRelativePath validates a Vault-relative file path. The Vault root
// itself is not a file and is therefore not accepted.
func NormalizeRelativePath(value string) (string, error) {
	return normalizeRelativePath(value, false)
}

func normalizeRelativePath(value string, allowRoot bool) (string, error) {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
	if value == "" || strings.ContainsRune(value, 0) || strings.HasPrefix(value, "/") || strings.HasPrefix(value, "~") {
		return "", ErrInvalidPath
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == ".." || strings.Contains(segment, ":") {
			return "", ErrInvalidPath
		}
	}
	cleaned := slashpath.Clean(value)
	if cleaned == "." {
		if allowRoot {
			return ".", nil
		}
		return "", ErrInvalidPath
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", ErrInvalidPath
	}
	return cleaned, nil
}

func normalizeScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, ErrScopeDenied
	}
	normalized := make([]string, 0, len(scopes))
	seen := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		value, err := NormalizeScope(scope)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	if len(normalized) == 0 {
		return nil, ErrScopeDenied
	}
	return normalized, nil
}

func scopeAllows(relativePath string, scopes []string) bool {
	for _, scope := range scopes {
		if scope == "." || pathEqualOrDescendant(relativePath, scope) {
			return true
		}
	}
	return false
}

func directoryMayContainScope(relativeDir string, scopes []string) bool {
	for _, scope := range scopes {
		if scope == "." || relativeDir == "" ||
			pathEqualOrDescendant(relativeDir, scope) || pathEqualOrDescendant(scope, relativeDir) {
			return true
		}
	}
	return false
}

func pathEqualOrDescendant(candidate, parent string) bool {
	if runtime.GOOS == "windows" {
		candidate, parent = strings.ToLower(candidate), strings.ToLower(parent)
	}
	return candidate == parent || strings.HasPrefix(candidate, parent+"/")
}

// ListMarkdown returns Markdown file metadata inside the explicitly supplied
// scopes. It does not read note bodies and does not follow directory symlinks.
func ListMarkdown(root string, scopes []string) ([]MarkdownFile, error) {
	normalizedScopes, err := normalizeScopes(scopes)
	if err != nil {
		return nil, err
	}
	canonicalRoot, err := resolveVaultRoot(root)
	if err != nil {
		return nil, err
	}

	files := make([]MarkdownFile, 0)
	err = filepath.WalkDir(canonicalRoot, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if current == canonicalRoot {
			return nil
		}

		relative, err := filepath.Rel(canonicalRoot, current)
		if err != nil {
			return fmt.Errorf("resolve Vault entry path: %w", err)
		}
		relative = filepath.ToSlash(relative)
		if !directoryMayContainScope(relative, normalizedScopes) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		resolved, err := filepath.EvalSymlinks(current)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("resolve Vault entry: %w", err)
		}
		if !withinRoot(canonicalRoot, resolved) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		info, err := os.Stat(resolved)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("inspect Vault entry: %w", err)
		}
		if info.IsDir() {
			// Do not recurse through directory aliases (symlinks or junctions).
			// This also prevents cycles and duplicate traversal.
			if !samePath(current, resolved) {
				return filepath.SkipDir
			}
			return nil
		}
		if !info.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(relative), ".md") {
			return nil
		}
		if !scopeAllows(relative, normalizedScopes) {
			return nil
		}
		if len(files) >= MaxListedFiles {
			return ErrTooManyFiles
		}
		files = append(files, MarkdownFile{
			RelativePath: relative,
			Size:         info.Size(),
			ModifiedAt:   info.ModTime().UTC(),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("browse Vault Markdown files: %w", err)
	}
	sort.Slice(files, func(i, j int) bool {
		return strings.ToLower(files[i].RelativePath) < strings.ToLower(files[j].RelativePath)
	})
	return files, nil
}

// ReadMarkdown reads one bounded Markdown note after rechecking the supplied
// Project scopes and resolving the file's canonical path within the Vault.
func ReadMarkdown(root, relativePath string, scopes []string) ([]byte, error) {
	normalizedScopes, err := normalizeScopes(scopes)
	if err != nil {
		return nil, err
	}
	relative, err := NormalizeRelativePath(relativePath)
	if err != nil {
		return nil, err
	}
	if !scopeAllows(relative, normalizedScopes) {
		return nil, ErrScopeDenied
	}
	if !strings.EqualFold(filepath.Ext(relative), ".md") {
		return nil, ErrNotMarkdown
	}

	canonicalRoot, err := resolveVaultRoot(root)
	if err != nil {
		return nil, err
	}
	candidate := filepath.Join(canonicalRoot, filepath.FromSlash(relative))
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return nil, fmt.Errorf("resolve Markdown note: %w", err)
	}
	if !withinRoot(canonicalRoot, resolved) {
		return nil, ErrScopeDenied
	}

	file, err := os.Open(resolved)
	if err != nil {
		return nil, fmt.Errorf("open Markdown note: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("inspect Markdown note: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, ErrNotRegularFile
	}
	if info.Size() > MaxMarkdownBytes {
		return nil, ErrFileTooLarge
	}
	content, err := io.ReadAll(io.LimitReader(file, MaxMarkdownBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Markdown note: %w", err)
	}
	if int64(len(content)) > MaxMarkdownBytes {
		return nil, ErrFileTooLarge
	}
	return content, nil
}

func resolveVaultRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", ErrInvalidPath
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve Vault root: %w", err)
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("resolve Vault root: %w", err)
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", fmt.Errorf("inspect Vault root: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("Vault root is not a directory")
	}
	return filepath.Clean(canonical), nil
}

func withinRoot(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	if err != nil || filepath.IsAbs(relative) {
		return false
	}
	if relative == "." {
		return true
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}
