package skillservice

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

const (
	maxSkillUpdatePreviewText = 128 << 10
	maxSkillUpdatePreviewTotal = 1 << 20
)

type SkillUpdateFileChange struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	HadOld    bool   `json:"hadOld"`
	HasNew    bool   `json:"hasNew"`
	OldSize   int64  `json:"oldSize,omitempty"`
	NewSize   int64  `json:"newSize,omitempty"`
	OldText   string `json:"oldText,omitempty"`
	NewText   string `json:"newText,omitempty"`
	TextOmitted bool `json:"textOmitted,omitempty"`
}

type SkillUpdatePreview struct {
	Metadata             skills.Metadata       `json:"metadata"`
	ProposedMetadata     skills.Metadata       `json:"proposedMetadata"`
	Scope                skills.Scope          `json:"scope"`
	AgentID              string                `json:"agentId,omitempty"`
	CurrentInstructions  string                `json:"currentInstructions"`
	ProposedInstructions string                `json:"proposedInstructions"`
	CurrentChecksum      string                `json:"currentChecksum"`
	Checksum             string                `json:"checksum"`
	Revision             string                `json:"revision"`
	StagedAt             time.Time             `json:"stagedAt"`
	Files                []SkillUpdateFileChange `json:"files"`
}

// StageSkillUpdate downloads the configured public GitHub ref into a separate
// managed staging area. It never modifies the installed package.
func (s *Service) StageSkillUpdate(agentID string, scope skills.Scope, skillName string) (SkillUpdatePreview, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return SkillUpdatePreview{}, err
	}
	if !validSkillName(skillName) {
		return SkillUpdatePreview{}, errors.New("valid skill name is required")
	}

	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	item, index, registry, err := s.findSkillLocked(scope, agentID, skillName)
	if err != nil {
		return SkillUpdatePreview{}, err
	}
	if item.Trust == skills.TrustBlocked {
		return SkillUpdatePreview{}, errors.New("blocked skills cannot be updated")
	}
	owner, repository, ref, err := parseInstalledGitHubSource(item.Source)
	if err != nil {
		return SkillUpdatePreview{}, err
	}
	if err := verifyRealDirectoryPath(s.root, filepath.Dir(item.Root)); err != nil {
		return SkillUpdatePreview{}, err
	}
	_, currentInstructions, currentChecksum, err := skills.LoadSkillPackage(item.Root, item.Metadata.Name)
	if err != nil {
		return SkillUpdatePreview{}, fmt.Errorf("verify installed skill before update: %w", err)
	}
	if !strings.EqualFold(currentChecksum, item.Checksum) && item.Trust == skills.TrustReviewed {
		item.Trust = skills.TrustUnreviewed
		item.Checksum = ""
		registry.Skills[index] = item
		if err := s.store.SaveRegistry(registry); err != nil {
			return SkillUpdatePreview{}, err
		}
		s.setRegistry(registry)
		return SkillUpdatePreview{}, errors.New("installed package changed since review; refresh and review it before staging an update")
	}

	archivePath, err := downloadPublicSkillArchive(owner, repository, ref)
	if err != nil {
		return SkillUpdatePreview{}, err
	}
	defer os.Remove(archivePath)

	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return SkillUpdatePreview{}, fmt.Errorf("open GitHub update archive: %w", err)
	}
	tempRoot, err := os.MkdirTemp("", "agent-hub-skill-update-extract-*")
	if err != nil {
		_ = archive.Close()
		return SkillUpdatePreview{}, err
	}
	defer os.RemoveAll(tempRoot)
	packageRoot, extractErr := extractSkillArchive(&archive.Reader, tempRoot)
	closeErr := archive.Close()
	if extractErr != nil {
		return SkillUpdatePreview{}, extractErr
	}
	if closeErr != nil {
		return SkillUpdatePreview{}, closeErr
	}
	proposedMetadata, _, proposedChecksum, err := skills.LoadSkillPackage(packageRoot, "")
	if err != nil {
		return SkillUpdatePreview{}, fmt.Errorf("validate proposed GitHub package: %w", err)
	}
	if proposedMetadata.Name != item.Metadata.Name {
		return SkillUpdatePreview{}, fmt.Errorf("GitHub update changed the skill name from %q to %q; refusing to replace a different skill", item.Metadata.Name, proposedMetadata.Name)
	}
	if proposedChecksum == currentChecksum {
		if item.PendingUpdate != nil {
			stageRoot := s.skillUpdateStageRoot(item)
			if err := verifyRealDirectoryPath(s.root, filepath.Dir(stageRoot)); err != nil { return SkillUpdatePreview{}, err }
			item.PendingUpdate = nil
			registry.Skills[index] = item
			if err := s.store.SaveRegistry(registry); err != nil {
				return SkillUpdatePreview{}, err
			}
			s.setRegistry(registry)
			if removeErr := os.RemoveAll(stageRoot); removeErr != nil { return SkillUpdatePreview{}, removeErr }
		}
		return SkillUpdatePreview{}, errors.New("the configured GitHub ref has no package changes")
	}

	stageRoot := s.skillUpdateStageRoot(item)
	stageParent := filepath.Dir(stageRoot)
	if err := os.MkdirAll(stageParent, 0o700); err != nil {
		return SkillUpdatePreview{}, fmt.Errorf("create skill update staging directory: %w", err)
	}
	if err := verifyRealDirectoryPath(s.root, stageParent); err != nil {
		return SkillUpdatePreview{}, err
	}
	stagedTemp, err := os.MkdirTemp(stageParent, ".pending-update-*")
	if err != nil {
		return SkillUpdatePreview{}, err
	}
	defer os.RemoveAll(stagedTemp)
	if err := copySkillDirectory(packageRoot, stagedTemp); err != nil {
		return SkillUpdatePreview{}, fmt.Errorf("copy proposed skill package: %w", err)
	}
	stagedMetadata, _, stagedChecksum, err := skills.LoadSkillPackage(stagedTemp, item.Metadata.Name)
	if err != nil {
		return SkillUpdatePreview{}, fmt.Errorf("verify staged GitHub package: %w", err)
	}
	if stagedChecksum != proposedChecksum || !reflectMetadataEqual(stagedMetadata, proposedMetadata) {
		return SkillUpdatePreview{}, errors.New("GitHub package changed while staging; no update was staged")
	}

	backupPath := ""
	if _, statErr := os.Lstat(stageRoot); statErr == nil {
		backupDir, createErr := os.MkdirTemp(stageParent, ".pending-backup-*")
		if createErr != nil {
			return SkillUpdatePreview{}, createErr
		}
		_ = os.Remove(backupDir)
		backupPath = backupDir
		if err := os.Rename(stageRoot, backupPath); err != nil {
			return SkillUpdatePreview{}, fmt.Errorf("preserve previous staged update: %w", err)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return SkillUpdatePreview{}, statErr
	}
	if err := os.Rename(stagedTemp, stageRoot); err != nil {
		if backupPath != "" {
			_ = os.Rename(backupPath, stageRoot)
		}
		return SkillUpdatePreview{}, fmt.Errorf("finalize staged update: %w", err)
	}

	pending := &skills.PendingUpdate{
		Metadata: proposedMetadata, BaseChecksum: currentChecksum, Checksum: proposedChecksum,
		Revision: ref, StagedAt: time.Now().UTC(),
	}
	item.PendingUpdate = pending
	registry.Skills[index] = item
	if err := s.store.SaveRegistry(registry); err != nil {
		_ = os.RemoveAll(stageRoot)
		if backupPath != "" {
			_ = os.Rename(backupPath, stageRoot)
		}
		return SkillUpdatePreview{}, fmt.Errorf("save staged update metadata: %w", err)
	}
	if backupPath != "" {
		_ = os.RemoveAll(backupPath)
	}
	s.setRegistry(registry)
	return buildSkillUpdatePreview(item, currentInstructions, currentChecksum, stageRoot)
}

