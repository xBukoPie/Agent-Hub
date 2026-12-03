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

The first implementation increment establishes validated, versioned, local workflow definitions and a Wails service for managing them. The Workflows workspace can create, edit, reorder, and delete sequential Agent-profile steps. Saving a definition does not execute agents or consume model usage. Definitions are limited to 50 records, 10 sequential steps per workflow, 16 KiB per prompt, and 128 KiB per complete definition. Storage uses restrictive local file permissions and atomic replacement.

## Deliberate non-goals for the initial foundation

- Scheduled, recurring, event, webhook, and file-system triggers.
- Background execution while the application is closed.
- Branching, parallel workflow steps, and arbitrary condition expressions.
- Shell commands, arbitrary scripts, or direct process execution.
- Automatic permission inheritance between workflow steps or agents.
- Automatic provider consent or tool approval.
- Cloud synchronization or external workflow services.

## Planned increments

1. Workflow definition model, validation, and local persistence.
2. User interface for creating, editing, and organizing workflows.
3. Explicit manual execution through saved Agent profiles, with bounded step outputs and run history.
4. Cancellation, approval-aware continuation, and safe interrupted-run recovery.
5. Optional scheduling only after manual execution and recovery are proven reliable.
