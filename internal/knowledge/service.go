package knowledge

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/projectstore"
	"github.com/xBukoPie/Agent-Hub/internal/vaultstore"
)

type Service struct {
	associations *AssociationStore
	projects     *projectstore.Store
	vaults       *vaultstore.Store
	lifecycleMu  *sync.Mutex
}

func NewService(associations *AssociationStore, projects *projectstore.Store, vaults *vaultstore.Store) *Service {
	return &Service{associations: associations, projects: projects, vaults: vaults}
}

func (s *Service) SetLifecycleMutex(mu *sync.Mutex) {
	s.lifecycleMu = mu
}

func (s *Service) lockLifecycle() func() {
	if s.lifecycleMu == nil {
		return func() {}
	}
	s.lifecycleMu.Lock()
	return s.lifecycleMu.Unlock
}

func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s == nil || s.associations == nil || s.projects == nil || s.vaults == nil {
		return errors.New("Knowledge service dependencies are unavailable")
	}
	return nil
}

func (s *Service) ServiceShutdown() error {
	if s == nil || s.associations == nil {
		return nil
	}
	return s.associations.Close()
}

func (s *Service) GetProjectVaultAssociations(projectID string) ([]ProjectVaultAssociation, error) {
	unlock := s.lockLifecycle()
	defer unlock()
	projectID = strings.TrimSpace(projectID)
	if _, err := s.projects.Get(projectID); err != nil {
		return nil, err
	}
	return s.associations.ListForProject(projectID)
}

func (s *Service) AssociateVaultWithProject(projectID, vaultID string) (ProjectVaultAssociation, error) {
	unlock := s.lockLifecycle()
	defer unlock()
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	project, err := s.projects.Get(projectID)
	if err != nil {
		return ProjectVaultAssociation{}, err
	}
	if project.ArchivedAt != nil {
		return ProjectVaultAssociation{}, ErrProjectArchived
	}
	vault, err := s.vaults.Verify(vaultID)
	if err != nil {
		return ProjectVaultAssociation{}, err
	}
	if vault.Status != vaultstore.StatusAvailable {
		return ProjectVaultAssociation{}, errors.New("the Vault root changed or is unavailable; re-register or restore the original directory before associating it")
	}
	return s.associations.Add(projectID, vaultID)
}

func (s *Service) SetProjectVaultScopes(projectID, vaultID string, scopes []string) (ProjectVaultAssociation, error) {
	unlock := s.lockLifecycle()
	defer unlock()
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	project, err := s.projects.Get(projectID)
	if err != nil {
		return ProjectVaultAssociation{}, err
	}
	if project.ArchivedAt != nil {
		return ProjectVaultAssociation{}, ErrProjectArchived
	}
	if _, err := s.vaults.Get(vaultID); err != nil {
		return ProjectVaultAssociation{}, err
	}
	return s.associations.SetScopes(projectID, vaultID, scopes)
}

func (s *Service) RemoveVaultFromProject(projectID, vaultID string) error {
	unlock := s.lockLifecycle()
	defer unlock()
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	if _, err := s.projects.Get(projectID); err != nil {
		return err
	}
	// Detaching is allowed for archived Projects so users can clean up references
	// before permanent deletion. Adding or changing scopes remains prohibited.
	return s.associations.Remove(projectID, vaultID)
}

// ListProjectMarkdown resolves the Project's persisted allowlist on the backend.
// The caller cannot supply broader scopes to this method.
func (s *Service) ListProjectMarkdown(projectID, vaultID string) ([]MarkdownFile, error) {
	unlock := s.lockLifecycle()
	defer unlock()
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	if _, err := s.projects.Get(projectID); err != nil {
		return nil, err
	}
	association, err := s.associations.Get(projectID, vaultID)
	if err != nil {
		return nil, err
	}
	vault, err := s.vaults.Verify(vaultID)
	if err != nil {
		return nil, err
	}
	if vault.Status != vaultstore.StatusAvailable {
		return nil, errors.New("Vault root changed or is unavailable; browsing is blocked until it is revalidated")
	}
	return ListMarkdown(vault.RootPath, association.Scopes)
}

// ReadProjectMarkdown rechecks the persisted Project allowlist for every read.
func (s *Service) ReadProjectMarkdown(projectID, vaultID, relativePath string) (string, error) {
	unlock := s.lockLifecycle()
	defer unlock()
	projectID, vaultID = strings.TrimSpace(projectID), strings.TrimSpace(vaultID)
	if _, err := s.projects.Get(projectID); err != nil {
		return "", err
	}
	association, err := s.associations.Get(projectID, vaultID)
	if err != nil {
		return "", err
	}
	vault, err := s.vaults.Verify(vaultID)
	if err != nil {
		return "", err
	}
	if vault.Status != vaultstore.StatusAvailable {
		return "", errors.New("Vault root changed or is unavailable; reading is blocked until it is revalidated")
	}
	content, err := ReadMarkdown(vault.RootPath, relativePath, association.Scopes)
	if err != nil {
		return "", err
	}
	return string(content), nil

 // ListVaultTree exposes directory metadata for the explicit permission picker.
 // It never returns note contents and skips symlinks and directory aliases.
 func (s *Service) ListVaultTree(vaultID, relativeDir string) ([]VaultTreeEntry, error) {
 	unlock := s.lockLifecycle()
 	defer unlock()
 	vault, err := s.vaults.Verify(strings.TrimSpace(vaultID))
 	if err != nil { return nil, err }
 	if vault.Status != vaultstore.StatusAvailable {
 		return nil, errors.New("Vault root changed or is unavailable; browsing is blocked until it is revalidated")
 	}
 	return ListVaultTree(vault.RootPath, relativeDir)
 }

}
