package agentruntime

import (
	"context"
	"errors"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// ProfileService exposes persistent agent-profile CRUD independently from task
// execution. Profiles contain configuration only; they do not grant tools.
type ProfileService struct {
	store *ProfileStore
}

func NewProfileService(store *ProfileStore) *ProfileService {
	return &ProfileService{store: store}
}

func (s *ProfileService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s == nil || s.store == nil {
		return errors.New("agent profile storage is unavailable")
	}
	_, err := s.store.List()
	return err
}

func (s *ProfileService) ListAgentProfiles() ([]AgentProfile, error) {
	if s == nil || s.store == nil { return nil, errors.New("agent profile storage is unavailable") }
	return s.store.List()
}

func (s *ProfileService) GetAgentProfile(agentID string) (AgentProfile, error) {
	if s == nil || s.store == nil { return AgentProfile{}, errors.New("agent profile storage is unavailable") }
	return s.store.Get(strings.TrimSpace(agentID))
}

func (s *ProfileService) SaveAgentProfile(profile AgentProfile) (AgentProfile, error) {
	if s == nil || s.store == nil { return AgentProfile{}, errors.New("agent profile storage is unavailable") }
	return s.store.Save(profile)
}

func (s *ProfileService) DeleteAgentProfile(agentID string) error {
	if s == nil || s.store == nil { return errors.New("agent profile storage is unavailable") }
	return s.store.Delete(strings.TrimSpace(agentID))
}
