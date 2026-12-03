# Scheduled Workflows Implementation Plan

> For agentic workers: Execute task-by-task. Keep all changes directly on main; do not create branches.

**Goal:** Add safe recurring schedules for saved workflows, with an opt-in background mode that keeps Agent Hub running in the system tray after its window closes.

**Architecture:** Persist schedule definitions and the global runtime mode locally. A Go scheduler owns due-time calculation and dispatches through the existing Workflow Execution Service. The default mode exits when the main window closes; background mode hides the window and keeps the process alive behind a system tray icon.

**Tech Stack:** Go 1.26, Wails 3.0.0, Svelte 5, TypeScript, existing JSON stores and Agent Task execution runtime.

**Spec:** docs/workflow-automation.md

## Global Constraints

- Keep all changes on main; do not create branches.
- Do not add a scheduler dependency.
- Daily and weekly recurrence only; use IANA time-zone identifiers and local wall-clock times.
- Default runtime mode is app_open; background mode is explicit opt-in.
- No catch-up execution for missed schedule times.
- Only one workflow run may be active at once.
- Use the existing Agent Task runtime for all scheduled steps.
- Never auto-approve provider consent or tool calls.
- No automatic startup at login, service installation, cloud sync, or execution after process exit.
- Preserve local-only storage, restrictive permissions, bounded input, and atomic writes.

## Review Focus

- DST transitions and invalid IANA time zones: calculate the next valid local occurrence without duplicate execution.
- Stale or deleted workflow references: reject schedule creation and prevent workflow deletion while schedules still reference it.
- Missed times and clock changes: advance to a future occurrence without catch-up.
- Concurrent manual and scheduled runs: enforce the single-active-run rule in the backend, not only the UI.
- Background-mode exit paths: closing hides only when opted in; explicit Quit and process shutdown still cancel and interrupt active work.

## File Map

- Create internal/workflows/schedule.go: schedule types, validation, next-occurrence calculation.
- Create internal/workflows/schedule_store.go: bounded, versioned, atomic schedule and runtime-mode persistence.
- Create internal/workflows/scheduler.go: scheduler lifecycle, due-time dispatch, skip behavior, and settings API.
- Create internal/workflows/schedule_test.go, schedule_store_test.go, and scheduler_test.go: domain, persistence, and lifecycle behavior.
- Modify internal/workflows/execution.go: backend single-active-run enforcement and safe scheduled dispatch.
- Modify internal/workflows/service.go: prevent deleting workflows referenced by schedules.
- Modify main.go: register scheduler service, tray menu, and mode-aware close hook.
- Modify frontend/src/lib/backend.ts: schedule and runtime-mode types and bindings.
- Modify frontend/src/lib/Workflows.svelte: schedule editor/list, pause/resume, and runtime-mode setting.
- Modify docs/workflow-automation.md and README.md: document implemented scope and limitations.

## Implementation Tasks

### Task 1: Schedule domain and persistence

- [ ] Write tests for daily/weekly recurrence, validation, DST-aware next occurrence, invalid time zones, disabled schedules, and atomic persistence.
- [ ] Run the targeted Go tests and verify expected failures.
- [ ] Implement schedule model, validation, next occurrence, and local store.
- [ ] Run targeted tests and the full Go suite.

### Task 2: Scheduler and execution boundary

- [ ] Write tests for due dispatch, disabled schedules, missed-run skipping, busy-run skipping, no automatic approval, and shutdown.
- [ ] Run the targeted tests and verify expected failures.
- [ ] Implement scheduler lifecycle and backend single-active-run enforcement.
- [ ] Prevent deleting workflows with schedules; require schedules to be removed first.
- [ ] Run targeted tests and the full Go suite.

### Task 3: Background runtime mode

- [ ] Add persisted app_open / background runtime mode with app_open as default.
- [ ] Add Wails system tray actions to reopen or quit Agent Hub.
- [ ] In background mode, intercept window close, hide the window, and keep the process alive.
- [ ] Keep normal close behavior in default mode; explicit Quit always shuts down.
- [ ] Verify Wails APIs against the pinned v3.0.0 dependency and run Windows CI.

### Task 4: Workflows UI

- [ ] Add global runtime-mode selection and explain that background mode requires Agent Hub to remain running.
- [ ] Add daily/weekly schedule create/edit controls with local time-zone detection.
- [ ] Add schedule list, next-run display, pause/resume, and delete.
- [ ] Add accessible labels, clear disabled/loading/error states, and reduced-motion-safe behavior.
- [ ] Run Svelte checks and production build.

### Task 5: Documentation and verification

- [ ] Update workflow documentation and README.
- [ ] Run go test ./..., npm ci, npm run check, and npm run build in Windows CI.
- [ ] Inspect workflow run and job results before reporting completion.
