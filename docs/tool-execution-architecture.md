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

Registration rejects duplicate IDs, invalid metadata, invalid schemas, missing validators/handlers, and invalid cost estimates. Runtime input rejects non-object JSON, unknown fields, malformed JSON, trailing JSON values, and payloads larger than 1 MiB. The typed validation callback remains responsible for required fields and domain-specific constraints; the advertised JSON schema is not treated as a substitute for runtime validation. Tool registration is compiled application code only; skills and model output cannot add handlers. Handlers are not sandboxed. The invocation layer enforces a context deadline and cancellation signal, but Go cannot forcibly terminate an in-process handler that ignores its context.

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

The audit log now records approval-required and blocked decisions, execution start, and terminal completion/failure/cancellation/timeout states. Every event is append-only and synchronized. Each event is linked by an execution ID after a run starts; raw input and output are not written to the audit log. If the start event cannot be written, the handler is not invoked. If the terminal audit or actual-usage write fails after a handler ran, the result reports the accounting/audit error so the caller does not blindly assume the operation can be retried.

## Current boundary

The authorization service is registered with Wails and exposes tool discovery, per-agent permission management, authorization preflight, asynchronous invocation, result retrieval, and cancellation. A `StartToolCall` request validates the exact input, rechecks the agent grant and global policy, reserves usage atomically in the usage ledger, writes a durable execution-start audit event, then starts the registered handler. Results are retained in memory (up to 100 recent jobs; at most 16 active executions). The frontend can subscribe to `tool:execution:updated` and can retrieve or cancel a job by its execution ID.

Approval uses a random, in-memory, one-time token bound to the agent ID, tool ID, and SHA-256 of the exact JSON input. Tokens expire after five minutes, cannot be reused, and are consumed when execution is accepted. A changed input, revoked permission, expired token, or changed restrictive policy prevents execution. Revoking an agent's grant also cancels its currently running calls for that tool. A Boolean passed to the older `AuthorizeToolCall` method is only a preflight input; it is not accepted as execution approval. The invocation method requires the one-time token issued by the service. Tokens are consumed when an approved execution attempt reserves usage; if the subsequent start-audit write fails, the handler is not run, the reservation remains conservatively recorded, and the token cannot be replayed.

Usage is reserved before the handler starts. Provider chat and explicit model-test requests also use the same atomic reservation method. The ledger reservation performs the budget evaluation and append under one ledger lock, preventing concurrent reservations from passing the same request/token/cost ceiling. Handler compute time is recorded as an actual usage event. A cancellation or timeout is delivered through Go's context; handlers must cooperate by observing `ctx.Done()`. In-process Go handlers cannot be forcibly terminated safely, so a handler that ignores its context can continue running. Output is capped at 1 MiB, input at 1 MiB, active executions at 16, and each registered timeout is limited to 120 seconds.

The registry currently has no production tool adapters registered. The invocation path is exercised by backend tests only; the agent prompt must continue to state that no tools are available until production adapters and the model-facing tool loop are added.

This is deliberate: the invocation boundary now exists, but no tool is yet exposed to an agent. The next increment should register and test the first narrowly scoped, low-risk built-in adapter, then add the model-facing tool-call protocol without introducing autonomous planning. A bounded plan/execute/observe loop should come only after the adapter and invocation lifecycle are tested.
