package skillservice

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

func writeSkillZIP(t *testing.T, destination string, entries map[string]string) {
	t.Helper()
	file, err := os.Create(destination)
	if err != nil { t.Fatal(err) }
	writer := zip.NewWriter(file)
	for name, body := range entries {
		entry, err := writer.Create(name)
		if err != nil { t.Fatal(err) }
		if _, err := entry.Write([]byte(body)); err != nil { t.Fatal(err) }
	}
	if err := writer.Close(); err != nil { t.Fatal(err) }
	if err := file.Close(); err != nil { t.Fatal(err) }
}

func TestExtractSkillArchiveAcceptsGitHubWrapperDirectory(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "skill.zip")
	writeSkillZIP(t, archivePath, map[string]string{
		"repo-main/SKILL.md": "---\nname: research\ndescription: ZIP imported skill.\n---\nInstructions.\n",
		"repo-main/references/guide.md": "Reference data.",
	})
	reader, err := zip.OpenReader(archivePath)
	if err != nil { t.Fatal(err) }
	defer reader.Close()
	root, err := extractSkillArchive(&reader.Reader, t.TempDir())
	if err != nil { t.Fatal(err) }
	if filepath.Base(root) != "repo-main" { t.Fatalf("unexpected package root: %s", root) }
	metadata, instructions, checksum, err := skills.LoadSkillPackage(root, "research")
	if err != nil { t.Fatal(err) }
	if metadata.Name != "research" || strings.TrimSpace(instructions) == "" || checksum == "" {
		t.Fatalf("unexpected loaded package: metadata=%#v instructions=%q checksum=%q", metadata, instructions, checksum)
	}
}

func TestImportSkillFromZIPRegistersUnreviewedPackage(t *testing.T) {
	source := t.TempDir()
	packageDir := makeImportFixture(t, source, "zip-skill")
	archivePath := filepath.Join(t.TempDir(), "package.zip")
	entries := map[string]string{}
	err := filepath.WalkDir(packageDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil { return walkErr }
		if entry.IsDir() { return nil }
		relative, err := filepath.Rel(packageDir, path)
		if err != nil { return err }
		data, err := os.ReadFile(path)
		if err != nil { return err }
		entries["repository-main/"+filepath.ToSlash(relative)] = string(data)
		return nil
	})
	if err != nil { t.Fatal(err) }
	writeSkillZIP(t, archivePath, entries)
	service := startTestService(t, t.TempDir())
	item, err := service.ImportSkillFromZIP(archivePath, skills.ScopeGlobal, "")
	if err != nil { t.Fatal(err) }
	if item.Metadata.Name != "zip-skill" || item.Source != "zip" || item.Trust != skills.TrustUnreviewed {
		t.Fatalf("unexpected ZIP import record: %#v", item)
	}
	if _, err := service.LoadSkillInstructions("agent-a", skills.ScopeGlobal, "zip-skill"); err == nil {
		t.Fatal("ZIP import must not activate before review")
	}
}

func TestExtractSkillArchiveRejectsTraversalAndSymlinks(t *testing.T) {
	for _, name := range []string{"../escape.txt", "/absolute.txt", "C:/drive.txt", "dir\\escape.txt"} {
		t.Run(strings.ReplaceAll(name, "/", "_"), func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "unsafe.zip")
			writeSkillZIP(t, archivePath, map[string]string{name: "unsafe"})
			reader, err := zip.OpenReader(archivePath)
			if err != nil { t.Fatal(err) }
			defer reader.Close()
			if _, err := extractSkillArchive(&reader.Reader, t.TempDir()); err == nil {
				t.Fatalf("expected unsafe path %q to be rejected", name)
			}
		})
	}
}

func TestParsePublicGitHubRepository(t *testing.T) {
	owner, repository, err := parsePublicGitHubRepository("https://github.com/example/skill-pack.git")
	if err != nil { t.Fatal(err) }
	if owner != "example" || repository != "skill-pack" { t.Fatalf("unexpected repository: %s/%s", owner, repository) }
	for _, value := range []string{
		"http://github.com/example/repo",
		"https://github.com.evil.test/example/repo",
		"https://user@github.com/example/repo",
		"https://github.com/example/repo/tree/main",
		"https://github.com/example/%2e%2e",
		"https://github.com/example/repo?download=1",
	} {
		if _, _, err := parsePublicGitHubRepository(value); err == nil {
			t.Fatalf("expected URL to be rejected: %s", value)
		}
	}
}

func TestExtractSkillArchiveRejectsSymlinkEntry(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "symlink.zip")
	file, err := os.Create(archivePath)
	if err != nil { t.Fatal(err) }
	writer := zip.NewWriter(file)
	header := &zip.FileHeader{Name: "package/link"}
	header.SetMode(os.ModeSymlink | 0o777)
	entry, err := writer.CreateHeader(header)
	if err != nil { t.Fatal(err) }
	if _, err := entry.Write([]byte("../../outside")); err != nil { t.Fatal(err) }
	if err := writer.Close(); err != nil { t.Fatal(err) }
	if err := file.Close(); err != nil { t.Fatal(err) }
	reader, err := zip.OpenReader(archivePath)
	if err != nil { t.Fatal(err) }
	defer reader.Close()
	if _, err := extractSkillArchive(&reader.Reader, t.TempDir()); err == nil {
		t.Fatal("expected ZIP symlink to be rejected")
	}
}
