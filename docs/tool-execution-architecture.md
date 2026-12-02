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

## Built-in utility adapters

The compiled-in registry currently exposes three narrowly scoped local utilities. All declare read-only risk, a one-second timeout, and an explicit zero-USD estimate. None accesses the filesystem, network, operating-system processes, or provider APIs.

- `utility.calculator` evaluates arithmetic expressions with parentheses, unary signs, addition, subtraction, multiplication, and division. Input is limited to 512 bytes and 64 nested parentheses; malformed expressions, unsupported operators, division by zero, and non-finite results are rejected.
- `utility.text` analyzes byte, Unicode character, word, and line counts, or applies trim, whitespace normalization, uppercase, and lowercase operations. Input is limited to 32 KiB.
- `utility.json` validates, pretty-prints, compacts, or lists the sorted top-level keys of one JSON value. Input is limited to 32 KiB; malformed input and trailing JSON values are rejected.

All three are deterministic and process only the exact input supplied by the model. Each remains denied to every agent until the user explicitly grants that agent the specific tool. Global policy, usage accounting, and execution auditing still apply.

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

## Model-facing tool protocol

The agent runtime now supports native function calling through the OpenAI-compatible provider adapter. Other provider adapters do not advertise tool calling unless they explicitly implement the optional `modelgateway.ToolCallingProvider` contract. This is capability-by-interface, not a live inference probe.

- Only tools explicitly granted to the saved agent are included in the model request.
- Function names are generated from stable tool IDs; model-provided names must map back to the exact registered tool.
- Calls execute sequentially. Tool arguments must be a JSON object no larger than 32 KiB and are decoded again by the registered typed validator.
- Limits: 8 advertised tools, 8 calls per model response, 6 calls per task, 3 provider rounds, 101 messages, 1 MiB total message content, and the existing 120-second task timeout.
- The provider service accounts for each tool-enabled model request independently. Estimates are reserved before the request; provider-reported token usage supersedes the estimate when available. Tool execution compute and audit remain recorded by the tool service.
- The model cannot grant permissions, supply approval tokens, or approve a call. Approval-required and blocked results stop the task. An explicit approval-continuation UI and durable pending-call continuation are not implemented yet.
- The current OpenAI-compatible adapter sends native `tools` and `tool_choice=auto` fields and maps assistant `tool_calls` plus tool-result messages. Streaming tool calls are not supported in this increment.

## Current boundary

The authorization service is registered with Wails and exposes tool discovery, per-agent permission management, authorization preflight, asynchronous invocation, result retrieval, and cancellation. A `StartToolCall` request validates the exact input, rechecks the agent grant and global policy, reserves usage atomically in the usage ledger, writes a durable execution-start audit event, then starts the registered handler. Results are retained in memory (up to 100 recent jobs; at most 16 active executions). The frontend can subscribe to `tool:execution:updated` and can retrieve or cancel a job by its execution ID.

Approval uses a random, in-memory, one-time token bound to the agent ID, tool ID, and SHA-256 of the exact JSON input. Tokens expire after five minutes, cannot be reused, and are consumed when execution is accepted. A changed input, revoked permission, expired token, or changed restrictive policy prevents execution. Revoking an agent's grant also cancels its currently running calls for that tool. A Boolean passed to the older `AuthorizeToolCall` method is only a preflight input; it is not accepted as execution approval. The invocation method requires the one-time token issued by the service. Tokens are consumed when an approved execution attempt reserves usage; if the subsequent start-audit write fails, the handler is not run, the reservation remains conservatively recorded, and the token cannot be replayed.

Usage is reserved before the handler starts. Provider chat and explicit model-test requests also use the same atomic reservation method. The ledger reservation performs the budget evaluation and append under one ledger lock, preventing concurrent reservations from passing the same request/token/cost ceiling. Handler compute time is recorded as an actual usage event. A cancellation or timeout is delivered through Go's context; handlers must cooperate by observing `ctx.Done()`. In-process Go handlers cannot be forcibly terminated safely, so a handler that ignores its context can continue running. Output is capped at 1 MiB, input at 1 MiB, active executions at 16, and each registered timeout is limited to 120 seconds.

The registry contains three production adapters: `utility.calculator`, `utility.text`, and `utility.json`. They are visible through tool discovery but remain denied to every agent by default. Once an individual adapter is explicitly granted, an agent using the OpenAI-compatible adapter may request it through the bounded native tool-call loop. This is not an unrestricted autonomous planner: it has fixed round/call limits, sequential execution, and no delegation.

This is deliberate: the local utilities expand useful model-facing operations without granting agents broad system access. Future adapters should remain narrowly scoped and must define their schemas, risk levels, permissions, accounting, and cancellation behavior before registration. Multi-agent delegation remains deferred until the single-agent execution lifecycle is reliable.
