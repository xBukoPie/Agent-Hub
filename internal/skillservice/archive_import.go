package skillservice

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

const (
	maxSkillArchiveBytes = 25 << 20
	maxSkillArchiveFiles = 512
	maxSkillArchiveSize  = 20 << 20
)

// ImportSkillFromZIP extracts a user-selected ZIP into a temporary directory,
// validates the package, then installs it through the same trusted local flow.
func (s *Service) ImportSkillFromZIP(archivePath string, scope skills.Scope, agentID string) (skills.InstalledSkill, error) {
	archivePath = strings.TrimSpace(archivePath)
	if archivePath == "" {
		return skills.InstalledSkill{}, errors.New("ZIP archive path is required")
	}
	info, err := os.Lstat(archivePath)
	if err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("inspect ZIP archive: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxSkillArchiveBytes {
		return skills.InstalledSkill{}, fmt.Errorf("%w: ZIP archive must be a regular file no larger than 25 MiB", skills.ErrInvalidSkillFile)
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("open ZIP archive: %w", err)
	}
	defer archive.Close()
	tempRoot, err := os.MkdirTemp("", "agent-hub-skill-zip-*")
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	defer os.RemoveAll(tempRoot)
	packageRoot, err := extractSkillArchive(&archive.Reader, tempRoot)
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	metadata, _, _, err := skills.LoadSkillPackage(packageRoot, "")
	if err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("validate ZIP skill package: %w", err)
	}
	normalizedParent, err := os.MkdirTemp("", "agent-hub-skill-normalized-*")
	if err != nil { return skills.InstalledSkill{}, err }
	defer os.RemoveAll(normalizedParent)
	normalizedRoot := filepath.Join(normalizedParent, metadata.Name)
	if err := os.Mkdir(normalizedRoot, 0o700); err != nil { return skills.InstalledSkill{}, err }
	if err := copySkillDirectory(packageRoot, normalizedRoot); err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("stage normalized ZIP package: %w", err)
	}
	item, err := s.installSkillFromDirectory(normalizedRoot, scope, agentID, "zip")
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	return item, nil
}

// ImportSkillFromGitHub imports a public GitHub repository archive. Private
// repositories are intentionally unsupported until Agent Hub's own GitHub
// authorization and repository-scope controls are integrated.
func (s *Service) ImportSkillFromGitHub(repositoryURL, ref string, scope skills.Scope, agentID string) (skills.InstalledSkill, error) {
	owner, repository, err := parsePublicGitHubRepository(repositoryURL)
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = "HEAD"
	}
	if strings.Contains(ref, "..") || strings.HasPrefix(ref, "/") || strings.ContainsAny(ref, "\\?#") || len(ref) > 200 {
		return skills.InstalledSkill{}, errors.New("invalid GitHub ref")
	}
	archiveURL := "https://codeload.github.com/" + owner + "/" + repository + "/zip/" + url.PathEscape(ref)
	request, err := http.NewRequest(http.MethodGet, archiveURL, nil)
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	request.Header.Set("Accept", "application/zip")
	request.Header.Set("User-Agent", "Agent-Hub-Skill-Importer")
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 || req.URL.Scheme != "https" || req.URL.Hostname() != "codeload.github.com" || (req.URL.Port() != "" && req.URL.Port() != "443") {
				return errors.New("GitHub archive redirected to an unsupported destination")
			}
			return nil
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("download GitHub skill archive: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return skills.InstalledSkill{}, fmt.Errorf("GitHub archive download returned HTTP %d; check that the repository and ref are public and valid", response.StatusCode)
	}
	if response.ContentLength > maxSkillArchiveBytes {
		return skills.InstalledSkill{}, fmt.Errorf("%w: GitHub archive exceeds 25 MiB", skills.ErrInvalidSkillFile)
	}
	tempFile, err := os.CreateTemp("", "agent-hub-github-skill-*.zip")
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)
	written, copyErr := io.Copy(tempFile, io.LimitReader(response.Body, maxSkillArchiveBytes+1))
	closeErr := tempFile.Close()
	if copyErr != nil {
		return skills.InstalledSkill{}, copyErr
	}
	if closeErr != nil {
		return skills.InstalledSkill{}, closeErr
	}
	if written <= 0 || written > maxSkillArchiveBytes {
		return skills.InstalledSkill{}, fmt.Errorf("%w: GitHub archive exceeds download limit", skills.ErrInvalidSkillFile)
	}
	item, err := s.ImportSkillFromZIP(tempPath, scope, agentID)
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	// Source is descriptive provenance only; it never grants repository access.
	source := "github:" + owner + "/" + repository + "@" + ref
	if err := s.setInstalledSkillSource(item, source); err != nil {
		return skills.InstalledSkill{}, err
	}
	item.Source = source
	item.Revision = ref
	return item, nil
}

