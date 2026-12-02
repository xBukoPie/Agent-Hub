package skillservice

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

// InstallSkillFromDirectory copies a user-selected local skill package into
// Agent Hub's managed skill store. Installation never executes package files;
// every installed package starts unreviewed and must pass the normal review flow.
func (s *Service) InstallSkillFromDirectory(sourcePath string, scope skills.Scope, agentID string) (skills.InstalledSkill, error) {
	return s.installSkillFromDirectory(sourcePath, scope, agentID, "local")
}

func (s *Service) installSkillFromDirectory(sourcePath string, scope skills.Scope, agentID, sourceLabel string) (skills.InstalledSkill, error) {
	sourcePath = strings.TrimSpace(sourcePath)
	if sourcePath == "" {
		return skills.InstalledSkill{}, errors.New("source directory is required")
	}
	if scope != skills.ScopeGlobal && scope != skills.ScopeAgent {
		return skills.InstalledSkill{}, skills.ErrInvalidScope
	}
	if scope == skills.ScopeAgent {
		if err := skills.ValidateAgentID(agentID); err != nil {
			return skills.InstalledSkill{}, err
		}
	} else if strings.TrimSpace(agentID) != "" {
		return skills.InstalledSkill{}, errors.New("global skill installation cannot specify an agent ID")
	}

	source, err := filepath.Abs(sourcePath)
	if err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("resolve source directory: %w", err)
	}
	sourceInfo, err := os.Lstat(source)
	if err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("inspect source directory: %w", err)
	}
	if sourceInfo.Mode()&os.ModeSymlink != 0 || !sourceInfo.IsDir() {
		return skills.InstalledSkill{}, fmt.Errorf("%w: source must be a real directory", skills.ErrUnsafeSkillPath)
	}
	name := filepath.Base(source)
	metadata, _, sourceChecksum, err := skills.LoadSkillPackage(source, name)
	if err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("validate source skill package: %w", err)
	}

	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	if !s.ready {
		return skills.InstalledSkill{}, errors.New("skill service is not ready")
	}
	root, err := filepath.Abs(s.root)
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	// Never import from inside the managed store: that can cause recursive or
	// self-overwriting copies and makes provenance ambiguous.
	relativeSource, sourceRelErr := filepath.Rel(root, source)
	relativeRoot, rootRelErr := filepath.Rel(source, root)
	sourceInsideStore := sourceRelErr == nil && (relativeSource == "." || (relativeSource != ".." && !strings.HasPrefix(relativeSource, ".."+string(filepath.Separator))))
	sourceContainsStore := rootRelErr == nil && (relativeRoot == "." || (relativeRoot != ".." && !strings.HasPrefix(relativeRoot, ".."+string(filepath.Separator))))
	if sourceInsideStore || sourceContainsStore {
		return skills.InstalledSkill{}, fmt.Errorf("%w: source must be separate from the managed skill store", skills.ErrUnsafeSkillPath)
	}

	targetParent := filepath.Join(root, "global")
	if scope == skills.ScopeAgent {
		targetParent = filepath.Join(root, "agents", agentID)
	}
	if err := os.MkdirAll(targetParent, 0o700); err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("create skill installation directory: %w", err)
	}
	if err := verifyRealDirectoryPath(root, targetParent); err != nil {
		return skills.InstalledSkill{}, err
	}
	target := filepath.Join(targetParent, name)
	if _, err := os.Lstat(target); err == nil {
		return skills.InstalledSkill{}, fmt.Errorf("skill %q is already installed in this scope", name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return skills.InstalledSkill{}, fmt.Errorf("inspect installation target: %w", err)
	}

	registry, err := s.store.LoadRegistry()
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	for _, installed := range registry.Skills {
		if installed.Scope == scope && installed.AgentID == agentID && installed.Metadata.Name == name {
			return skills.InstalledSkill{}, fmt.Errorf("skill %q is already registered in this scope", name)
		}
	}

	staging, err := os.MkdirTemp(targetParent, ".skill-install-*")
	if err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("create staging directory: %w", err)
	}
	defer os.RemoveAll(staging)
	if err := copySkillDirectory(source, staging); err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("copy skill package: %w", err)
	}
	stagedMetadata, _, stagedChecksum, err := skills.LoadSkillPackage(staging, name)
	if err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("verify staged skill package: %w", err)
	}
	if stagedChecksum != sourceChecksum || !reflect.DeepEqual(stagedMetadata, metadata) {
		return skills.InstalledSkill{}, errors.New("source skill package changed during installation; nothing was installed")
	}
	if err := os.Rename(staging, target); err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("finalize skill installation: %w", err)
	}

	installedMetadata, _, installedChecksum, err := skills.LoadSkillPackage(target, name)
	if err != nil || installedChecksum != sourceChecksum || !reflect.DeepEqual(installedMetadata, metadata) {
		_ = os.RemoveAll(target)
		if err != nil {
			return skills.InstalledSkill{}, fmt.Errorf("verify installed skill package: %w", err)
		}
		return skills.InstalledSkill{}, errors.New("installed skill package failed integrity verification")
	}
	item := skills.InstalledSkill{
		Metadata: installedMetadata, Scope: scope, AgentID: agentID,
		Root: target, Source: sourceLabel, Checksum: "", Trust: skills.TrustUnreviewed,
		InstalledAt: time.Now().UTC(),
	}
	registry.Skills = append(registry.Skills, item)
	if err := s.store.SaveRegistry(registry); err != nil {
		_ = os.RemoveAll(target)
		return skills.InstalledSkill{}, fmt.Errorf("register installed skill: %w", err)
	}
	s.mu.Lock()
	s.registry = registry
	s.mu.Unlock()
	return item, nil
}