// GetStagedSkillUpdate reloads and verifies a previously staged update.
func (s *Service) GetStagedSkillUpdate(agentID string, scope skills.Scope, skillName string) (SkillUpdatePreview, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return SkillUpdatePreview{}, err
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	item, _, _, err := s.findSkillLocked(scope, agentID, skillName)
	if err != nil {
		return SkillUpdatePreview{}, err
	}
	if item.PendingUpdate == nil {
		return SkillUpdatePreview{}, errors.New("no staged update exists for this skill")
	}
	if item.Trust == skills.TrustBlocked { return SkillUpdatePreview{}, errors.New("blocked skills cannot be updated") }
	if err := verifyRealDirectoryPath(s.root, filepath.Dir(s.skillUpdateStageRoot(item))); err != nil { return SkillUpdatePreview{}, err }
	if err := verifyRealDirectoryPath(s.root, filepath.Dir(item.Root)); err != nil { return SkillUpdatePreview{}, err }
	_, currentInstructions, currentChecksum, err := skills.LoadSkillPackage(item.Root, item.Metadata.Name)
	if err != nil {
		return SkillUpdatePreview{}, err
	}
	return buildSkillUpdatePreview(item, currentInstructions, currentChecksum, s.skillUpdateStageRoot(item))
}

// ApplyStagedSkillUpdate replaces the installed package only when the caller
// confirms the exact checksum returned by the staged preview.
func (s *Service) ApplyStagedSkillUpdate(agentID string, scope skills.Scope, skillName, expectedChecksum string) (skills.InstalledSkill, error) {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return skills.InstalledSkill{}, err
	}
	if expectedChecksum == "" {
		return skills.InstalledSkill{}, errors.New("staged update checksum confirmation is required")
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	item, index, registry, err := s.findSkillLocked(scope, agentID, skillName)
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	if item.PendingUpdate == nil || item.PendingUpdate.Checksum != expectedChecksum {
		return skills.InstalledSkill{}, errors.New("staged update changed or no longer exists; review it again before applying")
	}
	if item.Trust == skills.TrustBlocked {
		return skills.InstalledSkill{}, errors.New("blocked skills cannot be updated")
	}
	if err := verifyRealDirectoryPath(s.root, filepath.Dir(item.Root)); err != nil {
		return skills.InstalledSkill{}, err
	}
	_, _, currentChecksum, err := skills.LoadSkillPackage(item.Root, item.Metadata.Name)
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	if currentChecksum != item.PendingUpdate.BaseChecksum {
		return skills.InstalledSkill{}, errors.New("installed package changed after staging; discard the staged update and review the current package first")
	}
	stageRoot := s.skillUpdateStageRoot(item)
	if err := verifyRealDirectoryPath(s.root, filepath.Dir(stageRoot)); err != nil { return skills.InstalledSkill{}, err }
	proposedMetadata, _, proposedChecksum, err := skills.LoadSkillPackage(stageRoot, item.Metadata.Name)
	if err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("verify staged update before applying: %w", err)
	}
	if proposedChecksum != expectedChecksum || !reflectMetadataEqual(proposedMetadata, item.PendingUpdate.Metadata) {
		return skills.InstalledSkill{}, errors.New("staged package changed after review; refusing to apply it")
	}
	if err := verifyRealDirectoryPath(s.root, filepath.Dir(item.Root)); err != nil {
		return skills.InstalledSkill{}, err
	}
	backupDir, err := os.MkdirTemp(filepath.Dir(item.Root), ".skill-update-backup-*")
	if err != nil {
		return skills.InstalledSkill{}, err
	}
	_ = os.Remove(backupDir)
	if err := os.Rename(item.Root, backupDir); err != nil {
		return skills.InstalledSkill{}, fmt.Errorf("preserve installed skill before update: %w", err)
	}
	if err := os.Rename(stageRoot, item.Root); err != nil {
		_ = os.Rename(backupDir, item.Root)
		return skills.InstalledSkill{}, fmt.Errorf("install staged skill update: %w", err)
	}

	now := time.Now().UTC()
	item.Metadata = proposedMetadata
	item.Revision = item.PendingUpdate.Revision
	item.UpdatedAt = now
	item.Trust = skills.TrustUnreviewed
	item.Checksum = ""
	item.PendingUpdate = nil
	registry.Skills[index] = item
	if err := s.store.SaveRegistry(registry); err != nil {
		_ = os.Rename(item.Root, stageRoot)
		_ = os.Rename(backupDir, item.Root)
		return skills.InstalledSkill{}, fmt.Errorf("persist updated skill registry: %w", err)
	}
	_ = os.RemoveAll(backupDir)
	s.setRegistry(registry)
	return item, nil
}

