package workflows

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	schedulerPollInterval = 15 * time.Second
	scheduleDispatchGrace = time.Minute
)

type ScheduledWorkflowRunner interface {
	StartWorkflowRun(string) (Run, error)
	HasActiveRun() (bool, error)
}

type SchedulerService struct {
	store       *ScheduleStore
	definitions *Store
	runner      ScheduledWorkflowRunner

	mu        sync.Mutex
	processMu sync.Mutex
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	onModeChanged func(string)
	onError func(error)
	lifecycleMu *sync.Mutex
}

func NewSchedulerService(store *ScheduleStore, definitions *Store, runner ScheduledWorkflowRunner) *SchedulerService {
	return &SchedulerService{store: store, definitions: definitions, runner: runner}
}

func (s *SchedulerService) SetLifecycleMutex(mu *sync.Mutex) {
	if s == nil { return }
	s.mu.Lock()
	s.lifecycleMu = mu
	s.mu.Unlock()
}

func (s *SchedulerService) SetErrorHandler(callback func(error)) {
	if s == nil { return }
	s.mu.Lock()
	s.onError = callback
	s.mu.Unlock()
}

func (s *SchedulerService) SetRuntimeModeChanged(callback func(string)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onModeChanged = callback
	s.mu.Unlock()
}

func (s *SchedulerService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if s == nil || s.store == nil || s.definitions == nil || s.runner == nil {
		return errors.New("workflow scheduler dependencies are unavailable")
	}
	if err := s.advanceMissedSchedules(time.Now()); err != nil {
		return err
	}
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return nil
	}
	if ctx == nil { ctx = context.Background() }
	workerCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.wg.Add(1)
	s.mu.Unlock()
	go s.loop(workerCtx)
	return nil
}

func (s *SchedulerService) ServiceShutdown() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		s.wg.Wait()
	}
	return nil
}

func (s *SchedulerService) loop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(schedulerPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := s.processDue(now); err != nil {
				s.mu.Lock()
				handler := s.onError
				s.mu.Unlock()
				if handler != nil { handler(err) }
			}
		}
	}
}

func (s *SchedulerService) ListWorkflowSchedules() ([]WorkflowSchedule, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("workflow scheduler is unavailable")
	}
	return s.store.List()
}

func (s *SchedulerService) SaveWorkflowSchedule(schedule WorkflowSchedule) (WorkflowSchedule, error) {
	if s == nil || s.store == nil || s.definitions == nil {
		return WorkflowSchedule{}, errors.New("workflow scheduler is unavailable")
	}
	if s.lifecycleMu != nil {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
	}
	if err := schedule.Validate(); err != nil {
		return WorkflowSchedule{}, err
	}
	if _, err := s.definitions.Get(schedule.WorkflowID); err != nil {
		return WorkflowSchedule{}, fmt.Errorf("%w: referenced workflow is unavailable", ErrInvalidSchedule)
	}
	if previous, err := s.store.Get(schedule.ID); err == nil {
		schedule.LastRunAt = previous.LastRunAt
		schedule.LastRunID = previous.LastRunID
		schedule.LastOutcome = previous.LastOutcome
		schedule.LastMessage = previous.LastMessage
	} else if !errors.Is(err, ErrScheduleNotFound) {
		return WorkflowSchedule{}, err
	}
	next, err := NextOccurrence(time.Now(), schedule)
	if err != nil {
		return WorkflowSchedule{}, err
	}
	schedule.NextRunAt = next
	if err := s.store.Save(schedule); err != nil {
		return WorkflowSchedule{}, err
	}
	return s.store.Get(schedule.ID)
}

func (s *SchedulerService) SetWorkflowScheduleEnabled(id string, enabled bool) (WorkflowSchedule, error) {
	if s == nil || s.store == nil {
		return WorkflowSchedule{}, errors.New("workflow scheduler is unavailable")
	}
	if s.lifecycleMu != nil {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
	}
	schedule, err := s.store.Get(id)
	if err != nil {
		return WorkflowSchedule{}, err
	}
	schedule.Enabled = enabled
	if enabled {
		schedule.NextRunAt, err = NextOccurrence(time.Now(), schedule)
		if err != nil {
			return WorkflowSchedule{}, err
		}
	}
	if err := s.store.Save(schedule); err != nil {
		return WorkflowSchedule{}, err
	}
	return s.store.Get(id)
}

