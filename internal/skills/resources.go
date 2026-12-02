package skills

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const maxSkillResourceSize = 2 << 20

// Resource describes one inert file in a skill package. It does not include
// file contents; callers must explicitly request a resource to read it.
type Resource struct {
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	MediaType string `json:"mediaType"`
	IsText    bool   `json:"isText"`
}

// ResourceData contains one explicitly requested file. Text is returned as
// UTF-8; binary content is base64-encoded by the service layer.
type ResourceData struct {
	Path      string
	Bytes     []byte
	MediaType string
	IsText    bool
}

// ListSkillResources returns package files other than SKILL.md without reading
// their contents into the caller's context.
func ListSkillResources(root string) ([]Resource, error) {
	absoluteRoot, err := checkedSkillRoot(root)
	if err != nil {
		return nil, err
	}
	resources := make([]Resource, 0)
	err = filepath.WalkDir(absoluteRoot, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symbolic links are not allowed: %s", ErrUnsafeSkillPath, current)
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: package entries must be regular files: %s", ErrUnsafeSkillPath, current)
		}
		relative, err := filepath.Rel(absoluteRoot, current)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if relative == "SKILL.md" {
			return nil
		}
		mediaType := mediaTypeForPath(relative, nil)
		resources = append(resources, Resource{
			Path: relative, Size: info.Size(), MediaType: mediaType,
			IsText: strings.HasPrefix(mediaType, "text/") || mediaType == "application/json" || strings.HasSuffix(mediaType, "+json") || mediaType == "application/xml",
		})
		if len(resources) > maxSkillPackageFiles-1 {
			return fmt.Errorf("%w: too many resources", ErrInvalidSkillFile)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list skill resources: %w", err)
	}
	sort.Slice(resources, func(i, j int) bool { return resources[i].Path < resources[j].Path })
	return resources, nil
}

// ReadSkillResource reads exactly one package-relative file. It rejects path
// traversal, symbolic links, non-regular files, and resources over 2 MiB.
func ReadSkillResource(root, relativePath string) (ResourceData, error) {
	absoluteRoot, err := checkedSkillRoot(root)
	if err != nil {
		return ResourceData{}, err
	}
	if relativePath == "" || strings.ContainsAny(relativePath, "\\:\x00") || strings.HasPrefix(relativePath, "/") {
		return ResourceData{}, fmt.Errorf("%w: invalid resource path", ErrUnsafeSkillPath)
	}
	cleaned := path.Clean(relativePath)
	if cleaned == "." || cleaned != relativePath || cleaned == "SKILL.md" || strings.HasPrefix(cleaned, "../") {
		return ResourceData{}, fmt.Errorf("%w: invalid resource path", ErrUnsafeSkillPath)
	}
	parts := strings.Split(cleaned, "/")
	current := absoluteRoot
	for index, part := range parts {
		if part == "" || part == "." || part == ".." {
			return ResourceData{}, fmt.Errorf("%w: invalid resource path", ErrUnsafeSkillPath)
		}
		current = filepath.Join(current, filepath.FromSlash(part))
		info, err := os.Lstat(current)
		if err != nil {
			return ResourceData{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ResourceData{}, fmt.Errorf("%w: symbolic links are not allowed: %s", ErrUnsafeSkillPath, current)
		}
		if index < len(parts)-1 && !info.IsDir() {
			return ResourceData{}, fmt.Errorf("%w: resource parent is not a directory", ErrUnsafeSkillPath)
		}
		if index == len(parts)-1 && (!info.Mode().IsRegular() || info.Size() > maxSkillResourceSize) {
			return ResourceData{}, fmt.Errorf("%w: resource must be a regular file no larger than %d bytes", ErrInvalidSkillFile, maxSkillResourceSize)
		}
	}

	before, err := os.Lstat(current)
	if err != nil {
		return ResourceData{}, err
	}
	file, err := os.Open(current)
	if err != nil {
		return ResourceData{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return ResourceData{}, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return ResourceData{}, fmt.Errorf("%w: resource changed while opening", ErrUnsafeSkillPath)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSkillResourceSize+1))
	if err != nil {
		return ResourceData{}, err
	}
	if len(data) > maxSkillResourceSize {
		return ResourceData{}, fmt.Errorf("%w: resource exceeds %d bytes", ErrInvalidSkillFile, maxSkillResourceSize)
	}
	mediaType := mediaTypeForPath(cleaned, data)
	return ResourceData{
		Path: cleaned, Bytes: data, MediaType: mediaType, IsText: utf8.Valid(data),
	}, nil
}

func checkedSkillRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("%w: package root is required", ErrUnsafeSkillPath)
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(absoluteRoot)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", fmt.Errorf("%w: package root must be a real directory", ErrUnsafeSkillPath)
	}
	return absoluteRoot, nil
}

func mediaTypeForPath(name string, data []byte) string {
	if detected := mime.TypeByExtension(filepath.Ext(name)); detected != "" {
		return detected
	}
	if len(data) > 0 {
		return http.DetectContentType(data)
	}
	return "application/octet-stream"
}