// DiscardStagedSkillUpdate removes only the pending copy; the installed skill is untouched.
func (s *Service) DiscardStagedSkillUpdate(agentID string, scope skills.Scope, skillName string) error {
	if err := skills.ValidateAgentID(agentID); err != nil {
		return err
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	item, index, registry, err := s.findSkillLocked(scope, agentID, skillName)
	if err != nil {
		return err
	}
	if item.PendingUpdate == nil {
		return nil
	}
	stageRoot := s.skillUpdateStageRoot(item)
	if err := verifyRealDirectoryPath(s.root, filepath.Dir(stageRoot)); err != nil { return err }
	item.PendingUpdate = nil
	registry.Skills[index] = item
	if err := s.store.SaveRegistry(registry); err != nil {
		return fmt.Errorf("persist discarded skill update: %w", err)
	}
	s.setRegistry(registry)
	if err := os.RemoveAll(stageRoot); err != nil {
		return fmt.Errorf("remove discarded staged package: %w", err)
	}
	return nil
}

func (s *Service) skillUpdateStageRoot(item skills.InstalledSkill) string {
	agentID := item.AgentID
	if agentID == "" {
		agentID = "_global"
	}
	return filepath.Join(s.root, ".updates", string(item.Scope), agentID, item.Metadata.Name)
}

func (s *Service) setRegistry(registry skills.Registry) {
	s.mu.Lock()
	s.registry = registry
	s.mu.Unlock()
}

func parseInstalledGitHubSource(source string) (string, string, string, error) {
	if !strings.HasPrefix(source, "github:") {
		return "", "", "", errors.New("automatic updates are available only for public GitHub-imported skills")
	}
	value := strings.TrimPrefix(source, "github:")
	at := strings.LastIndex(value, "@")
	if at <= 0 || at == len(value)-1 {
		return "", "", "", errors.New("GitHub source is missing its repository ref")
	}
	parts := strings.Split(value[:at], "/")
	if len(parts) != 2 || !validGitHubPathSegment(parts[0]) || !validGitHubPathSegment(parts[1]) {
		return "", "", "", errors.New("stored GitHub source is invalid")
	}
	ref := value[at+1:]
	if strings.Contains(ref, "..") || strings.HasPrefix(ref, "/") || strings.ContainsAny(ref, "\\?#") || len(ref) > 200 {
		return "", "", "", errors.New("stored GitHub ref is invalid")
	}
	return parts[0], strings.TrimSuffix(parts[1], ".git"), ref, nil
}

func downloadPublicSkillArchive(owner, repository, ref string) (string, error) {
	archiveURL := "https://codeload.github.com/" + owner + "/" + repository + "/zip/" + url.PathEscape(ref)
	request, err := http.NewRequest(http.MethodGet, archiveURL, nil)
	if err != nil {
		return "", err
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
		return "", fmt.Errorf("download GitHub skill update: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub update download returned HTTP %d; check that the public repository and ref are valid", response.StatusCode)
	}
	if response.ContentLength > maxSkillArchiveBytes {
		return "", fmt.Errorf("%w: GitHub update archive exceeds 25 MiB", skills.ErrInvalidSkillFile)
	}
	tempFile, err := os.CreateTemp("", "agent-hub-skill-update-*.zip")
	if err != nil {
		return "", err
	}
	tempPath := tempFile.Name()
	written, copyErr := io.Copy(tempFile, io.LimitReader(response.Body, maxSkillArchiveBytes+1))
	closeErr := tempFile.Close()
	if copyErr != nil {
		_ = os.Remove(tempPath)
		return "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tempPath)
		return "", closeErr
	}
	if written <= 0 || written > maxSkillArchiveBytes {
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("%w: GitHub update archive exceeds download limit", skills.ErrInvalidSkillFile)
	}
	return tempPath, nil
}

func buildSkillUpdatePreview(item skills.InstalledSkill, currentInstructions, currentChecksum, stageRoot string) (SkillUpdatePreview, error) {
	if item.PendingUpdate == nil {
		return SkillUpdatePreview{}, errors.New("no staged update exists")
	}
	proposedMetadata, proposedInstructions, checksum, err := skills.LoadSkillPackage(stageRoot, item.Metadata.Name)
	if err != nil {
		return SkillUpdatePreview{}, err
	}
	if checksum != item.PendingUpdate.Checksum || !reflectMetadataEqual(proposedMetadata, item.PendingUpdate.Metadata) {
		return SkillUpdatePreview{}, errors.New("staged update package changed; discard it and stage again")
	}
	if currentChecksum != item.PendingUpdate.BaseChecksum {
		return SkillUpdatePreview{}, errors.New("installed package changed after staging; discard the staged update and stage it again")
	}
	oldFiles, err := readSkillPackageFiles(item.Root)
	if err != nil {
		return SkillUpdatePreview{}, err
	}
	newFiles, err := readSkillPackageFiles(stageRoot)
	if err != nil {
		return SkillUpdatePreview{}, err
	}
	paths := make(map[string]struct{}, len(oldFiles)+len(newFiles))
	for path := range oldFiles { paths[path] = struct{}{} }
	for path := range newFiles { paths[path] = struct{}{} }
	ordered := make([]string, 0, len(paths))
	for path := range paths { ordered = append(ordered, path) }
	sort.Strings(ordered)
	changes := make([]SkillUpdateFileChange, 0, len(ordered))
	previewBytes := 0
	for _, path := range ordered {
		oldData, hadOld := oldFiles[path]
		newData, hasNew := newFiles[path]
		if hadOld && hasNew && bytes.Equal(oldData, newData) { continue }
		change := SkillUpdateFileChange{Path: path, HadOld: hadOld, HasNew: hasNew}
		switch {
		case !hadOld: change.Status = "added"
		case !hasNew: change.Status = "removed"
		default: change.Status = "modified"
		}
		if hadOld { change.OldSize = int64(len(oldData)) }
		if hasNew { change.NewSize = int64(len(newData)) }
		oldTextOK := !hadOld || (utf8.Valid(oldData) && !bytes.Contains(oldData, []byte{0}) && len(oldData) <= maxSkillUpdatePreviewText)
		newTextOK := !hasNew || (utf8.Valid(newData) && !bytes.Contains(newData, []byte{0}) && len(newData) <= maxSkillUpdatePreviewText)
		oldTextSize, newTextSize := 0, 0
		if hadOld { oldTextSize = len(oldData) }
		if hasNew { newTextSize = len(newData) }
		if oldTextOK && newTextOK && previewBytes+oldTextSize+newTextSize <= maxSkillUpdatePreviewTotal {
			if hadOld { change.OldText = string(oldData) }
			if hasNew { change.NewText = string(newData) }
			previewBytes += oldTextSize + newTextSize
		} else if (hadOld && len(oldData) > 0) || (hasNew && len(newData) > 0) {
			change.TextOmitted = true
		}
		changes = append(changes, change)
	}
	return SkillUpdatePreview{
		Metadata: item.Metadata, ProposedMetadata: proposedMetadata,
		Scope: item.Scope, AgentID: item.AgentID,
		CurrentInstructions: currentInstructions, ProposedInstructions: proposedInstructions,
		CurrentChecksum: currentChecksum, Checksum: checksum,
		Revision: item.PendingUpdate.Revision, StagedAt: item.PendingUpdate.StagedAt,
		Files: changes,
	}, nil
}

func readSkillPackageFiles(root string) (map[string][]byte, error) {
	files := make(map[string][]byte)
	var total int64
	count := 0
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil { return walkErr }
		relative, err := filepath.Rel(root, path)
		if err != nil { return err }
		if relative == "." { return nil }
		if strings.Count(filepath.ToSlash(relative), "/") > 32 {
			return fmt.Errorf("%w: package nesting exceeds 32 levels", skills.ErrInvalidSkillFile)
		}
		info, err := os.Lstat(path)
		if err != nil { return err }
		if info.Mode()&os.ModeSymlink != 0 { return fmt.Errorf("%w: package contains a symlink", skills.ErrUnsafeSkillPath) }
		if info.IsDir() { return nil }
		if !info.Mode().IsRegular() { return fmt.Errorf("%w: package contains a special file", skills.ErrUnsafeSkillPath) }
		count++
		if count > maxSkillArchiveFiles || info.Size() < 0 || info.Size() > maxSkillArchiveSize-total {
			return fmt.Errorf("%w: package exceeds review limits", skills.ErrInvalidSkillFile)
		}
		input, err := os.Open(path)
		if err != nil { return err }
		opened, statErr := input.Stat()
		if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
			_ = input.Close()
			if statErr != nil { return statErr }
			return fmt.Errorf("%w: package file changed while opening", skills.ErrUnsafeSkillPath)
		}
		data, readErr := io.ReadAll(io.LimitReader(input, maxSkillArchiveSize-total+1))
		closeErr := input.Close()
		if readErr != nil { return readErr }
		if closeErr != nil { return closeErr }
		total += int64(len(data))
		if total > maxSkillArchiveSize { return fmt.Errorf("%w: package exceeds review limits", skills.ErrInvalidSkillFile) }
		files[filepath.ToSlash(relative)] = data
		return nil
	})
	return files, err
}

func reflectMetadataEqual(left, right skills.Metadata) bool {
	return reflect.DeepEqual(left, right)
}
