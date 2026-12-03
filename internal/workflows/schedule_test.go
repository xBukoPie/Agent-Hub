package workflows

import (
	"errors"
	"testing"
	"time"
)

func validSchedule() WorkflowSchedule {
	return WorkflowSchedule{
		ID: "daily-summary",
		WorkflowID: "daily-review",
		Enabled: true,
		Frequency: ScheduleDaily,
		LocalTime: "08:30",
		TimeZone: "UTC",
	}
}

func TestWorkflowScheduleValidate(t *testing.T) {
	if err := validSchedule().Validate(); err != nil {
		t.Fatalf("valid daily schedule rejected: %v", err)
	}
	weekly := validSchedule()
	weekly.Frequency = ScheduleWeekly
	weekly.Weekdays = []int{1, 3, 5}
	if err := weekly.Validate(); err != nil {
		t.Fatalf("valid weekly schedule rejected: %v", err)
	}
}

func TestWorkflowScheduleRejectsInvalidRecurrence(t *testing.T) {
	tests := []struct {
		name string
		mutate func(*WorkflowSchedule)
	}{
		{"invalid ID", func(s *WorkflowSchedule) { s.ID = "../schedule" }},
		{"invalid workflow ID", func(s *WorkflowSchedule) { s.WorkflowID = "../workflow" }},
		{"invalid frequency", func(s *WorkflowSchedule) { s.Frequency = "hourly" }},
		{"invalid local time", func(s *WorkflowSchedule) { s.LocalTime = "25:99" }},
		{"unknown timezone", func(s *WorkflowSchedule) { s.TimeZone = "Mars/Olympus" }},
		{"daily with weekdays", func(s *WorkflowSchedule) { s.Weekdays = []int{1} }},
		{"weekly without weekdays", func(s *WorkflowSchedule) { s.Frequency = ScheduleWeekly }},
		{"weekly invalid weekday", func(s *WorkflowSchedule) { s.Frequency = ScheduleWeekly; s.Weekdays = []int{7} }},
		{"weekly duplicate weekday", func(s *WorkflowSchedule) { s.Frequency = ScheduleWeekly; s.Weekdays = []int{1, 1} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			schedule := validSchedule()
			test.mutate(&schedule)
			if err := schedule.Validate(); !errors.Is(err, ErrInvalidSchedule) {
				t.Fatalf("expected ErrInvalidSchedule, got %v", err)
			}
		})
	}
}

func TestNextOccurrenceDailyUsesLocalWallClock(t *testing.T) {
	schedule := validSchedule()
	schedule.TimeZone = "Asia/Manila"
	location, _ := time.LoadLocation("Asia/Manila")
	after := time.Date(2026, 12, 3, 8, 30, 0, 0, location)
	next, err := NextOccurrence(after, schedule)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 4, 8, 30, 0, 0, location)
	if !next.Equal(want) {
		t.Fatalf("NextOccurrence() = %s, want %s", next, want)
	}
}

func TestNextOccurrenceWeeklySelectsNextConfiguredWeekday(t *testing.T) {
	schedule := validSchedule()
	schedule.TimeZone = "Asia/Manila"
	schedule.Frequency = ScheduleWeekly
	schedule.LocalTime = "09:15"
	schedule.Weekdays = []int{1, 3}
	location, _ := time.LoadLocation("Asia/Manila")
	after := time.Date(2026, 12, 3, 10, 0, 0, 0, location) // Thursday
	next, err := NextOccurrence(after, schedule)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 7, 9, 15, 0, 0, location) // Monday
	if !next.Equal(want) {
		t.Fatalf("NextOccurrence() = %s, want %s", next, want)
	}
}

func TestNextOccurrenceSkipsNonexistentDSTWallClock(t *testing.T) {
	schedule := validSchedule()
	schedule.TimeZone = "America/New_York"
	schedule.LocalTime = "02:30"
	location, _ := time.LoadLocation(schedule.TimeZone)
	after := time.Date(2026, 3, 8, 1, 0, 0, 0, location)
	next, err := NextOccurrence(after, schedule)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 3, 9, 2, 30, 0, 0, location)
	if !next.Equal(want) {
		t.Fatalf("NextOccurrence() = %s, want %s", next, want)
	}
}

func TestNextOccurrenceDoesNotRepeatAmbiguousDSTWallClock(t *testing.T) {
	schedule := validSchedule()
	schedule.TimeZone = "America/New_York"
	schedule.LocalTime = "01:30"
	location, _ := time.LoadLocation(schedule.TimeZone)
	first, err := NextOccurrence(time.Date(2026, 11, 1, 0, 0, 0, 0, location), schedule)
	if err != nil {
		t.Fatal(err)
	}
	next, err := NextOccurrence(first.Add(30*time.Minute), schedule)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 2, 1, 30, 0, 0, location)
	if !next.Equal(want) {
		t.Fatalf("NextOccurrence() after first ambiguous occurrence = %s, want %s", next, want)
	}
}
