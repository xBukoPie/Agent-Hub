package updater

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"strconv"
	"sync"
	"time"

	"golang.org/x/mod/semver"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/appservice"
	"github.com/xBukoPie/Agent-Hub/internal/releaseclient"
)

const installerAssetName = "Agent-Hub-amd64-installer.exe"

type Status struct {
	CurrentVersion string `json:"currentVersion"`
	Channel string `json:"channel"`
	State string `json:"state"`
	Message string `json:"message"`
	LatestVersion string `json:"latestVersion,omitempty"`
	ReleaseNotes string `json:"releaseNotes,omitempty"`
	PublishedAt string `json:"publishedAt,omitempty"`
	PackageSize int64 `json:"packageSize,omitempty"`
	CanInstall bool `json:"canInstall"`
}

type Service struct {
	mu sync.Mutex
	app *application.App
	logger *slog.Logger
	status Status
	verified *releaseclient.VerifiedRelease
	client *releaseclient.Client
}

func New(logger *slog.Logger) *Service {
	return &Service{
		logger: logger,
		status: Status{
			CurrentVersion: appservice.ApplicationVersion,
			Channel: "stable",
			State: "idle",
			Message: "Update checks run only when you request them.",
		},
	}
}

func (s *Service) SetApplication(app *application.App) { s.app = app }

func (s *Service) GetStatus() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Service) CheckForUpdates() (Status, error) {
	s.mu.Lock()
	s.status.State = "checking"
	s.status.Message = "Checking the stable Agent Hub release…"
	s.status.LatestVersion = ""
	s.status.ReleaseNotes = ""
	s.status.PublishedAt = ""
	s.status.PackageSize = 0
	s.status.CanInstall = false
	s.verified = nil
	s.mu.Unlock()
	s.emit("updater:status", s.GetStatus())

	if runtime.GOOS != "windows" {
		return s.fail(errors.New("automatic installation is currently supported only on Windows"))
	}
	keyring, err := releaseclient.LoadEmbeddedKeyring()
	if err != nil {
		return s.fail(fmt.Errorf("trusted publisher keys are not configured; updates remain disabled: %w", err))
	}
	if _, err := s.validateInstallEnvironment(); err != nil { return s.fail(err) }
	client, err := releaseclient.NewGitHubClient(keyring)
	if err != nil { return s.fail(err) }
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	release, err := client.FetchLatest(ctx, "stable")
	if err != nil { return s.fail(err) }

	current := "v" + appservice.ApplicationVersion
	latest := "v" + release.Manifest.Version
	if semver.Compare(latest, current) <= 0 {
		s.mu.Lock()
		s.client = client
		s.status.State = "up-to-date"
		s.status.Message = "You are using the latest stable version."
		s.status.LatestVersion = release.Manifest.Version
		s.status.PublishedAt = release.Manifest.PublishedAt
		s.status.CanInstall = false
		s.mu.Unlock()
		s.emit("updater:status", s.GetStatus())
		return s.GetStatus(), nil
	}

	var packageSize int64
	for _, asset := range release.Manifest.Assets {
		if asset.Name == installerAssetName { packageSize = asset.Size }
	}
	if packageSize == 0 {
		return s.fail(fmt.Errorf("verified release does not include %s", installerAssetName))
	}
	s.mu.Lock()
	s.client = client
	s.verified = &release
	s.status.State = "update-available"
	s.status.Message = "A verified stable update is available. Review the version and choose Install to continue."
	s.status.LatestVersion = release.Manifest.Version
	s.status.ReleaseNotes = release.Metadata.Body
	s.status.PublishedAt = release.Manifest.PublishedAt
	s.status.PackageSize = packageSize
	s.status.CanInstall = true
	s.mu.Unlock()
	s.emit("updater:status", s.GetStatus())
	return s.GetStatus(), nil
}

func (s *Service) DownloadAndInstallUpdate() (Status, error) {
	s.mu.Lock()
	if s.status.State != "update-available" || !s.status.CanInstall || s.client == nil || s.verified == nil {
		s.mu.Unlock()
		return s.GetStatus(), errors.New("there is no verified update ready to install; check for updates first")
	}
	client := s.client
	release := *s.verified
	s.status.State = "downloading"
	s.status.Message = "Downloading and verifying the signed installer…"
	s.status.CanInstall = false
	s.mu.Unlock()
	s.emit("updater:status", s.GetStatus())

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Minute)
	defer cancel()
	var lastBytes int64
	lastTime := time.Now()
	var smoothedSpeed float64
	installerPath, err := client.DownloadAssetWithProgress(ctx, release, installerAssetName, func(downloaded, total int64) {
		now := time.Now()
		elapsed := now.Sub(lastTime).Seconds()
		if elapsed >= 0.2 && downloaded >= lastBytes {
			instantSpeed := float64(downloaded-lastBytes) / elapsed
			if smoothedSpeed == 0 { smoothedSpeed = instantSpeed } else { smoothedSpeed = 0.25*instantSpeed + 0.75*smoothedSpeed }
			lastBytes, lastTime = downloaded, now
		}
		etaSeconds := int64(0)
		if smoothedSpeed > 0 && total > downloaded {
			etaSeconds = int64(float64(total-downloaded) / smoothedSpeed)
		}
		s.emit("updater:progress", map[string]any{
			"downloaded": downloaded,
			"total": total,
			"bytesPerSecond": int64(smoothedSpeed),
			"etaSeconds": etaSeconds,
		})
	})
	if err != nil { return s.fail(err) }

	if runtime.GOOS != "windows" {
		_ = os.Remove(installerPath)
		return s.fail(errors.New("verified installer handoff is supported only on Windows"))
	}
	if err := s.startHelper(installerPath, release); err != nil {
		_ = os.Remove(installerPath)
		return s.fail(err)
	}
	s.mu.Lock()
	s.status.State = "handing-off"
	s.status.Message = "The independent update helper has started. Agent Hub is closing before installation."
	s.status.CanInstall = false
	s.mu.Unlock()
	s.emit("updater:status", s.GetStatus())
	if s.app != nil { s.app.Quit() }
	return s.GetStatus(), nil
}

