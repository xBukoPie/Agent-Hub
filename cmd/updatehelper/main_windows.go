//go:build windows

package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/xBukoPie/Agent-Hub/internal/releaseclient"
	"github.com/xBukoPie/Agent-Hub/internal/releasesecurity"
	"github.com/xBukoPie/Agent-Hub/internal/updater"
)

const maxHandoffBytes = 512 * 1024

func main() {
	var cleanupDir string
	err := run(&cleanupDir)
	if err != nil {
		writeFailure(err)
		showFailure(err)
		_, _ = fmt.Fprintln(os.Stderr, "Agent Hub update failed:", err)
	}
	if cleanupDir != "" { scheduleCleanup(cleanupDir) }
	if err != nil { os.Exit(1) }
}

func writeFailure(err error) {
	root := os.Getenv("LOCALAPPDATA")
	if root == "" { return }
	logDir := filepath.Join(root, "Agent Hub", "Logs")
	if os.MkdirAll(logDir, 0700) != nil { return }
	file, openErr := os.OpenFile(filepath.Join(logDir, "update-helper.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if openErr != nil { return }
	defer file.Close()
	_, _ = fmt.Fprintf(file, "%s update failed: %v\\n", time.Now().Format(time.RFC3339), err)
}

func run(cleanupDir *string) error {
	if len(os.Args) != 3 || os.Args[1] != "--handoff" {
		return errors.New("usage: Agent-Hub-update.exe --handoff <request.json>")
	}
	requestPath, err := filepath.Abs(os.Args[2])
	if err != nil { return err }
	requestDir := filepath.Dir(requestPath)
	temporaryRoot, err := filepath.Abs(os.TempDir())
	if err != nil { return err }
	relativeTemp, err := filepath.Rel(temporaryRoot, requestDir)
	if err != nil || relativeTemp == "." || relativeTemp == ".." || strings.HasPrefix(relativeTemp, ".."+string(os.PathSeparator)) {
		return errors.New("handoff directory must be a dedicated child of the system temporary directory")
	}
	*cleanupDir = requestDir
	if dirInfo, err := os.Lstat(requestDir); err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("handoff directory is missing or is not a regular directory")
	} else if attributes, ok := dirInfo.Sys().(*syscall.Win32FileAttributeData); ok && attributes.FileAttributes&0x400 != 0 {
		return errors.New("handoff directory cannot be a Windows reparse point")
	}
	requestInfo, err := os.Lstat(requestPath)
	if err != nil || !requestInfo.Mode().IsRegular() || isReparsePoint(requestInfo) {
		return errors.New("handoff request must be a regular, non-symlink file")
	}

	data, err := os.ReadFile(requestPath)
	if err != nil { return fmt.Errorf("read update handoff: %w", err) }
	if len(data) == 0 || len(data) > maxHandoffBytes { return errors.New("update handoff is outside the permitted size") }
	var request updater.HandoffRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil { return fmt.Errorf("decode update handoff: %w", err) }
	if decoder.Decode(new(any)) != io.EOF { return errors.New("update handoff contains trailing JSON") }

	installDir, err := filepath.Abs(request.InstallDir)
	if err != nil { return err }
	if filepath.Clean(installDir) != filepath.Clean(request.InstallDir) { return errors.New("installation path is not canonical") }
	localPrograms := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")
	relativeInstall, relErr := filepath.Rel(localPrograms, installDir)
	if os.Getenv("LOCALAPPDATA") == "" || relErr != nil || relativeInstall == "." || relativeInstall == ".." || strings.HasPrefix(relativeInstall, ".."+string(os.PathSeparator)) {
		return errors.New("update helper only supports per-user installations under %LOCALAPPDATA%\\Programs")
	}
	if info, err := os.Lstat(installDir); err != nil || !info.IsDir() || isReparsePoint(info) {
		return errors.New("installation directory is missing or is not a regular directory")
	}
	appPath := filepath.Join(installDir, "Agent-Hub.exe")
	if info, err := os.Lstat(appPath); err != nil || !info.Mode().IsRegular() || isReparsePoint(info) {
		return errors.New("installed Agent-Hub.exe could not be located as a regular file")
	}
	installerPath, err := filepath.Abs(request.InstallerPath)
	if err != nil { return err }
	if filepath.Dir(installerPath) != requestDir { return errors.New("installer must be staged beside the one-time handoff request") }
	if info, err := os.Lstat(installerPath); err != nil || !info.Mode().IsRegular() || isReparsePoint(info) {
		return errors.New("staged installer is missing or is not a regular file")
	}
	if request.AssetName != "Agent-Hub-amd64-installer.exe" || request.ParentPID <= 0 || request.ParentPID == os.Getpid() {
		return errors.New("update handoff contains invalid process or asset metadata")
	}

	keyring, err := releaseclient.LoadEmbeddedKeyring()
	if err != nil { return fmt.Errorf("trusted publisher keys are unavailable in the update helper: %w", err) }
	if err := verifyHandoff(request, installerPath, keyring); err != nil { return err }

	if err := waitForParent(uint32(request.ParentPID), 5*time.Minute); err != nil {
		return fmt.Errorf("waiting for Agent Hub to close: %w", err)
	}
	backupSuffix := make([]byte, 8)
	if _, err := rand.Read(backupSuffix); err != nil { return err }
	backupDir := installDir + ".agenthub-rollback-" + hex.EncodeToString(backupSuffix)
	if err := copyDirectory(installDir, backupDir); err != nil {
		_ = os.RemoveAll(backupDir)
		_ = exec.Command(appPath).Start()
		return fmt.Errorf("stage rollback copy: %w", err)
	}
	installer := exec.Command(installerPath, "/S", "/D="+installDir)
	installer.Dir = requestDir
	if output, err := installer.CombinedOutput(); err != nil {
		restoreErr := rollbackAndRestart(backupDir, installDir)
		return errors.Join(fmt.Errorf("NSIS installer failed: %w: %s", err, strings.TrimSpace(string(output))), restoreErr)
	}

	ackListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = rollbackAndRestart(backupDir, installDir)
		return fmt.Errorf("start startup acknowledgement listener: %w", err)
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		_ = ackListener.Close()
		_ = rollbackAndRestart(backupDir, installDir)
		return err
	}
	token := hex.EncodeToString(tokenBytes)
	acknowledged := make(chan struct{}, 1)
	server := &http.Server{
		ReadHeaderTimeout: 2*time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/ack" ||
				r.RemoteAddr == "" || !strings.HasPrefix(r.RemoteAddr, "127.0.0.1:") ||
				r.Header.Get("Authorization") != "Bearer "+token {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			select { case acknowledged <- struct{}{}: default: }
			w.WriteHeader(http.StatusNoContent)
		}),
	}
	go func() { _ = server.Serve(ackListener) }()
	newApp := exec.Command(appPath,
		"--agenthub-update-ack="+ackListener.Addr().String(),
		"--agenthub-update-token="+token,
	)
	newApp.Dir = installDir
	if err := newApp.Start(); err != nil {
		_ = server.Close()
		restoreErr := rollbackAndRestart(backupDir, installDir)
		return errors.Join(fmt.Errorf("launch updated Agent Hub: %w", err), restoreErr)
	}
	exited := make(chan error, 1)
	go func() { exited <- newApp.Wait() }()
	select {
	case <-acknowledged:
		_ = server.Close()
		_ = os.RemoveAll(backupDir)
		return nil
	case processErr := <-exited:
		_ = server.Close()
		restoreErr := rollbackAndRestart(backupDir, installDir)
		return errors.Join(fmt.Errorf("updated Agent Hub exited before startup confirmation: %v", processErr), restoreErr)
	case <-time.After(120*time.Second):
		_ = newApp.Process.Kill()
		<-exited
		_ = server.Close()
		restoreErr := rollbackAndRestart(backupDir, installDir)
		return errors.Join(errors.New("updated Agent Hub did not confirm startup within 120 seconds; previous version restored"), restoreErr)
	}
}

