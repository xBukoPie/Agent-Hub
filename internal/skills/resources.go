package skills

import (
	"bytes"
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
	entryCount := 0
	fileCount := 0
	totalBytes := int64(0)
	err = filepath.WalkDir(absoluteRoot, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		entryCount++
		if entryCount > maxSkillPackageFiles*2 {
			return fmt.Errorf("%w: package exceeds %d filesystem entries", ErrInvalidSkillFile, maxSkillPackageFiles*2)
		}
		relativePath, err := filepath.Rel(absoluteRoot, current)
		if err != nil {
			return err
		}
		if depth := strings.Count(filepath.ToSlash(relativePath), "/"); depth > 32 {
			return fmt.Errorf("%w: package directory nesting exceeds 32 levels", ErrInvalidSkillFile)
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
		fileCount++
		if fileCount > maxSkillPackageFiles {
			return fmt.Errorf("%w: package exceeds %d files", ErrInvalidSkillFile, maxSkillPackageFiles)
		}
		if info.Size() < 0 || info.Size() > maxSkillPackageSize-totalBytes {
			return fmt.Errorf("%w: package exceeds %d bytes", ErrInvalidSkillFile, maxSkillPackageSize)
		}
		totalBytes += info.Size()

		relative := filepath.ToSlash(relativePath)
		if relative == "SKILL.md" {
			return nil
		}
		mediaType := mediaTypeForPath(relative, nil)
		resources = append(resources, Resource{
			Path: relative, Size: info.Size(), MediaType: mediaType,
			IsText: isTextMediaType(mediaType, nil),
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
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return ResourceData{}, fmt.Errorf("%w: invalid resource path", ErrUnsafeSkillPath)
		}
	}

	// Recheck the root identity and use rooted operations so path resolution
	// remains confined even if a directory is replaced during the read.
	rootBefore, err := os.Lstat(absoluteRoot)
	if err != nil {
		return ResourceData{}, err
	}
	if rootBefore.Mode()&os.ModeSymlink != 0 || !rootBefore.IsDir() {
		return ResourceData{}, fmt.Errorf("%w: package root must be a real directory", ErrUnsafeSkillPath)
	}
	packageRoot, err := os.OpenRoot(absoluteRoot)
	if err != nil {
		return ResourceData{}, err
	}
	defer packageRoot.Close()
	openedRoot, err := packageRoot.Stat(".")
	if err != nil {
		return ResourceData{}, err
	}
	if !openedRoot.IsDir() || !os.SameFile(rootBefore, openedRoot) {
		return ResourceData{}, fmt.Errorf("%w: package root changed while opening", ErrUnsafeSkillPath)
	}

	current := ""
	var before os.FileInfo
	for index, part := range parts {
		if current == "" {
			current = part
		} else {
			current = path.Join(current, part)
		}
		info, err := packageRoot.Lstat(current)
		if err != nil {
			return ResourceData{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ResourceData{}, fmt.Errorf("%w: symbolic links are not allowed: %s", ErrUnsafeSkillPath, current)
		}
		if index < len(parts)-1 && !info.IsDir() {
			return ResourceData{}, fmt.Errorf("%w: resource parent is not a directory", ErrUnsafeSkillPath)
		}
		if index == len(parts)-1 {
			if !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > maxSkillResourceSize {
				return ResourceData{}, fmt.Errorf("%w: resource must be a regular file no larger than %d bytes", ErrInvalidSkillFile, maxSkillResourceSize)
			}
			before = info
		}
	}

	file, err := packageRoot.Open(cleaned)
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
		Path: cleaned, Bytes: data, MediaType: mediaType,
		IsText: isTextMediaType(mediaType, data),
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

func isTextMediaType(mediaType string, data []byte) bool {
	parsed, _, err := mime.ParseMediaType(mediaType)
	if err != nil {
		return false
	}
	isText := strings.HasPrefix(parsed, "text/") ||
		parsed == "application/json" ||
		parsed == "application/xml" ||
		parsed == "application/javascript" ||
		parsed == "application/yaml" ||
		parsed == "application/x-yaml" ||
		parsed == "application/x-sh" ||
		parsed == "application/x-python" ||
		parsed == "application/x-perl" ||
		parsed == "application/x-ruby" ||
		parsed == "application/toml" ||
		parsed == "application/sql" ||
		strings.HasSuffix(parsed, "+json") ||
		strings.HasSuffix(parsed, "+xml")
	if !isText {
		return false
	}
	return data == nil || (utf8.Valid(data) && !bytes.Contains(data, []byte{0}))
}

func mediaTypeForPath(name string, data []byte) string {
	extension := strings.ToLower(filepath.Ext(name))
	// Go's system MIME database differs across operating systems and may not
	// include common developer-resource formats such as Markdown. Keep these
	// mappings deterministic so resource listings behave consistently.
	if known, ok := knownSkillResourceMediaTypes[extension]; ok {
		return known
	}
	if detected := mime.TypeByExtension(extension); detected != "" {
		return detected
	}
	if len(data) > 0 {
		return http.DetectContentType(data)
	}
	return "application/octet-stream"
}

var knownSkillResourceMediaTypes = map[string]string{
	".md":       "text/markdown; charset=utf-8",
	".markdown": "text/markdown; charset=utf-8",
	".mdown":    "text/markdown; charset=utf-8",
	".txt":      "text/plain; charset=utf-8",
	".text":     "text/plain; charset=utf-8",
	".rst":      "text/plain; charset=utf-8",
	".json":     "application/json",
	".jsonl":    "application/json",
	".yaml":     "application/yaml",
	".yml":      "application/yaml",
	".toml":     "application/toml",
	".xml":      "application/xml",
	".csv":      "text/csv; charset=utf-8",
	".html":     "text/html; charset=utf-8",
	".htm":      "text/html; charset=utf-8",
	".css":      "text/css; charset=utf-8",
	".js":       "text/javascript; charset=utf-8",
	".mjs":      "text/javascript; charset=utf-8",
	".cjs":      "text/javascript; charset=utf-8",
	".ts":       "text/typescript; charset=utf-8",
	".tsx":      "text/typescript; charset=utf-8",
	".jsx":      "text/javascript; charset=utf-8",
	".py":       "text/x-python; charset=utf-8",
	".sh":       "text/x-shellscript; charset=utf-8",
	".bash":     "text/x-shellscript; charset=utf-8",
	".ps1":      "text/plain; charset=utf-8",
	".go":       "text/plain; charset=utf-8",
	".rs":       "text/plain; charset=utf-8",
	".java":     "text/plain; charset=utf-8",
	".c":        "text/plain; charset=utf-8",
	".h":        "text/plain; charset=utf-8",
	".cpp":      "text/plain; charset=utf-8",
	".hpp":      "text/plain; charset=utf-8",
	".sql":      "application/sql",
	".svg":      "image/svg+xml",
}
