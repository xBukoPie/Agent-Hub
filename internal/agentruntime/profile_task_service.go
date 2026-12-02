package agentruntime

import (
	"errors"
	"strings"

	"github.com/xBukoPie/Agent-Hub/internal/skills"
)

var ErrProfileModelRequired = errors.New("the agent profile must define a provider and model, or the task must supply an override")

// ProfileTaskInput references a saved profile. Provider/model overrides are
// optional; agent identity, instructions, and skill assignments always come
// from the persisted profile.
type ProfileTaskInput struct {
	TaskID string `json:"taskId"`
	AgentID string `json:"agentId"`
	Task string `json:"task"`
	ProviderID string `json:"providerId,omitempty"`
	ModelID string `json:"modelId,omitempty"`
	Consent bool `json:"consent"`
}

// ProfileTaskService is the only task-launch path exposed to the UI. It
// resolves the profile on the backend so callers cannot substitute agent
// instructions or skill assignments in the request.
type ProfileTaskService struct {
	profiles *ProfileStore
	runtime *Service
}

func NewProfileTaskService(profiles *ProfileStore, runtime *Service) *ProfileTaskService {
	return &ProfileTaskService{profiles: profiles, runtime: runtime}
}

func (s *ProfileTaskService) RunProfileTask(input ProfileTaskInput) (TaskResult, error) {
	if s == nil || s.profiles == nil || s.runtime == nil {
		return TaskResult{}, errors.New("profile task service is unavailable")
	}
	agentID := strings.TrimSpace(input.AgentID)
	if err := skills.ValidateAgentID(agentID); err != nil {
		return TaskResult{}, errors.New("a valid saved agent profile ID is required")
	}
	profile, err := s.profiles.Get(agentID)
	if err != nil {
		return TaskResult{}, err
	}
	providerID := strings.TrimSpace(input.ProviderID)
	if providerID == "" {
		providerID = profile.ProviderID
	}
	modelID := strings.TrimSpace(input.ModelID)
	if modelID == "" {
		modelID = profile.ModelID
	}
	if providerID == "" || modelID == "" {
		return TaskResult{}, ErrProfileModelRequired
	}
	return s.runtime.RunTask(RunTaskInput{
		TaskID: input.TaskID,
		AgentID: profile.ID,
		AgentName: profile.Name,
		AgentInstructions: profile.Instructions,
		ProviderID: providerID,
		ModelID: modelID,
		Task: input.Task,
		SkillNames: append([]string(nil), profile.SkillNames...),
		Consent: input.Consent,
	})
}

func (s *ProfileTaskService) CancelProfileTask(taskID string) bool {
	return s != nil && s.runtime != nil && s.runtime.CancelTask(taskID)
}
