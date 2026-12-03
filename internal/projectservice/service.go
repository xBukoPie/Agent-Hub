package projectservice

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xBukoPie/Agent-Hub/internal/conversationstore"
	"github.com/xBukoPie/Agent-Hub/internal/mediaasset"
	"github.com/xBukoPie/Agent-Hub/internal/projectstore"
)

type Service struct {
	store *projectstore.Store
	conversations *conversationstore.Store
	mediaAssets *mediaasset.Store
	deleteGuard func(string) error
	lifecycleMu *sync.Mutex
	taskReferenceExists executionReferenceValidator
	runReferenceExists executionReferenceValidator
	taskReferenceCheck executionReferenceChecker
	runReferenceCheck executionReferenceChecker
}

func New(store *projectstore.Store, conversations *conversationstore.Store, mediaAssets *mediaasset.Store) *Service {
	return &Service{store: store, conversations: conversations, mediaAssets: mediaAssets}
}

func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s == nil || s.store == nil || s.conversations == nil || s.mediaAssets == nil {
		return errors.New("project service dependencies are unavailable")
	}
	return nil
}

func (s *Service) ServiceShutdown() error {
	if s == nil || s.store == nil { return nil }
	return s.store.Close()
}

func (s *Service) ListProjects(includeArchived bool) ([]projectstore.Project, error) {
	return s.store.List(includeArchived)
}

func (s *Service) GetProject(id string) (projectstore.Project, error) {
	return s.store.Get(id)
}

func (s *Service) CreateProject(name, description string) (projectstore.Project, error) {
	return s.store.Create(name, description)
}

func (s *Service) UpdateProject(id, name, description string) (projectstore.Project, error) {
	return s.store.Update(id, name, description)
}

func (s *Service) ArchiveProject(id string) (projectstore.Project, error) {
	if s.lifecycleMu != nil {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
	}
	return s.store.Archive(id)
}

func (s *Service) RestoreProject(id string) (projectstore.Project, error) {
	if s.lifecycleMu != nil {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
	}
	return s.store.Restore(id)
}

func (s *Service) SetDeleteGuard(guard func(string) error) {
	s.deleteGuard = guard
}

func (s *Service) SetLifecycleMutex(mu *sync.Mutex) {
	s.lifecycleMu = mu
}

// ReconcileDanglingReferences removes Project links whose source conversation or
// media asset no longer exists. It runs at startup and never deletes source data.
func (s *Service) ReconcileDanglingReferences() (int, int, error) {
	if s == nil || s.store == nil || s.conversations == nil || s.mediaAssets == nil {
		return 0, 0, errors.New("project reference reconciliation dependencies are unavailable")
	}
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	projects, err := s.store.List(true)
	if err != nil { return 0, 0, err }
	assets, err := s.mediaAssets.List()
	if err != nil { return 0, 0, err }
	availableAssets := make(map[string]struct{}, len(assets))
	for _, asset := range assets { availableAssets[asset.ID] = struct{}{} }
	removedConversations, removedAssets := 0, 0
	for _, project := range projects {
		associations, err := s.store.Associations(project.ID)
		if err != nil { return removedConversations, removedAssets, err }
		for _, conversationID := range associations.ConversationIDs {
			exists, err := s.conversations.Exists(conversationID)
			if err != nil { return removedConversations, removedAssets, err }
			if !exists {
				if err := s.store.RemoveConversationReferences(conversationID); err != nil { return removedConversations, removedAssets, err }
				removedConversations++
			}
		}
		for _, assetID := range associations.MediaAssetIDs {
			if _, exists := availableAssets[assetID]; !exists {
				if err := s.store.RemoveMediaAssetReferences(assetID); err != nil { return removedConversations, removedAssets, err }
				removedAssets++
			}
		}
	}
	return removedConversations, removedAssets, nil
}

func (s *Service) DeleteProject(id string) error {
	if s.lifecycleMu != nil {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
	}
	if s.deleteGuard != nil {
		if err := s.deleteGuard(strings.TrimSpace(id)); err != nil {
			return err
		}
	}
	return s.store.Delete(id)
}

func (s *Service) GetProjectAssociations(projectID string) (projectstore.Associations, error) {
	return s.store.Associations(strings.TrimSpace(projectID))
}

func (s *Service) AddConversationToProject(projectID, conversationID string) error {
	return s.SetConversationProjectContext(projectID, conversationID)
}

func (s *Service) RemoveConversationFromProject(projectID, conversationID string) error {
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	return s.store.RemoveConversation(projectID, conversationID)
}

// SetConversationProjectContext selects one active Project for a conversation.
// It also creates the Project's conversation association without removing any
// other existing Project associations.
func (s *Service) SetConversationProjectContext(projectID, conversationID string) error {
	projectID = strings.TrimSpace(projectID)
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" { return errors.New("conversation ID is required") }
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	exists, err := s.conversations.Exists(conversationID)
	if err != nil { return err }
	if !exists { return errors.New("conversation does not exist") }
	if projectID != "" {
		project, err := s.store.Get(projectID)
		if err != nil { return err }
		if project.ArchivedAt != nil { return errors.New("restore the project before selecting it as Chat context") }
	}
	return s.store.SetConversationProjectContext(projectID, conversationID)
}

func (s *Service) GetConversationProjectContext(conversationID string) (string, error) {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" { return "", errors.New("conversation ID is required") }
	exists, err := s.conversations.Exists(conversationID)
	if err != nil { return "", err }
	if !exists { return "", errors.New("conversation does not exist") }
	return s.store.ConversationProjectContext(conversationID)
}

func (s *Service) AddMediaAssetToProject(projectID, assetID string) error {
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	project, err := s.store.Get(projectID)
	if err != nil { return err }
	if project.ArchivedAt != nil { return errors.New("restore the project before adding a media asset") }
	assets, err := s.mediaAssets.List()
	if err != nil { return err }
	found := false
	for _, asset := range assets { if asset.ID == strings.TrimSpace(assetID) { found = true; break } }
	if !found { return errors.New("media asset does not exist") }
	return s.store.AddMediaAsset(projectID, assetID)
}

func (s *Service) RemoveMediaAssetFromProject(projectID, assetID string) error {
	if s.lifecycleMu != nil { s.lifecycleMu.Lock(); defer s.lifecycleMu.Unlock() }
	return s.store.RemoveMediaAsset(projectID, assetID)
}
