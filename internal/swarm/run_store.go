package swarm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	runStoreSchemaVersion = 1
	maxRunStoreBytes = 32 << 20
	maxStoredRuns = 100
	DefaultRetainedTerminalRuns = 50
	RunHistoryWarningThreshold = 80
	RunHistoryCriticalThreshold = 90
)

var (
	ErrRunNotFound = errors.New("swarm run not found")
	ErrRunNotTerminal = errors.New("only terminal swarm runs can be deleted")
)

type RunNode struct {
	TaskID string `json:"taskId"`
	Status string `json:"status"`
	ChildTaskID string `json:"childTaskId,omitempty"`
	Message string `json:"message,omitempty"`
	StartedAt time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// Run retains an immutable definition snapshot and child task references.
// Model prompts and outputs remain in the existing agent task-history store.
type Run struct {
	ID string `json:"id"`
	DefinitionID string `json:"definitionId"`
	DefinitionName string `json:"definitionName"`
	Definition Definition `json:"definition"`
	Status string `json:"status"`
	CurrentNodeID string `json:"currentNodeId,omitempty"`
	Message string `json:"message,omitempty"`
	Nodes []RunNode `json:"nodes"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	StartedAt time.Time `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type RunRetentionSettings struct {
	Enabled bool `json:"enabled"`
	KeepRecent int `json:"keepRecent"`
}

func DefaultRunRetentionSettings() RunRetentionSettings {
	return RunRetentionSettings{Enabled:false, KeepRecent:DefaultRetainedTerminalRuns}
}

type RunHistoryInfo struct {
	StoredRuns int `json:"storedRuns"`
	Limit int `json:"limit"`
	WarningThreshold int `json:"warningThreshold"`
	CriticalThreshold int `json:"criticalThreshold"`
	WarningLevel string `json:"warningLevel"`
	Retention RunRetentionSettings `json:"retention"`
}

type runDocument struct {
	SchemaVersion int `json:"schemaVersion"`
	Runs []Run `json:"runs"`
	Retention RunRetentionSettings `json:"retention"`
}

// RunStore persists bounded parent-run state separately from child task history.
type RunStore struct {
	path string
	mu sync.Mutex
}

func OpenRunStore(path string) (*RunStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("swarm run storage path is required")
	}
	store := &RunStore{path: path}
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, err := store.loadLocked(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *RunStore) Create(run Run) error {
	return s.CreateProtecting(run, nil)
}

// CreateProtecting excludes coordinator IDs that are still executing from
// automatic cleanup, including runs whose visible status is already terminal
// while active children are being cancelled and drained.
func (s *RunStore) CreateProtecting(run Run, protectedIDs map[string]struct{}) error {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return errors.New("swarm run store is unavailable")
	}
	if err := validateRun(run); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return err
	}
	for _, existing := range doc.Runs {
		if existing.ID == run.ID {
			return fmt.Errorf("swarm run ID %q already exists", run.ID)
		}
	}
	if len(doc.Runs) >= maxStoredRuns {
		if !doc.Retention.Enabled {
			return fmt.Errorf("swarm run history has reached its %d-run limit; delete terminal runs or enable automatic retention", maxStoredRuns)
		}
		doc.Runs = pruneTerminalRunsForCapacity(doc.Runs, doc.Retention.KeepRecent, protectedIDs)
		if len(doc.Runs) >= maxStoredRuns {
			return fmt.Errorf("swarm run history is full and no inactive terminal runs are available for automatic cleanup; delete a terminal run manually")
		}
	}
	doc.Runs = append(doc.Runs, cloneRun(run))
	return s.persistLocked(doc)
}

func (s *RunStore) Get(id string) (Run, error) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return Run{}, errors.New("swarm run store is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return Run{}, err
	}
	for _, run := range doc.Runs {
		if run.ID == id {
			return cloneRun(run), nil
		}
	}
	return Run{}, ErrRunNotFound
}

func (s *RunStore) Save(run Run) error {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return errors.New("swarm run store is unavailable")
	}
	if err := validateRun(run); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return err
	}
	for i := range doc.Runs {
		if doc.Runs[i].ID == run.ID {
			doc.Runs[i] = cloneRun(run)
			return s.persistLocked(doc)
		}
	}
	return ErrRunNotFound
}

