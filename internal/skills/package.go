package skills

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxSkillPackageFiles = 512
	maxSkillPackageSize  = 20 << 20
)

// LoadSkillPackage reads SKILL.md and computes a deterministic checksum over
// every regular file in the package. It never executes or interprets resources.
// Symbolic links and non-regular files are rejected.
func LoadSkillPackage(root, directoryName string) (Metadata, string, string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return Metadata{}, "", "", fmt.Errorf("%w: package root is required", ErrUnsafeSkillPath)
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return Metadata{}, "", "", fmt.Errorf("resolve skill package root: %w", err)
	}
	rootInfo, err := os.Lstat(absoluteRoot)
	if err != nil {
		return Metadata{}, "", "", err
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return Metadata{}, "", "", fmt.Errorf("%w: package root must be a real directory", ErrUnsafeSkillPath)
	}

	hash := sha256.New()
	totalBytes := int64(0)
	fileCount := 0
	entryCount := 0
	var skillData []byte

	err = filepath.WalkDir(absoluteRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		entryCount++
		if entryCount > maxSkillPackageFiles*2 {
			return fmt.Errorf("%w: package exceeds %d filesystem entries", ErrInvalidSkillFile, maxSkillPackageFiles*2)
		}
		relativePath, relErr := filepath.Rel(absoluteRoot, path)
		if relErr != nil {
			return relErr
		}
		if depth := strings.Count(filepath.ToSlash(relativePath), "/"); depth > 32 {
			return fmt.Errorf("%w: package directory nesting exceeds 32 levels", ErrInvalidSkillFile)
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symbolic links are not allowed: %s", ErrUnsafeSkillPath, path)
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: package entries must be regular files: %s", ErrUnsafeSkillPath, path)
		}
		fileCount++
		if fileCount > maxSkillPackageFiles {
			return fmt.Errorf("%w: package exceeds %d files", ErrInvalidSkillFile, maxSkillPackageFiles)
		}
		if info.Size() < 0 || info.Size() > maxSkillPackageSize-totalBytes {
			return fmt.Errorf("%w: package exceeds %d bytes", ErrInvalidSkillFile, maxSkillPackageSize)
		}

		file, err := os.Open(path)
		if err != nil {
			return err
		}
		opened, statErr := file.Stat()
		if statErr != nil {
			_ = file.Close()
			return statErr
		}
		if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
			_ = file.Close()
			return fmt.Errorf("%w: package file changed while opening: %s", ErrUnsafeSkillPath, path)
		}

		relative, err := filepath.Rel(absoluteRoot, path)
		if err != nil {
			_ = file.Close()
			return err
		}
		relative = filepath.ToSlash(relative)
		if strings.HasPrefix(relative, "../") || relative == ".." {
			_ = file.Close()
			return fmt.Errorf("%w: package path escapes root", ErrUnsafeSkillPath)
		}

		limited := io.LimitReader(file, maxSkillPackageSize-totalBytes+1)
		data, readErr := io.ReadAll(limited)
		closeErr := file.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		totalBytes += int64(len(data))
		if totalBytes > maxSkillPackageSize {
			return fmt.Errorf("%w: package exceeds %d bytes", ErrInvalidSkillFile, maxSkillPackageSize)
		}
		_, _ = io.WriteString(hash, relative)
		_, _ = hash.Write([]byte{0})
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(data)))
		_, _ = hash.Write(length[:])
		_, _ = hash.Write(data)
		if relative == "SKILL.md" {
			if len(data) > maxSkillFileSize {
				return fmt.Errorf("%w: SKILL.md exceeds %d bytes", ErrInvalidSkillFile, maxSkillFileSize)
			}
			skillData = data
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrUnsafeSkillPath) || errors.Is(err, ErrInvalidSkillFile) {
			return Metadata{}, "", "", err
		}
		return Metadata{}, "", "", fmt.Errorf("read skill package: %w", err)
	}
	if skillData == nil {
		return Metadata{}, "", "", fmt.Errorf("%w: SKILL.md is missing", ErrInvalidSkillFile)
	}
	metadata, instructions, err := ParseSkillFile(skillData, directoryName)
	if err != nil {
		return Metadata{}, "", "", err
	}
	return metadata, instructions, hex.EncodeToString(hash.Sum(nil)), nil
}
