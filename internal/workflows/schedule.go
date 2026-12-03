package workflows

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	_ "time/tzdata"
)

const (
	ScheduleDaily  = "daily"
	ScheduleWeekly = "weekly"

	RuntimeModeAppOpen    = "app_open"
	RuntimeModeBackground = "background"
)

var ErrInvalidSchedule = errors.New("invalid workflow schedule")

type WorkflowSchedule struct {
	ID          string     `json:"id"`
	WorkflowID  string     `json:"workflowId"`
	Enabled     bool       `json:"enabled"`
	Frequency   string     `json:"frequency"`
	LocalTime   string     `json:"localTime"`
	Weekdays    []int      `json:"weekdays"`
	TimeZone    string     `json:"timeZone"`
	NextRunAt   time.Time  `json:"nextRunAt"`
	LastRunAt   *time.Time `json:"lastRunAt,omitempty"`
	LastRunID   string     `json:"lastRunId,omitempty"`
	LastOutcome string     `json:"lastOutcome,omitempty"`
	LastMessage string     `json:"lastMessage,omitempty"`
}

type WorkflowAutomationSettings struct {
	RuntimeMode string `json:"runtimeMode"`
}

func (s WorkflowSchedule) Validate() error {
	if !validID(s.ID) || !validID(s.WorkflowID) {
		return fmt.Errorf("%w: schedule and workflow IDs must be valid", ErrInvalidSchedule)
	}
	if s.Frequency != ScheduleDaily && s.Frequency != ScheduleWeekly {
		return fmt.Errorf("%w: frequency must be daily or weekly", ErrInvalidSchedule)
	}
	if len(s.LocalTime) != 5 {
		return fmt.Errorf("%w: local time must use HH:MM", ErrInvalidSchedule)
	}
	if _, err := time.Parse("15:04", s.LocalTime); err != nil {
		return fmt.Errorf("%w: local time must use HH:MM", ErrInvalidSchedule)
	}
	if strings.TrimSpace(s.TimeZone) != s.TimeZone || len(s.TimeZone) == 0 || len(s.TimeZone) > 128 {
		return fmt.Errorf("%w: a valid IANA time zone is required", ErrInvalidSchedule)
	}
	if _, err := time.LoadLocation(s.TimeZone); err != nil {
		return fmt.Errorf("%w: unknown time zone %q", ErrInvalidSchedule, s.TimeZone)
	}
	if s.Frequency == ScheduleDaily && len(s.Weekdays) != 0 {
		return fmt.Errorf("%w: daily schedules cannot specify weekdays", ErrInvalidSchedule)
	}
	if s.Frequency == ScheduleWeekly && (len(s.Weekdays) == 0 || len(s.Weekdays) > 7) {
		return fmt.Errorf("%w: weekly schedules require one or more weekdays", ErrInvalidSchedule)
	}
	seen := make(map[int]struct{}, len(s.Weekdays))
	for _, day := range s.Weekdays {
		if day < 0 || day > 6 {
			return fmt.Errorf("%w: weekday must be between 0 (Sunday) and 6 (Saturday)", ErrInvalidSchedule)
		}
		if _, ok := seen[day]; ok {
			return fmt.Errorf("%w: duplicate weekday %d", ErrInvalidSchedule, day)
		}
		seen[day] = struct{}{}
	}
	if len(s.LastRunID) > 128 || len(s.LastOutcome) > 32 || len(s.LastMessage) > 1024 {
		return fmt.Errorf("%w: last-run metadata exceeds its size limit", ErrInvalidSchedule)
	}
	return nil
}

func NextOccurrence(after time.Time, schedule WorkflowSchedule) (time.Time, error) {
	if err := schedule.Validate(); err != nil {
		return time.Time{}, err
	}
	parsed, _ := time.Parse("15:04", schedule.LocalTime)
	hour, minute := parsed.Hour(), parsed.Minute()
	location, _ := time.LoadLocation(schedule.TimeZone)
	localAfter := after.In(location)
	start := time.Date(localAfter.Year(), localAfter.Month(), localAfter.Day(), 0, 0, 0, 0, location)
	weekdays := make(map[time.Weekday]struct{}, len(schedule.Weekdays))
	for _, day := range schedule.Weekdays {
		weekdays[time.Weekday(day)] = struct{}{}
	}

	maxDays := 8
	if schedule.Frequency == ScheduleWeekly {
		maxDays = 15
	}
	for offset := 0; offset < maxDays; offset++ {
		date := start.AddDate(0, 0, offset)
		if schedule.Frequency == ScheduleWeekly {
			if _, ok := weekdays[date.Weekday()]; !ok {
				continue
			}
		}
		candidate := time.Date(date.Year(), date.Month(), date.Day(), hour, minute, 0, 0, location)
		// A nonexistent wall-clock time during the spring DST jump is skipped.
		if candidate.Hour() != hour || candidate.Minute() != minute {
			continue
		}
		candidate = earliestWallClockOccurrence(candidate, location, date.Year(), date.Month(), date.Day(), hour, minute)
		if candidate.After(after) {
			return candidate, nil
		}
	}
	return time.Time{}, fmt.Errorf("%w: could not calculate the next occurrence", ErrInvalidSchedule)
}

func earliestWallClockOccurrence(candidate time.Time, location *time.Location, year int, month time.Month, day, hour, minute int) time.Time {
	earliest := candidate
	// A repeated wall-clock time during the autumn DST transition must run once.
	for probe := candidate.Add(-3 * time.Hour); !probe.After(candidate); probe = probe.Add(time.Minute) {
		local := probe.In(location)
		if local.Year() == year && local.Month() == month && local.Day() == day && local.Hour() == hour && local.Minute() == minute && probe.Before(earliest) {
			earliest = probe
		}
	}
	return earliest
}

func cloneSchedule(schedule WorkflowSchedule) WorkflowSchedule {
	schedule.Weekdays = append([]int(nil), schedule.Weekdays...)
	if schedule.Weekdays == nil {
		schedule.Weekdays = []int{}
	}
	if schedule.LastRunAt != nil {
		value := *schedule.LastRunAt
		schedule.LastRunAt = &value
	}
	return schedule
}

func cloneSchedules(items []WorkflowSchedule) []WorkflowSchedule {
	result := make([]WorkflowSchedule, len(items))
	for i, item := range items {
		result[i] = cloneSchedule(item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].NextRunAt.Equal(result[j].NextRunAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].NextRunAt.Before(result[j].NextRunAt)
	})
	return result
}