func (s *RunStore) List(limit int) ([]Run, error) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return nil, errors.New("swarm run store is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	items := make([]Run, len(doc.Runs))
	for i, run := range doc.Runs {
		items[i] = cloneRun(run)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID > items[j].ID
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

// RecoverInterrupted marks active and approval-waiting runs interrupted. It
// never resumes inference after process startup.
func (s *RunStore) RecoverInterrupted() error {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return errors.New("swarm run store is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return err
	}
	changed := false
	now := time.Now().UTC()
	for i := range doc.Runs {
		run := &doc.Runs[i]
		if run.Status != "running" && run.Status != "approval_required" {
			continue
		}
		run.Status = "interrupted"
		run.Message = "Application closed before this swarm run completed. Review child task history before starting a new run."
		run.UpdatedAt = now
		finished := now
		run.FinishedAt = &finished
		for j := range run.Nodes {
			if run.Nodes[j].Status == "running" || run.Nodes[j].Status == "approval_required" {
				run.Nodes[j].Status = "interrupted"
				run.Nodes[j].Message = "Application closed before this child task completed."
				run.Nodes[j].FinishedAt = &finished
			}
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return s.persistLocked(doc)
}


func (s *RunStore) Delete(id string) error {
	if s == nil || strings.TrimSpace(s.path) == "" { return errors.New("swarm run store is unavailable") }
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil { return err }
	for i, run := range doc.Runs {
		if run.ID != id { continue }
		if !terminalRunStatus(run.Status) { return ErrRunNotTerminal }
		doc.Runs = append(doc.Runs[:i], doc.Runs[i+1:]...)
		return s.persistLocked(doc)
	}
	return ErrRunNotFound
}

func (s *RunStore) GetRetentionSettings() (RunRetentionSettings, error) {
	if s == nil || strings.TrimSpace(s.path) == "" { return RunRetentionSettings{}, errors.New("swarm run store is unavailable") }
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil { return RunRetentionSettings{}, err }
	return doc.Retention, nil
}

func (s *RunStore) UpdateRetentionSettings(settings RunRetentionSettings) error {
	if s == nil || strings.TrimSpace(s.path) == "" { return errors.New("swarm run store is unavailable") }
	if err := validateRunRetentionSettings(settings); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil { return err }
	doc.Retention = settings
	return s.persistLocked(doc)
}

func (s *RunStore) HistoryInfo() (RunHistoryInfo, error) {
	if s == nil || strings.TrimSpace(s.path) == "" { return RunHistoryInfo{}, errors.New("swarm run store is unavailable") }
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil { return RunHistoryInfo{}, err }
	info := RunHistoryInfo{StoredRuns:len(doc.Runs), Limit:maxStoredRuns, WarningThreshold:RunHistoryWarningThreshold, CriticalThreshold:RunHistoryCriticalThreshold, Retention:doc.Retention}
	if info.StoredRuns >= info.CriticalThreshold { info.WarningLevel = "critical" } else if info.StoredRuns >= info.WarningThreshold { info.WarningLevel = "warning" }
	return info, nil
}

func validateRunRetentionSettings(settings RunRetentionSettings) error {
	if settings.KeepRecent < 1 || settings.KeepRecent > maxStoredRuns {
		return fmt.Errorf("automatic retention must keep between 1 and %d terminal runs", maxStoredRuns)
	}
	return nil
}

func pruneTerminalRunsForCapacity(runs []Run, keepRecent int, protectedIDs map[string]struct{}) []Run {
	terminal := make([]Run, 0, len(runs))
	eligible := make([]Run, 0, len(runs))
	for _, run := range runs {
		if !terminalRunStatus(run.Status) { continue }
		terminal = append(terminal, run)
		if _, protected := protectedIDs[run.ID]; !protected { eligible = append(eligible, run) }
	}
	sort.Slice(eligible, func(i, j int) bool {
		if eligible[i].CreatedAt.Equal(eligible[j].CreatedAt) { return eligible[i].ID < eligible[j].ID }
		return eligible[i].CreatedAt.Before(eligible[j].CreatedAt)
	})
	remove := make(map[string]struct{})
	removeForRetention := len(terminal)-keepRecent
	if removeForRetention > len(eligible) { removeForRetention = len(eligible) }
	for i := 0; i < removeForRetention; i++ { remove[eligible[i].ID] = struct{}{} }
	remaining := len(runs)-len(remove)
	for _, run := range eligible {
		if remaining < maxStoredRuns { break }
		if _, alreadyRemoved := remove[run.ID]; alreadyRemoved { continue }
		remove[run.ID] = struct{}{}
		remaining--
	}
	if len(remove) == 0 { return runs }
	kept := make([]Run, 0, len(runs)-len(remove))
	for _, run := range runs { if _, deleted := remove[run.ID]; !deleted { kept = append(kept, run) } }
	return kept
}

func (s *RunStore) loadLocked() (runDocument, error) {
	doc := runDocument{SchemaVersion: runStoreSchemaVersion, Runs: []Run{}, Retention:DefaultRunRetentionSettings()}
	file, err := os.Open(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return doc, nil
		}
		return runDocument{}, fmt.Errorf("open swarm run history: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxRunStoreBytes+1))
	if err != nil {
		return runDocument{}, fmt.Errorf("read swarm run history: %w", err)
	}
	if len(data) > maxRunStoreBytes {
		return runDocument{}, errors.New("swarm run history exceeds the 32 MiB limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return runDocument{}, fmt.Errorf("decode swarm run history: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return runDocument{}, errors.New("swarm run history contains multiple JSON values")
		}
		return runDocument{}, fmt.Errorf("decode trailing swarm run data: %w", err)
	}
	if doc.SchemaVersion != runStoreSchemaVersion {
		return runDocument{}, fmt.Errorf("unsupported swarm run schema version %d", doc.SchemaVersion)
	}
	if doc.Runs == nil {
		doc.Runs = []Run{}
	}
	if doc.Retention.KeepRecent == 0 {
		doc.Retention = DefaultRunRetentionSettings()
	}
	if err := validateRunRetentionSettings(doc.Retention); err != nil {
		return runDocument{}, err
	}
	if len(doc.Runs) > maxStoredRuns {
		return runDocument{}, errors.New("swarm run history contains too many records")
	}
	seen := make(map[string]struct{}, len(doc.Runs))
	for _, run := range doc.Runs {
		if err := validateRun(run); err != nil {
			return runDocument{}, err
		}
		if _, exists := seen[run.ID]; exists {
			return runDocument{}, fmt.Errorf("duplicate swarm run ID %q", run.ID)
		}
		seen[run.ID] = struct{}{}
	}
	return doc, nil
}

func (s *RunStore) persistLocked(doc runDocument) error {
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode swarm run history: %w", err)
	}
	encoded = append(encoded, '\n')
	if len(encoded) > maxRunStoreBytes {
		return errors.New("swarm run history would exceed the 32 MiB limit")
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create swarm run directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".swarm-runs-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary swarm run file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(encoded); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, s.path); err != nil {
		return fmt.Errorf("replace swarm run history: %w", err)
	}
	return nil
}

func validateRun(run Run) error {
	if !validIdentifier(run.ID) || !validIdentifier(run.DefinitionID) {
		return errors.New("invalid swarm run identity")
	}
	if err := run.Definition.Validate(); err != nil {
		return fmt.Errorf("invalid swarm run definition snapshot: %w", err)
	}
	if run.Definition.ID != run.DefinitionID || run.Definition.Name != run.DefinitionName {
		return errors.New("swarm run definition metadata does not match its snapshot")
	}
	switch run.Status {
	case "running", "approval_required", "completed", "failed", "blocked", "cancelled", "interrupted":
	default:
		return fmt.Errorf("invalid swarm run status %q", run.Status)
	}
	if len(run.Nodes) != len(run.Definition.Tasks) {
		return errors.New("swarm run node count does not match its definition")
	}
	known := make(map[string]struct{}, len(run.Definition.Tasks))
	for _, task := range run.Definition.Tasks {
		known[task.ID] = struct{}{}
	}
	seen := make(map[string]struct{}, len(run.Nodes))
	for _, node := range run.Nodes {
		if _, ok := known[node.TaskID]; !ok {
			return fmt.Errorf("unknown swarm run node %q", node.TaskID)
		}
		if _, ok := seen[node.TaskID]; ok {
			return fmt.Errorf("duplicate swarm run node %q", node.TaskID)
		}
		seen[node.TaskID] = struct{}{}
		switch node.Status {
		case "pending", "running", "approval_required", "completed", "failed", "blocked", "cancelled", "interrupted":
		default:
			return fmt.Errorf("invalid swarm run node status %q", node.Status)
		}
		if len(node.ChildTaskID) > 128 {
			return errors.New("swarm child task ID exceeds the task-history limit")
		}
	}
	if run.CurrentNodeID != "" {
		if _, ok := known[run.CurrentNodeID]; !ok {
			return errors.New("swarm run references an unknown current node")
		}
	}
	return nil
}

func cloneRun(run Run) Run {
	run.Definition = cloneDefinition(run.Definition)
	run.Nodes = append([]RunNode(nil), run.Nodes...)
	if run.FinishedAt != nil {
		finished := *run.FinishedAt
		run.FinishedAt = &finished
	}
	for i := range run.Nodes {
		if run.Nodes[i].FinishedAt != nil {
			finished := *run.Nodes[i].FinishedAt
			run.Nodes[i].FinishedAt = &finished
		}
	}
	return run
}
