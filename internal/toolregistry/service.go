package toolregistry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/skills"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

type PolicyProvider func() executionpolicy.Policy

type Service struct {
	registry    *Registry
	permissions *PermissionStore
	ledger      *usageledger.Ledger
	audit       *AuditStore
	policy      PolicyProvider

	mu        sync.Mutex
	approvals map[string]approvalChallenge
	jobs      map[string]*executionJob
	jobOrder  []string
	wg        sync.WaitGroup
	closed    bool
	emit      func(string, any)
}

func NewService(registry *Registry, permissions *PermissionStore, ledger *usageledger.Ledger, audit *AuditStore, policy PolicyProvider) *Service {
	return &Service{registry: registry, permissions: permissions, ledger: ledger, audit: audit, policy: policy}
}

func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s == nil || s.registry == nil || s.permissions == nil || s.ledger == nil || s.audit == nil || s.policy == nil {
		return errors.New("tool authorization service dependencies are unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("tool service is already shut down")
	}
	if s.approvals == nil {
		s.approvals = make(map[string]approvalChallenge)
	}
	if s.jobs == nil {
		s.jobs = make(map[string]*executionJob)
	}
	return nil
}

func (s *Service) ServiceShutdown() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.closed = true
	for _, job := range s.jobs {
		if !job.finished && job.cancel != nil {
			job.cancel()
		}
	}
	s.mu.Unlock()
	s.wg.Wait()
	if s.audit != nil {
		return s.audit.Close()
	}
	return nil
}

func (s *Service) SetEventEmitter(emit func(string, any)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.emit = emit
	s.mu.Unlock()
}

func (s *Service) ListTools() []Definition {
	if s == nil || s.registry == nil {
		return []Definition{}
	}
	return s.registry.Definitions()
}


func (s *Service) RegisterDynamicTool(definition Definition, validate func(json.RawMessage) error, handler func(context.Context, json.RawMessage) (json.RawMessage, error)) error {
	if s == nil || s.registry == nil { return errors.New("tool authorization service is unavailable") }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed { return errors.New("tool authorization service is shutting down") }
	return RegisterDynamic(s.registry, definition, validate, handler)
}

// UnregisterDynamicTool removes a remote tool and cancels its active calls.
func (s *Service) UnregisterDynamicTool(toolID string) error {
	if s == nil || s.registry == nil { return errors.New("tool authorization service is unavailable") }
	if !strings.HasPrefix(toolID, "mcp.") { return errors.New("only namespaced MCP tools can be removed dynamically") }
	s.mu.Lock()
	for _, job := range s.jobs {
		if !job.finished && job.tool.definition.ID == toolID && job.cancel != nil { job.cancel() }
	}
	err := s.registry.UnregisterDynamic(toolID)
	s.mu.Unlock()
	return err
}

func (s *Service) GetAgentToolPermissions(agentID string) ([]string, error) {
	if s == nil || s.permissions == nil {
		return nil, errors.New("tool permission service is unavailable")
	}
	return s.permissions.List(agentID)
}

func (s *Service) SetAgentToolPermission(agentID, toolID string, allowed bool) error {
	if s == nil || s.registry == nil || s.permissions == nil {
		return errors.New("tool permission service is unavailable")
	}
	if err := skills.ValidateAgentID(strings.TrimSpace(agentID)); err != nil {
		return errors.New("a valid agent ID is required")
	}
	if _, ok := s.registry.get(toolID); !ok {
		return fmt.Errorf("tool %q is not registered", toolID)
	}
	if err := s.permissions.SetAllowed(agentID, toolID, allowed); err != nil {
		return err
	}
	if !allowed {
		s.mu.Lock()
		for _, job := range s.jobs {
			if !job.finished && job.agentID == strings.TrimSpace(agentID) && job.tool.definition.ID == toolID && job.cancel != nil {
				job.cancel()
			}
		}
		s.mu.Unlock()
	}
	return nil
}

// AuthorizeToolCall is a preflight only. It validates the typed input,
// per-agent grant, global execution policy, usage ceiling, and approval state.
// It never invokes a tool. A future runtime must repeat this check immediately
// before execution and record usage before calling the handler.
func (s *Service) AuthorizeToolCall(agentID, toolID, inputJSON string, userApprovalGranted bool) (AuthorizationDecision, error) {
	if s == nil || s.registry == nil || s.permissions == nil || s.ledger == nil || s.audit == nil || s.policy == nil {
		return AuthorizationDecision{}, errors.New("tool authorization service is unavailable")
	}
	agentID = strings.TrimSpace(agentID)
	if err := skills.ValidateAgentID(agentID); err != nil {
		return AuthorizationDecision{}, errors.New("a valid agent ID is required")
	}
	tool, ok := s.registry.get(toolID)
	if !ok {
		return AuthorizationDecision{}, fmt.Errorf("tool %q is not registered", toolID)
	}
	input := json.RawMessage(inputJSON)
	if err := s.registry.validateInput(toolID, input); err != nil {
		return AuthorizationDecision{}, err
	}
	permitted, err := s.permissions.Allowed(agentID, toolID)
	if err != nil {
		return AuthorizationDecision{}, err
	}
	decision, err := EvaluateAuthorization(s.policy(), s.ledger, tool.definition, permitted, userApprovalGranted, time.Now())
	if err != nil {
		return AuthorizationDecision{}, err
	}
	hash := sha256.Sum256(input)
	auditID, err := newAuditID()
	if err != nil {
		return AuthorizationDecision{}, err
	}
	record := AuditRecord{
		ID: auditID,
		AgentID: agentID,
		ToolID: toolID,
		InputSHA256: hex.EncodeToString(hash[:]),
		Status: decision.Status,
		Reasons: append([]string(nil), decision.Reasons...),
		OccurredAt: time.Now().UTC(),
	}
	if err := s.audit.Append(record); err != nil {
		return blockedDecision("tool-audit-write-failed"), fmt.Errorf("tool authorization failed closed because audit could not be written: %w", err)
	}
	return decision, nil
}

func newAuditID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate tool audit ID: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}
