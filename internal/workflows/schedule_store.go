package workflows

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	scheduleStoreSchemaVersion = 1
	maxScheduleStoreBytes = 4 << 20
	MaxWorkflowSchedules = 100
)

var ErrScheduleNotFound = errors.New("workflow schedule not found")

type scheduleDocument struct {
	SchemaVersion int `json:"schemaVersion"`
	RuntimeMode   string `json:"runtimeMode"`
	Schedules     []WorkflowSchedule `json:"schedules"`
}

type ScheduleStore struct {
	path string
	mu sync.Mutex
}

func OpenScheduleStore(path string) (*ScheduleStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("workflow schedule storage path is required")
	}
	store := &ScheduleStore{path: path}
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, err := store.loadLocked(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *ScheduleStore) List() ([]WorkflowSchedule, error) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return nil, errors.New("workflow schedule store is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	return cloneSchedules(doc.Schedules), nil
}

func (s *ScheduleStore) Get(id string) (WorkflowSchedule, error) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return WorkflowSchedule{}, errors.New("workflow schedule store is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return WorkflowSchedule{}, err
	}
	for _, schedule := range doc.Schedules {
		if schedule.ID == strings.TrimSpace(id) {
			return cloneSchedule(schedule), nil
		}
	}
	return WorkflowSchedule{}, ErrScheduleNotFound
}

func (s *ScheduleStore) Save(schedule WorkflowSchedule) error {
	if err := schedule.Validate(); err != nil {
		return err
	}
	if schedule.NextRunAt.IsZero() {
		return fmt.Errorf("%w: next run time is required", ErrInvalidSchedule)
	}
	if s == nil || strings.TrimSpace(s.path) == "" {
		return errors.New("workflow schedule store is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return err
	}
	found := false
	for i := range doc.Schedules {
		if doc.Schedules[i].ID == schedule.ID {
			doc.Schedules[i] = cloneSchedule(schedule)
			found = true
			break
		}
	}
	if !found {
		if len(doc.Schedules) >= MaxWorkflowSchedules {
			return fmt.Errorf("workflow schedule store reached its %d-schedule limit", MaxWorkflowSchedules)
		}
		doc.Schedules = append(doc.Schedules, cloneSchedule(schedule))
	}
	return s.persistLocked(doc)
}

func (s *ScheduleStore) Delete(id string) error {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return errors.New("workflow schedule store is unavailable")
	}
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return err
	}
	for i, schedule := range doc.Schedules {
		if schedule.ID != id {
			continue
		}
		doc.Schedules = append(doc.Schedules[:i], doc.Schedules[i+1:]...)
		return s.persistLocked(doc)
	}
	return ErrScheduleNotFound
}

func (s *ScheduleStore) HasWorkflowSchedules(workflowID string) (bool, error) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return false, errors.New("workflow schedule store is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return false, err
	}
	for _, schedule := range doc.Schedules {
		if schedule.WorkflowID == strings.TrimSpace(workflowID) {
			return true, nil
		}
	}
	return false, nil
}

func (s *ScheduleStore) GetSettings() (WorkflowAutomationSettings, error) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return WorkflowAutomationSettings{}, errors.New("workflow schedule store is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return WorkflowAutomationSettings{}, err
	}
	return WorkflowAutomationSettings{RuntimeMode: doc.RuntimeMode}, nil
}

func (s *ScheduleStore) SetRuntimeMode(mode string) error {
	if mode != RuntimeModeAppOpen && mode != RuntimeModeBackground {
		return fmt.Errorf("invalid workflow runtime mode %q", mode)
	}
	if s == nil || strings.TrimSpace(s.path) == "" {
		return errors.New("workflow schedule store is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.loadLocked()
	if err != nil {
		return err
	}
	doc.RuntimeMode = mode
	return s.persistLocked(doc)
}

func (s *ScheduleStore) loadLocked() (scheduleDocument, error) {
	doc := scheduleDocument{
		SchemaVersion: scheduleStoreSchemaVersion,
		RuntimeMode: RuntimeModeAppOpen,
		Schedules: []WorkflowSchedule{},
	}
	file, err := os.Open(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return doc, nil
		}
		return scheduleDocument{}, fmt.Errorf("open workflow schedules: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxScheduleStoreBytes+1))
	if err != nil {
		return scheduleDocument{}, fmt.Errorf("read workflow schedules: %w", err)
	}
	if len(data) > maxScheduleStoreBytes {
		return scheduleDocument{}, errors.New("workflow schedule store exceeds the 4 MiB limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return scheduleDocument{}, fmt.Errorf("decode workflow schedules: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return scheduleDocument{}, errors.New("workflow schedule store contains multiple JSON values")
		}
		return scheduleDocument{}, fmt.Errorf("decode trailing workflow schedule data: %w", err)
	}
	if doc.SchemaVersion != scheduleStoreSchemaVersion {
		return scheduleDocument{}, fmt.Errorf("unsupported workflow schedule schema version %d", doc.SchemaVersion)
	}
	if doc.RuntimeMode != RuntimeModeAppOpen && doc.RuntimeMode != RuntimeModeBackground {
		return scheduleDocument{}, fmt.Errorf("invalid workflow runtime mode %q", doc.RuntimeMode)
	}
	if doc.Schedules == nil {
		doc.Schedules = []WorkflowSchedule{}
	}
	if len(doc.Schedules) > MaxWorkflowSchedules {
		return scheduleDocument{}, errors.New("workflow schedule store contains too many schedules")
	}
	seen := make(map[string]struct{}, len(doc.Schedules))
	for _, schedule := range doc.Schedules {
		if err := schedule.Validate(); err != nil {
			return scheduleDocument{}, err
		}
		if schedule.NextRunAt.IsZero() {
			return scheduleDocument{}, fmt.Errorf("%w: schedule %q has no next run time", ErrInvalidSchedule, schedule.ID)
		}
		if _, exists := seen[schedule.ID]; exists {
			return scheduleDocument{}, fmt.Errorf("duplicate workflow schedule ID %q", schedule.ID)
		}
		seen[schedule.ID] = struct{}{}
	}
	return doc, nil
}

func (s *ScheduleStore) persistLocked(doc scheduleDocument) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode workflow schedules: %w", err)
	}
	data = append(data, '\n')
	if len(data) > maxScheduleStoreBytes {
		return errors.New("workflow schedule store would exceed the 4 MiB limit")
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create workflow schedule directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".workflow-schedules-*.tmp")
	if err != nil {
		return fmt.Errorf("create workflow schedule temporary file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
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
		return fmt.Errorf("replace workflow schedule store: %w", err)
	}
	return nil
}
