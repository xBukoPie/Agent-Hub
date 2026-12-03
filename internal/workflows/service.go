package workflows

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/xBukoPie/Agent-Hub/internal/agentruntime"
)

type ProfileRepository interface {
	Get(string) (agentruntime.AgentProfile, error)
}

type ScheduleReferenceChecker interface {
	HasWorkflowSchedules(string) (bool, error)
}

// Service exposes workflow definition management to the desktop application.
type Service struct {
	store *Store
	profiles ProfileRepository
	schedules ScheduleReferenceChecker
	lifecycleMu *sync.Mutex
}

func NewService(store *Store, profiles ProfileRepository) *Service {
	return &Service{store: store, profiles: profiles}
}

func (s *Service) SetLifecycleMutex(mu *sync.Mutex) {
	if s != nil {
		s.lifecycleMu = mu
	}
}

func (s *Service) SetScheduleReferenceChecker(checker ScheduleReferenceChecker) {
	if s != nil {
		s.schedules = checker
	}
}

func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s == nil || s.store == nil || s.profiles == nil {
		return errors.New("workflow service dependencies are unavailable")
	}
	return nil
}

func (s *Service) ListWorkflows() ([]Definition, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("workflow service is unavailable")
	}
	return s.store.List()
}

func (s *Service) GetWorkflow(id string) (Definition, error) {
	if s == nil || s.store == nil {
		return Definition{}, errors.New("workflow service is unavailable")
	}
	return s.store.Get(id)
}

func (s *Service) SaveWorkflow(definition Definition) (Definition, error) {
	if s == nil || s.store == nil || s.profiles == nil {
		return Definition{}, errors.New("workflow service is unavailable")
	}
	if err := definition.Validate(); err != nil {
		return Definition{}, err
	}
	for _, step := range definition.Steps {
		if _, err := s.profiles.Get(strings.TrimSpace(step.AgentID)); err != nil {
			return Definition{}, fmt.Errorf("%w: step %q references an unavailable Agent profile %q", ErrInvalidWorkflow, step.ID, step.AgentID)
		}
	}
	return s.store.Save(definition)
}

func (s *Service) DeleteWorkflow(id string) error {
	if s == nil || s.store == nil {
		return errors.New("workflow service is unavailable")
	}
	if s.lifecycleMu != nil {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
	}
	if s.schedules != nil {
		hasSchedules, err := s.schedules.HasWorkflowSchedules(strings.TrimSpace(id))
		if err != nil {
			return fmt.Errorf("check workflow schedules before deletion: %w", err)
		}
		if hasSchedules {
			return errors.New("delete this workflow's schedules before deleting the workflow")
		}
	}
	return s.store.Delete(id)
}