func waitForParent(pid uint32, timeout time.Duration) error {
	process, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, pid)
	if err != nil {
		if errors.Is(err, syscall.Errno(87)) { return nil }
		return err
	}
	defer syscall.CloseHandle(process)
	milliseconds := uint32(timeout / time.Millisecond)
	result, err := syscall.WaitForSingleObject(process, milliseconds)
	if err != nil { return err }
	if result == syscall.WAIT_OBJECT_0 { return nil }
	if result == syscall.WAIT_TIMEOUT { return errors.New("timed out waiting for parent process") }
	return fmt.Errorf("unexpected process wait result %d", result)
}

func copyDirectory(source, destination string) error {
	if err := os.Mkdir(destination, 0700); err != nil { return err }
	var fileCount int
	var totalBytes int64
	return filepath.WalkDir(source, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil { return walkErr }
		if current == source { return nil }
		relative, err := filepath.Rel(source, current)
		if err != nil { return err }
		target := filepath.Join(destination, relative)
		info, err := os.Lstat(current)
		if err != nil { return err }
		if info.Mode()&os.ModeType != 0 && !info.IsDir() && !info.Mode().IsRegular() || isReparsePoint(info) {
			return fmt.Errorf("unsupported file type or reparse point in installation: %s", relative)
		}
		fileCount++
		if fileCount > 10000 { return errors.New("installation backup exceeds the 10,000-entry safety limit") }
		if info.IsDir() { return os.Mkdir(target, info.Mode().Perm()) }
		totalBytes += info.Size()
		if totalBytes > 512*1024*1024 { return errors.New("installation backup exceeds the 512 MiB safety limit") }
		if !info.Mode().IsRegular() { return fmt.Errorf("non-regular installation file: %s", relative) }
		return copyRegularFile(current, target, info.Mode().Perm())
	})
}