// copySkillDirectory copies only regular files and directories. It rejects
// links and special files, bounds the copy independently, and never executes
// or interprets copied content.
func copySkillDirectory(source, destination string) error {
	const maxFiles = 512
	const maxBytes = 20 << 20
	const maxEntries = maxFiles * 2
	fileCount, entryCount := 0, 0
	var total int64
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		entryCount++
		if entryCount > maxEntries {
			return fmt.Errorf("%w: package has too many filesystem entries", skills.ErrInvalidSkillFile)
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if depth := strings.Count(filepath.ToSlash(relative), "/"); depth > 32 {
			return fmt.Errorf("%w: package directory nesting exceeds 32 levels", skills.ErrInvalidSkillFile)
		}
		if relative == "." {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symbolic links are not allowed", skills.ErrUnsafeSkillPath)
		}
		target := filepath.Join(destination, relative)
		if info.IsDir() {
			return os.Mkdir(target, 0o700)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: package contains a non-regular file", skills.ErrUnsafeSkillPath)
		}
		fileCount++
		if fileCount > maxFiles || info.Size() < 0 || info.Size() > maxBytes-total {
			return fmt.Errorf("%w: package exceeds installation limits", skills.ErrInvalidSkillFile)
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		opened, err := input.Stat()
		if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
			_ = input.Close()
			if err != nil {
				return err
			}
			return fmt.Errorf("%w: source file changed while opening", skills.ErrUnsafeSkillPath)
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = input.Close()
			return err
		}
		written, copyErr := io.Copy(output, io.LimitReader(input, maxBytes-total+1))
		inputErr := input.Close()
		outputErr := output.Close()
		if copyErr != nil {
			return copyErr
		}
		if inputErr != nil {
			return inputErr
		}
		if outputErr != nil {
			return outputErr
		}
		total += written
		if total > maxBytes {
			return fmt.Errorf("%w: package exceeds installation size limit", skills.ErrInvalidSkillFile)
		}
		return nil
	})
}


// verifyRealDirectoryPath checks every managed-store component after creation
// so an existing symlink cannot redirect an installation outside the store.
func verifyRealDirectoryPath(root, target string) error {
	relative, err := filepath.Rel(root, target)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%w: installation directory escapes managed store", skills.ErrUnsafeSkillPath)
	}
	current := root
	paths := []string{root}
	if relative != "." {
		for _, segment := range strings.Split(relative, string(filepath.Separator)) {
			current = filepath.Join(current, segment)
			paths = append(paths, current)
		}
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("inspect managed skill directory: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("%w: managed skill directory must not contain symlinks: %s", skills.ErrUnsafeSkillPath, path)
		}
	}
	return nil
}


// setInstalledSkillSource updates descriptive provenance after a successful
// import. It does not alter package contents or trust state.
func (s *Service) setInstalledSkillSource(item skills.InstalledSkill, source string) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	registry, err := s.store.LoadRegistry()
	if err != nil {
		return err
	}
	found := false
	for i := range registry.Skills {
		if skillIdentity(registry.Skills[i]) == skillIdentity(item) && registry.Skills[i].Root == item.Root {
			registry.Skills[i].Source = source
			item.Source = source
			if strings.HasPrefix(source, "github:") {
				if separator := strings.LastIndex(source, "@"); separator > len("github:") && separator < len(source)-1 {
					registry.Skills[i].Revision = source[separator+1:]
					item.Revision = source[separator+1:]
				}
			}
			found = true
			break
		}
	}
	if !found {
		return ErrSkillNotFound
	}
	if err := s.store.SaveRegistry(registry); err != nil {
		return err
	}
	s.mu.Lock()
	s.registry = registry
	s.mu.Unlock()
	return nil
}
