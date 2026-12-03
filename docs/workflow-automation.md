# Workflow Automation

## Purpose

Workflow Automation is a reusable, explicit orchestration layer above individual Agent tasks and Swarm runs. It should make repeatable work easier to launch without replacing the execution systems that already own agent permissions, provider policy, usage accounting, or parallel task graphs.

## Architecture boundary

- A workflow is a saved, ordered sequence of steps.
- Each step references an existing saved Agent profile; workflow definitions do not copy agent instructions, skills, provider credentials, or tool grants.
- Each step executes through the profile-backed Agent Task service. The service remains responsible for current profile resolution, provider consent, usage reservations, tool authorization, approval, audit, and cancellation.
- Step output passed to a later step is bounded and labeled untrusted reference data.
- Workflow execution is initiated explicitly by the user in the initial implementation.
- Swarm remains the system for branching dependencies and bounded parallel execution. Workflows do not introduce a second DAG scheduler.

## Initial foundation

The definition workspace establishes validated, versioned, local workflow definitions and a Wails service for managing them. The Workflows workspace can create, edit, reorder, and delete sequential Agent-profile steps. Saving a definition does not execute agents or consume model usage. Definitions are limited to 50 records, 10 sequential steps per workflow, 16 KiB per prompt, and 128 KiB per complete definition. Storage uses restrictive local file permissions and atomic replacement.

## Current execution workspace

The Workflows workspace also exposes manual run controls and local execution history. It polls persisted run state while open, displays each step's status, supports cancellation, and presents separate provider-consent and tool-approval actions. Terminal run records can be manually deleted; deleting a run does not delete the underlying Agent Task history. Workflow definitions and run records are separate local files.

## Deliberate non-goals for the current implementation

- Scheduled, recurring, event, webhook, and file-system triggers.
- Background execution while the application is closed.
- Branching, parallel workflow steps, and arbitrary condition expressions.
- Shell commands, arbitrary scripts, or direct process execution.
- Automatic permission inheritance between workflow steps or agents.
- Automatic provider consent or tool approval.
- Cloud synchronization or external workflow services.

## Planned increments

1. Workflow definition model, validation, and local persistence — implemented.
2. User interface for creating, editing, and organizing workflows — implemented.
3. Explicit manual execution through saved Agent profiles, with bounded step outputs and persistent run history — implemented.
4. Cancellation, approval-aware continuation, and safe interrupted-run recovery — implemented; interrupted runs are not automatically retried.
5. Optional scheduling, after choosing explicit local schedule and missed-run behavior.

## Manual execution foundation

- Runs execute sequentially in the background and are started only by an explicit user action.
- Every step runs through the existing profile-backed Agent Task service. Provider/model routing, usage limits, paid-provider consent, tool authorization, and tool approvals remain owned by that service.
- Profiles with no provider/model configured use the existing automatic model selector. If that selector requires provider consent, the selected provider/model is pinned for the explicit retry.
- Previous step output is read from Agent Task history, limited to 64 KiB total, and included as untrusted reference data. Outputs are not duplicated in workflow run records.
- A workflow pauses at provider consent or a pending tool approval. Provider consent and tool approval are separate actions; neither is granted automatically.
- Workflow run records keep a definition snapshot and child task IDs. They do not store provider credentials or tool approval tokens.
- On application restart, active or approval-waiting workflow runs are marked interrupted. No task is automatically retried. Child Agent Task history remains authoritative.
- Run history is local, versioned, capped at 100 records, and only terminal runs may be deleted.