func (s *SchedulerService) DeleteWorkflowSchedule(id string) error {
	if s == nil || s.store == nil {
		return errors.New("workflow scheduler is unavailable")
	}
	if s.lifecycleMu != nil {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
	}
	return s.store.Delete(id)
}

func (s *SchedulerService) GetWorkflowAutomationSettings() (WorkflowAutomationSettings, error) {
	if s == nil || s.store == nil {
		return WorkflowAutomationSettings{}, errors.New("workflow scheduler is unavailable")
	}
	return s.store.GetSettings()
}

func (s *SchedulerService) UpdateWorkflowAutomationSettings(settings WorkflowAutomationSettings) (WorkflowAutomationSettings, error) {
	if s == nil || s.store == nil {
		return WorkflowAutomationSettings{}, errors.New("workflow scheduler is unavailable")
	}
	if err := s.store.SetRuntimeMode(settings.RuntimeMode); err != nil {
		return WorkflowAutomationSettings{}, err
	}
	s.mu.Lock()
	callback := s.onModeChanged
	s.mu.Unlock()
	if callback != nil {
		callback(settings.RuntimeMode)
	}
	return s.store.GetSettings()
}

func (s *SchedulerService) advanceMissedSchedules(now time.Time) error {
	if s.lifecycleMu != nil {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
	}
	items, err := s.store.List()
	if err != nil {
		return err
	}
	for _, schedule := range items {
		changed := false
		if schedule.LastOutcome == "starting" {
			schedule.LastOutcome = "interrupted"
			schedule.LastMessage = "Agent Hub stopped while dispatching this scheduled workflow. No automatic retry was started."
			changed = true
		}
		if !schedule.Enabled || schedule.NextRunAt.After(now) {
			if changed {
				if err := s.store.Save(schedule); err != nil {
					return err
				}
			}
			continue
		}
		next, err := NextOccurrence(now, schedule)
		if err != nil {
			schedule.Enabled = false
			schedule.LastOutcome = "schedule_error"
			schedule.LastMessage = err.Error()
		} else {
			schedule.NextRunAt = next
			if !changed {
				schedule.LastOutcome = "missed"
				schedule.LastMessage = "Missed occurrence skipped while Agent Hub was not running. No catch-up run was started."
			}
		}
		if err := s.store.Save(schedule); err != nil {
			return err
		}
	}
	return nil
}

func (s *SchedulerService) processDue(now time.Time) error {
	if s == nil || s.store == nil || s.runner == nil {
		return errors.New("workflow scheduler is unavailable")
	}
	s.processMu.Lock()
	defer s.processMu.Unlock()
	if s.lifecycleMu != nil {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
	}
	items, err := s.store.List()
	if err != nil {
		return err
	}
	var firstErr error
	for _, schedule := range items {
		if !schedule.Enabled || schedule.NextRunAt.After(now) {
			continue
		}
		dueAt := schedule.NextRunAt
		next, nextErr := NextOccurrence(now, schedule)
		if nextErr != nil {
			schedule.Enabled = false
			schedule.LastOutcome = "schedule_error"
			schedule.LastMessage = nextErr.Error()
			if err := s.store.Save(schedule); err != nil && firstErr == nil {
				firstErr = err
			}
			continue
		}
		schedule.NextRunAt = next
		schedule.LastOutcome = "starting"
		schedule.LastMessage = ""
		// Persist the next occurrence before dispatch to prevent duplicate runs after a crash.
		if err := s.store.Save(schedule); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if now.Sub(dueAt) > scheduleDispatchGrace {
			schedule.LastOutcome = "missed"
			schedule.LastMessage = "Scheduled time was missed. No catch-up run was started."
			if err := s.store.Save(schedule); err != nil && firstErr == nil {
				firstErr = err
			}
			continue
		}
		active, activeErr := s.runner.HasActiveRun()
		if activeErr != nil {
			schedule.LastOutcome = "failed_to_start"
			schedule.LastMessage = activeErr.Error()
		} else if active {
			schedule.LastOutcome = "skipped_busy"
			schedule.LastMessage = "Skipped because another workflow run is active or waiting for approval."
		} else {
			run, runErr := s.runner.StartWorkflowRun(schedule.WorkflowID)
			if runErr != nil {
				schedule.LastOutcome = "failed_to_start"
				schedule.LastMessage = runErr.Error()
			} else {
				lastRun := now.UTC()
				schedule.LastRunAt = &lastRun
				schedule.LastOutcome = "started"
				schedule.LastRunID = run.ID
				schedule.LastMessage = "Scheduled workflow run started."
			}
		}
		if err := s.store.Save(schedule); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
