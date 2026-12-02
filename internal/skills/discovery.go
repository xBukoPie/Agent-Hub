package skills

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var ErrUnsafeSkillPath = errors.New("unsafe skill path")

// DiscoverInstalledSkills scans <root>/global/<skill>/SKILL.md and
// <root>/agents/<agent-id>/<skill>/SKILL.md. It does not execute package files.
func DiscoverInstalledSkills(root string) ([]InstalledSkill, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, fmt.Errorf("%w: skills root is required", ErrUnsafeSkillPath)
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve skills root: %w", err)
	}
	info, err := os.Lstat(absoluteRoot)
	if errors.Is(err, os.ErrNotExist) {
		return []InstalledSkill{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect skills root: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("%w: skills root must be a real directory", ErrUnsafeSkillPath)
	}

	global, err := discoverSkillDirectory(filepath.Join(absoluteRoot, "global"), ScopeGlobal, "")
	if err != nil {
		return nil, err
	}
	agentRoot := filepath.Join(absoluteRoot, "agents")
	agentDirs, err := safeDirectories(agentRoot)
	if errors.Is(err, os.ErrNotExist) {
		agentDirs = nil
	} else if err != nil {
		return nil, err
	}

	all := append([]InstalledSkill{}, global...)
	for _, agentDir := range agentDirs {
		agentID := agentDir.Name()
		if !validPathSegment(agentID) {
			return nil, fmt.Errorf("%w: invalid agent directory %q", ErrUnsafeSkillPath, agentID)
		}
		local, err := discoverSkillDirectory(filepath.Join(agentRoot, agentID), ScopeAgent, agentID)
		if err != nil {
			return nil, err
		}
		all = append(all, local...)
	}

	sort.Slice(all, func(i, j int) bool {
		if all[i].Scope != all[j].Scope {
			// Keep shared skills first, followed by agent-specific skills.
			return all[i].Scope == ScopeGlobal
		}
		if all[i].AgentID != all[j].AgentID {
			return all[i].AgentID < all[j].AgentID
		}
		return all[i].Metadata.Name < all[j].Metadata.Name
	})
	return all, nil
}

func discoverSkillDirectory(parent string, scope Scope, agentID string) ([]InstalledSkill, error) {
	directories, err := safeDirectories(parent)
	if errors.Is(err, os.ErrNotExist) {
		return []InstalledSkill{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]InstalledSkill, 0, len(directories))
	for _, directory := range directories {
		name := directory.Name()
		if !skillNamePattern.MatchString(name) || len(name) > 64 {
			return nil, fmt.Errorf("%w: invalid skill directory name %q", ErrUnsafeSkillPath, name)
		}
		packageRoot := filepath.Join(parent, name)
		skillFile := filepath.Join(packageRoot, "SKILL.md")
		metadata, err := readSkillMetadataFile(skillFile, name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("load skill %q: %w", name, err)
		}
		absolutePackageRoot, err := filepath.Abs(packageRoot)
		if err != nil {
			return nil, fmt.Errorf("resolve skill path: %w", err)
		}
		skill := InstalledSkill{
			Metadata: metadata,
			Scope: scope,
			AgentID: agentID,
			Root: absolutePackageRoot,
			Source: "local",
			Trust: TrustUnreviewed,
		}
		if err := skill.Validate(); err != nil {
			return nil, err
		}
		result = append(result, skill)
	}
	return result, nil
}

func safeDirectories(path string) ([]os.DirEntry, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("%w: %s must be a real directory", ErrUnsafeSkillPath, path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, fmt.Errorf("read skill directory %s: %w", path, err)
	}
	var directories []os.DirEntry
	for _, entry := range entries {
		entryInfo, err := os.Lstat(filepath.Join(path, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("inspect %s: %w", filepath.Join(path, entry.Name()), err)
		}
		if entryInfo.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: symbolic links are not allowed: %s", ErrUnsafeSkillPath, filepath.Join(path, entry.Name()))
		}
		if entryInfo.IsDir() {
			directories = append(directories, entry)
		}
	}
	return directories, nil
}

func readSkillMetadataFile(path, directoryName string) (Metadata, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return Metadata{}, err
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.Mode().IsRegular() {
		return Metadata{}, fmt.Errorf("%w: %s must be a regular file", ErrUnsafeSkillPath, path)
	}
	file, err := os.Open(path)
	if err != nil {
		return Metadata{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return Metadata{}, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return Metadata{}, fmt.Errorf("%w: file changed while opening: %s", ErrUnsafeSkillPath, path)
	}

	reader := bufio.NewReaderSize(file, 4096)
	var frontmatter bytes.Buffer
	lineNumber := 0
	for {
		line, readErr := reader.ReadSlice('\n')
		if frontmatter.Len()+len(line) > maxFrontmatterSize {
			return Metadata{}, fmt.Errorf("%w: frontmatter exceeds %d bytes", ErrInvalidSkillFile, maxFrontmatterSize)
		}
		marker := strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
		if lineNumber == 0 && marker != "---" {
			return Metadata{}, fmt.Errorf("%w: YAML frontmatter must start with ---", ErrInvalidSkillFile)
		}
		_, _ = frontmatter.Write(line)
		lineNumber++
		if lineNumber > 1 && marker == "---" {
			break
		}
		if readErr != nil && readErr != bufio.ErrBufferFull {
			return Metadata{}, fmt.Errorf("%w: YAML frontmatter has no closing ---", ErrInvalidSkillFile)
		}
	}

	metadata, _, err := ParseSkillFile(frontmatter.Bytes(), directoryName)
	return metadata, err
}

func validPathSegment(value string) bool {
	return value != "" && value != "." && value != ".." &&
		!strings.ContainsAny(value, `/\\:`) && filepath.Base(value) == value
}