func copyRegularFile(source, destination string, mode os.FileMode) error {
	in, err := os.Open(source)
	if err != nil { return err }
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil { return err }
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	return errors.Join(copyErr, closeErr)
}

func rollbackAndRestart(backup, install string) error {
	restoreErr := restoreDirectory(backup, install)
	if restoreErr != nil { return restoreErr }
	appPath := filepath.Join(install, "Agent-Hub.exe")
	if err := exec.Command(appPath).Start(); err != nil {
		return fmt.Errorf("previous version was restored but could not be restarted: %w", err)
	}
	return nil
}

func restoreDirectory(backup, install string) error {
	if _, err := os.Stat(backup); err != nil { return fmt.Errorf("rollback copy is unavailable: %w", err) }
	if err := os.RemoveAll(install); err != nil { return fmt.Errorf("remove failed installation: %w", err) }
	if err := os.Rename(backup, install); err != nil { return fmt.Errorf("restore previous installation: %w", err) }
	return nil
}

func scheduleCleanup(directory string) {
	// The helper executable is running from this directory and cannot delete itself.
	commandLine := "ping -n 3 127.0.0.1 >nul & rmdir /S /Q \"" + strings.ReplaceAll(directory, "\"", "") + "\""
	command := exec.Command("cmd.exe", "/C", commandLine)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = command.Start()
}

func showFailure(err error) {
	message, messageErr := syscall.UTF16PtrFromString("Agent Hub could not complete the update. The previous installation was restored when possible. Details: " + err.Error())
	title, titleErr := syscall.UTF16PtrFromString("Agent Hub Update")
	if messageErr != nil || titleErr != nil { return }
	user32 := syscall.NewLazyDLL("user32.dll")
	proc := user32.NewProc("MessageBoxW")
	_, _, _ = proc.Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(title)), 0x10)
}

func isReparsePoint(info os.FileInfo) bool {
	attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && attributes.FileAttributes&0x400 != 0
}

func verifyHandoff(request updater.HandoffRequest, installerPath string, keyring releasesecurity.Keyring) error {
	if request.AssetName != "Agent-Hub-amd64-installer.exe" {
		return errors.New("update handoff names an unexpected installer asset")
	}
	manifest, _, err := releasesecurity.VerifyManifest(request.Manifest, request.Signatures, keyring)
	if err != nil { return fmt.Errorf("independent publisher verification failed: %w", err) }
	if manifest.Channel != "stable" || manifest.Version != request.Version {
		return errors.New("update handoff version or channel does not match its signed manifest")
	}
	var installerAsset *releasesecurity.Asset
	for i := range manifest.Assets {
		if manifest.Assets[i].Name == request.AssetName { installerAsset = &manifest.Assets[i]; break }
	}
	if installerAsset == nil { return errors.New("signed manifest does not authorize the staged installer") }
	info, err := os.Lstat(installerPath)
	if err != nil || !info.Mode().IsRegular() || isReparsePoint(info) {
		return errors.New("staged installer is not a regular, non-reparse file")
	}
	installerFile, err := os.Open(installerPath)
	if err != nil { return err }
	verifyErr := releasesecurity.VerifyAsset(installerFile, *installerAsset)
	closeErr := installerFile.Close()
	if verifyErr != nil { return fmt.Errorf("installer digest verification failed: %w", verifyErr) }
	if closeErr != nil { return closeErr }
	return nil
}