func parsePublicGitHubRepository(raw string) (string, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() != "github.com" || parsed.User != nil || parsed.Port() != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", errors.New("enter a public GitHub repository URL such as https://github.com/owner/repository")
	}
	parts := strings.Split(strings.Trim(parsed.EscapedPath(), "/"), "/")
	if len(parts) != 2 {
		return "", "", errors.New("GitHub URL must point directly to a repository, not a subfolder or file")
	}
	for _, part := range parts {
		decoded, decodeErr := url.PathUnescape(part)
		if decodeErr != nil || !validGitHubPathSegment(decoded) {
			return "", "", errors.New("invalid GitHub repository URL")
		}
	}
	owner, _ := url.PathUnescape(parts[0])
	repository, _ := url.PathUnescape(parts[1])
	repository = strings.TrimSuffix(repository, ".git")
	if owner == "" || repository == "" {
		return "", "", errors.New("invalid GitHub repository URL")
	}
	return owner, repository, nil
}

func extractSkillArchive(reader *zip.Reader, destination string) (string, error) {
	if len(reader.File) == 0 || len(reader.File) > maxSkillArchiveFiles {
		return "", fmt.Errorf("%w: ZIP must contain 1-%d entries", skills.ErrInvalidSkillFile, maxSkillArchiveFiles)
	}
	seen := make(map[string]struct{}, len(reader.File))
	var total uint64
	for _, entry := range reader.File {
		name := entry.Name
		if !validZIPEntryName(name) {
			return "", fmt.Errorf("%w: unsafe ZIP entry path", skills.ErrUnsafeSkillPath)
		}
		clean := path.Clean(name)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || clean != strings.TrimSuffix(name, "/") {
			return "", fmt.Errorf("%w: ZIP entry escapes or ambiguously names a path", skills.ErrUnsafeSkillPath)
		}
		if strings.Count(clean, "/") > 32 {
			return "", fmt.Errorf("%w: ZIP directory nesting exceeds 32 levels", skills.ErrInvalidSkillFile)
		}
		if _, duplicate := seen[strings.ToLower(clean)]; duplicate {
			return "", fmt.Errorf("%w: duplicate ZIP entry %q", skills.ErrInvalidSkillFile, clean)
		}
		seen[clean] = struct{}{}
		mode := entry.Mode()
		if mode&os.ModeSymlink != 0 || (!mode.IsRegular() && !mode.IsDir()) {
			return "", fmt.Errorf("%w: ZIP contains a link or special file", skills.ErrUnsafeSkillPath)
		}
		if entry.UncompressedSize64 > maxSkillArchiveSize-total {
			return "", fmt.Errorf("%w: ZIP expands beyond 20 MiB", skills.ErrInvalidSkillFile)
		}
		total += entry.UncompressedSize64
	}
	var extractedBytes uint64
	for _, entry := range reader.File {
		clean := path.Clean(entry.Name)
		target := filepath.Join(destination, filepath.FromSlash(clean))
		if !strings.HasPrefix(target, destination+string(filepath.Separator)) {
			return "", fmt.Errorf("%w: ZIP entry escapes extraction directory", skills.ErrUnsafeSkillPath)
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return "", err
		}
		input, err := entry.Open()
		if err != nil {
			return "", err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = input.Close()
			return "", err
		}
		remaining := uint64(maxSkillArchiveSize) - extractedBytes
		written, copyErr := io.Copy(output, io.LimitReader(input, int64(remaining+1)))
		inputErr := input.Close()
		outputErr := output.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if inputErr != nil {
			return "", inputErr
		}
		if outputErr != nil {
			return "", outputErr
		}
		extractedBytes += uint64(written)
		if extractedBytes > maxSkillArchiveSize {
			return "", fmt.Errorf("%w: ZIP expands beyond 20 MiB", skills.ErrInvalidSkillFile)
		}
	}
	// GitHub ZIPs normally contain one wrapper directory. Accept either that
	// shape or a package whose SKILL.md is at the archive root.
	root := destination
	if _, err := os.Stat(filepath.Join(root, "SKILL.md")); err != nil {
		entries, readErr := os.ReadDir(destination)
		if readErr != nil {
			return "", readErr
		}
		if len(entries) != 1 || !entries[0].IsDir() {
			return "", fmt.Errorf("%w: ZIP must contain one skill package directory or a root SKILL.md", skills.ErrInvalidSkillFile)
		}
		root = filepath.Join(destination, entries[0].Name())
	}
	if _, err := os.Stat(filepath.Join(root, "SKILL.md")); err != nil {
		return "", fmt.Errorf("%w: ZIP does not contain SKILL.md", skills.ErrInvalidSkillFile)
	}
	return root, nil
}

func validGitHubPathSegment(value string) bool {
	if value == "" || value == "." || value == ".." { return false }
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' { continue }
		return false
	}
	return true
}

func validZIPEntryName(name string) bool {
	if name == "" || strings.Contains(name, "\\") || strings.HasPrefix(name, "/") || strings.Contains(name, ":") { return false }
	trimmed := strings.TrimSuffix(name, "/")
	for _, segment := range strings.Split(trimmed, "/") {
		if segment == "" || strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ") { return false }
		base := strings.ToUpper(strings.SplitN(segment, ".", 2)[0])
		switch base {
		case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
			return false
		}
	}
	return true
}