func (s *Service) startHelper(installerPath string, release releaseclient.VerifiedRelease) error {
	installDir, err := s.validateInstallEnvironment()
	if err != nil { return err }
	helperSource := filepath.Join(installDir, "Agent-Hub-update.exe")
	tempDir, err := os.MkdirTemp("", "agenthub-update-handoff-*")
	if err != nil { return fmt.Errorf("create update handoff directory: %w", err) }
	cleanup := true
	defer func() { if cleanup { _ = os.RemoveAll(tempDir) } }()

	helperPath := filepath.Join(tempDir, "Agent-Hub-update.exe")
	if err := copyFile(helperSource, helperPath); err != nil { return fmt.Errorf("stage independent update helper: %w", err) }
	stagedInstaller := filepath.Join(tempDir, installerAssetName)
	if err := copyFile(installerPath, stagedInstaller); err != nil { return fmt.Errorf("stage verified installer: %w", err) }
	_ = os.Remove(installerPath)

	request := HandoffRequest{
		Version: release.Manifest.Version,
		InstallDir: installDir,
		InstallerPath: stagedInstaller,
		AssetName: installerAssetName,
		Manifest: release.ManifestBytes,
		Signatures: release.SignatureBytes,
		ParentPID: os.Getpid(),
	}
	requestBytes, err := json.Marshal(request)
	if err != nil { return err }
	requestPath := filepath.Join(tempDir, "handoff.json")
	if err := os.WriteFile(requestPath, requestBytes, 0600); err != nil { return fmt.Errorf("write update handoff: %w", err) }
	command := exec.Command(helperPath, "--handoff", requestPath)
	command.Dir = tempDir
	if err := command.Start(); err != nil { return fmt.Errorf("start independent update helper: %w", err) }
	cleanup = false
	return nil
}

func (s *Service) validateInstallEnvironment() (string, error) {
	executable, err := os.Executable()
	if err != nil { return "", fmt.Errorf("locate installed Agent Hub: %w", err) }
	installDir := filepath.Dir(executable)
	localPrograms := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")
	relativeInstall, relErr := filepath.Rel(localPrograms, installDir)
	if os.Getenv("LOCALAPPDATA") == "" || relErr != nil || relativeInstall == "." || relativeInstall == ".." || strings.HasPrefix(relativeInstall, ".."+string(os.PathSeparator)) {
		return "", errors.New("automatic updates currently support per-user installations under %LOCALAPPDATA%\\Programs; reinstall using the default per-user scope")
	}
	helperSource := filepath.Join(installDir, "Agent-Hub-update.exe")
	info, err := os.Lstat(helperSource)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("the independent update helper is missing; reinstall Agent Hub using a complete Windows installer")
	}
	return installDir, nil
}

func copyFile(source, destination string) error {
	sourceInfo, err := os.Lstat(source)
	if err != nil { return err }
	if !sourceInfo.Mode().IsRegular() || sourceInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("source is not a regular, non-symlink file")
	}
	input, err := os.Open(source)
	if err != nil { return err }
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil { return err }
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil { _ = os.Remove(destination); return copyErr }
	if closeErr != nil { _ = os.Remove(destination); return closeErr }
	return nil
}

func (s *Service) fail(err error) (Status, error) {
	s.mu.Lock()
	s.status.State = "error"
	s.status.Message = err.Error()
	s.status.CanInstall = false
	s.verified = nil
	s.client = nil
	s.mu.Unlock()
	s.emit("updater:status", s.GetStatus())
	if s.logger != nil { s.logger.Warn("update operation failed", "error", err) }
	return s.GetStatus(), err
}

func (s *Service) emit(name string, payload any) {
	if s.app != nil { s.app.Event.Emit(name, payload) }
}

// ConfirmStartup is called by the frontend after the new application has mounted.
// The helper uses this one-time loopback acknowledgement before deleting its rollback copy.
func (s *Service) ConfirmStartup() error {
	address, token := updateAckArguments(os.Args)
	if address == "" || token == "" { return nil }
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+address+"/ack", nil)
	if err != nil { return err }
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := (&http.Client{Timeout: 3*time.Second}).Do(request)
	if err != nil { return fmt.Errorf("send update startup acknowledgement: %w", err) }
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("update helper rejected startup acknowledgement (HTTP %d)", response.StatusCode)
	}
	return nil
}

func updateAckArguments(args []string) (string, string) {
	var address, token string
	for _, arg := range args {
		if strings.HasPrefix(arg, "--agenthub-update-ack=") { address = strings.TrimPrefix(arg, "--agenthub-update-ack=") }
		if strings.HasPrefix(arg, "--agenthub-update-token=") { token = strings.TrimPrefix(arg, "--agenthub-update-token=") }
	}
	host, portText, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" { return "", "" }
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 { return "", "" }
	decodedToken, err := hex.DecodeString(token)
	if err != nil || len(decodedToken) != 32 {
		return "", ""
	}
	return address, token
}
