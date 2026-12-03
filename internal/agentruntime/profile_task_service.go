package agentruntime

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/xBukoPie/Agent-Hub/internal/skills"
	"github.com/xBukoPie/Agent-Hub/internal/knowledge"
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
	Auto bool `json:"auto,omitempty"`
	KnowledgeProjectID string `json:"knowledgeProjectId,omitempty"`
	KnowledgeQuery string `json:"knowledgeQuery,omitempty"`
}

// ProfileTaskService resolves saved profile configuration and persists the
// lifecycle and result of each task before returning it to the frontend.
type KnowledgeSearcher interface {
	SearchProjectKnowledge(projectID, query string, limit int) (knowledge.KnowledgeSearchResponse, error)
}

type ProfileTaskService struct {
	profiles *ProfileStore
	runtime *Service
	history *TaskHistoryStore
	knowledge KnowledgeSearcher
	mu sync.Mutex
	wg sync.WaitGroup
	closed bool
}

func NewProfileTaskService(profiles *ProfileStore, runtime *Service, history *TaskHistoryStore) *ProfileTaskService {
	return &ProfileTaskService{profiles: profiles, runtime: runtime, history: history}
}

// SetKnowledgeSearcher injects the local service that enforces Project/Vault scopes.
func (s *ProfileTaskService) SetKnowledgeSearcher(searcher KnowledgeSearcher) {
	s.knowledge = searcher
}

func (s *ProfileTaskService) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	if s == nil || s.profiles == nil || s.runtime == nil || s.history == nil {
		return errors.New("profile task service is unavailable")
	}
	return s.runtime.ServiceStartup(ctx, options)
}

func (s *ProfileTaskService) ServiceShutdown() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	var shutdownErr error
	if s.runtime != nil {
		shutdownErr = s.runtime.ServiceShutdown()
	}
	s.wg.Wait()
	if s.history != nil {
		shutdownErr = errors.Join(shutdownErr, s.history.Close())
	}
	return shutdownErr
}

func (s *ProfileTaskService) RunProfileTask(input ProfileTaskInput) (TaskResult, error) {
	return s.RunProfileTaskContext(context.Background(), input)
}

// RunProfileTaskContext carries orchestration cancellation into the runtime
// without bypassing profile resolution or task-history persistence.
func (s *ProfileTaskService) RunProfileTaskContext(ctx context.Context, input ProfileTaskInput) (TaskResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if s == nil || s.profiles == nil || s.runtime == nil || s.history == nil {
		return TaskResult{}, errors.New("profile task service is unavailable")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return TaskResult{}, errors.New("profile task service is shutting down")
	}
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()

	agentID := strings.TrimSpace(input.AgentID)
	if err := skills.ValidateAgentID(agentID); err != nil {
		return TaskResult{}, errors.New("a valid saved agent profile ID is required")
	}
	profile, err := s.profiles.Get(agentID)
	if err != nil {
		return TaskResult{}, err
	}
	providerID := strings.TrimSpace(input.ProviderID)
	modelID := strings.TrimSpace(input.ModelID)
	if !input.Auto {
		if providerID == "" { providerID = profile.ProviderID }
		if modelID == "" { modelID = profile.ModelID }
		if providerID == "" || modelID == "" {
			return TaskResult{}, ErrProfileModelRequired
		}
	} else if (providerID == "") != (modelID == "") {
		return TaskResult{}, errors.New("automatic approval retries must pin both provider and model IDs")
	}
	knowledgeProjectID := strings.TrimSpace(input.KnowledgeProjectID)
	knowledgeQuery := strings.TrimSpace(input.KnowledgeQuery)
	var knowledgeReferences []knowledge.KnowledgeSearchResult
	if (knowledgeProjectID == "") != (knowledgeQuery == "") {
		return TaskResult{}, errors.New("select a Project and enter a Knowledge search query together")
	}
	if knowledgeProjectID != "" {
		if s.knowledge == nil {
			return TaskResult{}, errors.New("Project Knowledge retrieval is unavailable")
		}
		search, searchErr := s.knowledge.SearchProjectKnowledge(knowledgeProjectID, knowledgeQuery, 8)
		if searchErr != nil {
			return TaskResult{}, errors.New("search Project Knowledge: " + searchErr.Error())
		}
		if len(search.Results) == 0 {
			return TaskResult{}, errors.New("no current indexed Knowledge notes matched that query; build or refresh the Project's Vault index, or change the search query")
		}
		knowledgeReferences = search.Results
	}
	runInput := RunTaskInput{
		TaskID: strings.TrimSpace(input.TaskID),
		AgentID: profile.ID,
		AgentName: profile.Name,
		AgentInstructions: profile.Instructions,
		ProviderID: providerID,
		ModelID: modelID,
		Task: strings.TrimSpace(input.Task),
		SkillNames: append([]string(nil), profile.SkillNames...),
		Consent: input.Consent,
		Auto: input.Auto,
		KnowledgeReferences: knowledgeReferences,
	}
	if err := validateInput(runInput); err != nil {
		return TaskResult{}, err
	}
	record := TaskHistorySummary{
		TaskID: runInput.TaskID,
		AgentID: profile.ID,
		AgentName: profile.Name,
		ProviderID: providerID,
		ModelID: modelID,
		Task: runInput.Task,
	}
	if err := s.history.StartOrResume(record, input.Consent); err != nil {
		return TaskResult{}, err
	}
	result, runErr := s.runtime.RunTaskContext(ctx, runInput)
	if finishErr := s.history.Finish(runInput.TaskID, result, runErr); finishErr != nil {
		if runErr != nil {
			return result, errors.Join(runErr, errors.New("task history could not be finalized: "+finishErr.Error()))
		}
		return result, errors.New("task execution returned, but its history could not be finalized: " + finishErr.Error())
	}
	if runErr != nil {
		return result, runErr
	}
	return result, nil
}

// HasPendingToolApproval distinguishes an in-memory tool approval from a
// provider-consent pause without exposing approval tokens or continuation data.
func (s *ProfileTaskService) HasPendingToolApproval(taskID string) bool {
	return s != nil && s.runtime != nil && s.runtime.HasPendingToolApproval(taskID)
}

// GetPendingToolApproval supports approval UI for tasks started by a swarm.
// It never exposes the backend-only approval token.
func (s *ProfileTaskService) GetPendingToolApproval(taskID string) (PendingToolApproval, bool) {
	if s == nil || s.runtime == nil {
		return PendingToolApproval{}, false
	}
	return s.runtime.GetPendingToolApproval(taskID)
}

func (s *ProfileTaskService) CancelProfileTask(taskID string) bool {
	if s == nil || s.runtime == nil || s.history == nil {
		return false
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return false
	}
	if s.runtime.CancelTask(taskID) {
		return true
	}
	// Pending tool approvals are in-memory continuations. Discard the exact
	// continuation before marking the persisted child task cancelled.
	s.runtime.RejectPendingToolTask(taskID)
	return s.history.CancelAwaitingApproval(taskID) == nil
}
