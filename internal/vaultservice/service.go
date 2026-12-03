package vaultservice

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/vaultstore"
)

type Service struct {
	store *vaultstore.Store
	app *application.App
	unregisterGuard func(string) error
	lifecycleMu *sync.Mutex
}

func New(store *vaultstore.Store) *Service { return &Service{store: store} }

func (s *Service) SetApplication(app *application.App) {
	s.app = app
}

// SelectVaultDirectory opens the native folder picker. The selected path is
// returned to the frontend for explicit registration; no files are modified.
func (s *Service) SelectVaultDirectory() (string, error) {
	if s == nil || s.app == nil {
		return "", errors.New("native folder picker is unavailable")
	}
	path, err := s.app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title: "Select an existing Markdown Vault",
		Message: "Choose the folder you want to register as a Vault.",
		CanChooseDirectories: true,
		CanChooseFiles: false,
		CanCreateDirectories: false,
		AllowsMultipleSelection: false,
	})
	if err != nil {
		return "", err
	}
	return path.PromptForSingleSelection()
}

func (s *Service) SetUnregisterGuard(guard func(string) error) {
	s.unregisterGuard = guard
}

func (s *Service) SetLifecycleMutex(mu *sync.Mutex) {
	s.lifecycleMu = mu
}

func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s == nil || s.store == nil { return errors.New("vault service dependencies are unavailable") }
	return nil
}

func (s *Service) ServiceShutdown() error {
	if s == nil || s.store == nil { return nil }
	return s.store.Close()
}

func (s *Service) ListVaults() ([]vaultstore.Vault, error) { return s.store.List() }

func (s *Service) RegisterVault(name, rootPath string) (vaultstore.Vault, error) {
	return s.store.Register(name, rootPath)
}

func (s *Service) VerifyVault(id string) (vaultstore.Vault, error) {
	return s.store.Verify(strings.TrimSpace(id))
}

// UnregisterVault removes the registry entry only; the selected directory is untouched.
func (s *Service) UnregisterVault(id string) error {
	id = strings.TrimSpace(id)
	if s.lifecycleMu != nil {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
	}
	if s.unregisterGuard != nil {
		if err := s.unregisterGuard(id); err != nil {
			return err
		}
	}
	return s.store.Unregister(id)
}
