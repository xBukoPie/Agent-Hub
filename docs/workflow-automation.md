# Workflow Automation

## Purpose

Workflow Automation is a reusable, explicit orchestration layer above individual Agent tasks and Swarm runs. It makes repeatable work easier to launch without replacing the execution systems that already own agent permissions, provider policy, usage accounting, or parallel task graphs.

## Architecture boundary

- A workflow is a saved, ordered sequence of steps.
- Each step references an existing saved Agent profile; workflow definitions do not copy agent instructions, skills, provider credentials, or tool grants.
- Each step executes through the profile-backed Agent Task service. The service remains responsible for current profile resolution, provider consent, usage reservations, tool authorization, approval, audit, and cancellation.
- Step output passed to a later step is bounded and labeled untrusted reference data.
- Swarm remains the system for branching dependencies and bounded parallel execution. Workflows do not introduce a second DAG scheduler.

## Current definition and execution workspace

The Workflows workspace can create, edit, reorder, and delete sequential Agent-profile steps. Saving a definition does not execute agents or consume model usage. Definitions are limited to 50 records, 10 sequential steps per workflow, 16 KiB per prompt, and 128 KiB per complete definition. Storage uses restrictive local file permissions and atomic replacement.

Manual runs use the same profile-backed Agent Task service. Run history persists locally and records each step's status. The UI supports cancellation, provider-consent continuation, tool approval, and deletion of terminal run records. Deleting a workflow run does not delete underlying Agent Task history.

## Scheduled workflows

Schedules are optional, local, recurring triggers for saved workflows. The initial scheduler supports daily and weekly schedules at a selected local time. Weekly schedules select one or more weekdays. Each schedule stores an IANA time-zone identifier so its next occurrence is calculated against the user's chosen local clock, including daylight-saving transitions.

Scheduling is opt-in per workflow. Schedules can be enabled, paused, edited, and deleted. Saving or editing a schedule never runs a workflow immediately. Due schedules start through the existing Workflow Execution Service; each scheduled step still uses the ordinary Agent Task runtime and its provider consent, usage/budget, tool authorization, audit, and approval rules.

The scheduler allows at most one active workflow run at a time. If a schedule becomes due while another workflow run is active, that occurrence is recorded as skipped and the next future occurrence is calculated. A missed occurrence is never replayed later. At application startup, past NextRunAt values are advanced to the next future occurrence without launching a run.

## Runtime mode and background behavior

The default runtime mode is **While Agent Hub is open**. In this mode, closing the main window exits the application and stops the scheduler.

Users may opt into **Continue in background**. In this mode, closing the main window hides it to the system tray; the Go process and scheduler remain active. The tray menu can reopen Agent Hub or explicitly quit it. Choosing Quit, ending the process, signing out, shutting down, or restarting the computer stops scheduling. This is not a Windows service and does not start Agent Hub automatically at login or after reboot.

Schedules persist across restarts. Missed runs are skipped; there is no catch-up execution. The application must remain running for a scheduled workflow to start. A workflow already running when the user explicitly quits is cancelled and recorded as interrupted; it is not automatically retried.

## Deliberate non-goals

- Catch-up execution for missed schedule times.
- Automatic launch at Windows login, Windows service installation, or execution after the process exits.
- Cron expressions, one-time date triggers, event, webhook, or file-system triggers.
- Branching, parallel workflow steps, and arbitrary condition expressions.
- Shell commands, arbitrary scripts, or direct process execution.
- Automatic provider consent or tool approval.
- Automatic permission inheritance between workflow steps or agents.
- Cloud synchronization or external workflow services.

## Safety and resource limits

- Schedule validation requires an existing workflow, valid local time, valid IANA time zone, and valid recurrence fields.
- Disabled schedules never trigger.
- A due schedule never bypasses the existing Agent Task authorization and provider-consent path.
- A pending approval pauses the workflow; the scheduler does not approve it or continue it automatically.
- Only one workflow run may be active at a time. Busy occurrences are skipped rather than queued.
- Scheduler polling is lightweight and local. It performs no model probes or background inference.
- Schedule data is local, bounded, versioned, and atomically persisted.
