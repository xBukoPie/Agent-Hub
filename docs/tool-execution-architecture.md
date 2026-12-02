# Typed Tool Registry and Authorization

## Purpose

Agent Hub tools are registered operations with typed input, explicit metadata, per-agent grants, and policy checks. A skill may describe a tool, but it cannot register, grant, approve, or execute one.

## Tool contract

Each registered tool has:

- A stable lowercase ID, display name, and description.
- A JSON object input schema for model/tool discovery.
- A Go input type, strict JSON decoder, and required typed validation callback.
- A typed handler and output type.
- A risk level: `read`, `write`, or `destructive`.
- External-service and external-data flags.
- An optional approval requirement and explicit cost estimate.
- A bounded timeout from 1 ms to 120 seconds.

Registration rejects duplicate IDs, invalid metadata, invalid schemas, missing validators/handlers, and invalid cost estimates. Runtime input rejects non-object JSON, unknown fields, malformed JSON, trailing JSON values, and payloads larger than 1 MiB. The typed validation callback remains responsible for required fields and domain-specific constraints; the advertised JSON schema is not treated as a substitute for runtime validation. Tool registration is compiled application code only; skills and model output cannot add handlers. Handlers are not sandboxed in this increment, and the declared timeout is validated metadata rather than an enforced runtime deadline until the invocation path exists.

## Per-agent permissions

Permissions are stored separately from agent profiles in `tool-permissions.json`.

- Every tool is denied by default.
- A grant applies to exactly one agent ID and one tool ID.
- Granting or revoking a tool for one agent does not change another agent's permissions.
- Only registered tool IDs can be granted through the service.
- The store uses versioned JSON, bounded record counts, atomic replacement, and restrictive file permissions.
- Malformed or unsupported permission data fails closed.

A permission grant is necessary but never sufficient. Global policy, usage ceilings, input validation, and approval rules still apply.

## Authorization rules

The authorization preflight applies the existing global execution policy and usage ledger:

1. Missing per-agent grant blocks the call.
2. Manual mode blocks agent-initiated calls; the user must select and run the operation through a manual workflow.
3. External-service tools are blocked when external providers are disabled.
4. External-data, unknown-cost, and approval-mode gates use the existing usage-ledger policy rules.
5. Tools marked as requiring approval need approval.
6. All write and destructive tools require approval. Destructive operations cannot be auto-approved by an agent.
7. Request and token ceilings are evaluated before a call can be authorized.

Unknown cost is not treated as free. A tool can declare a known estimate, including an explicit zero-cost estimate when that is accurate. Authorization checks are preflight only and do not append usage estimates; the eventual execution path must re-check policy immediately before invoking a handler and append its estimate before the operation begins.

## Audit

Authorization decisions append one JSONL record to `tool-audit.jsonl`. Each record contains a random event ID, agent ID, tool ID, SHA-256 hash of the input, decision status, reasons, and timestamp. Raw input is not stored in the audit log. Appends are synchronized to disk; an audit write failure fails authorization closed.

The current audit records cover preflight decisions only. Execution start, completion, cancellation, and failure events must be added when the runtime gains an invocation path.

## Current boundary

The authorization service is registered with Wails and exposes tool discovery, per-agent permission management, and authorization preflight. The registry currently has no production tool adapters registered. The typed handler wrapper exists, but this increment does not expose a handler invocation method or tool loop. The current agent prompt must continue to state that no tools are available.

This is deliberate: approval must be bound to the exact invocation, and execution must re-check permissions and budgets immediately before running. The next increment should add a narrowly scoped, low-risk tool invocation path with one-time approval binding and complete execution audit events. Only after that path is tested should a bounded plan/execute/observe loop be introduced.
