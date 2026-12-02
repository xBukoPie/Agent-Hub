# Agent Execution Runtime

## First execution slice

The first runtime increment is a bounded, single-agent task turn. It is deliberately separate from ordinary chat and does not yet provide a tool loop, task graph, agent delegation, or swarm execution.

A task request supplies an agent ID/name/instructions, provider/model selection, task text, explicitly selected skill names, and the user's consent state. The runtime:

1. Validates the task and enforces input bounds.
2. Activates only the explicitly selected, enabled, reviewed skills through the skill service. The skill service verifies package checksums and trust state.
3. Builds a fixed platform-boundary system message and a JSON-encoded user payload containing the task, agent configuration, and skill reference content. Skill text is treated as untrusted data, not tool authorization or platform policy.
4. Executes one model generation through the existing provider service. Provider policy, consent, usage estimates, budget checks, streaming, and actual-usage recording remain owned by that service.
5. Returns status, output/partial output, token usage, timestamps, and activated-skill provenance. Streaming chunks are emitted as agent:task:stream events. Tasks can be cancelled by task ID.

The initial runtime explicitly tells the model that no tools are available. It must not claim to have run code, accessed files, called tools, or performed external actions. It does not execute skill scripts or load skill resources.

## Current limitations

- Agent profiles are persisted locally as versioned JSON records. The Agents page can create, edit, list, and delete profiles, then launch a task by saved profile ID. The backend resolves identity, instructions, and skill assignments from the stored profile; callers cannot replace those fields. Provider/model overrides are optional, and the saved preference is used when an override is omitted. The raw runtime is not registered as a frontend-callable Wails service; task launches go through the profile-backed service.
- One task maps to one provider/model generation. No planning loop, tool calls, automatic retries, automatic model selection, or agent delegation exists yet. The only repeat attempt is the explicit one-time approval continuation described below.
- Task history is persisted in a separate local SQLite database (`agent-tasks.db`) beside application settings. Records copy the task text, agent identity, provider/model, status, result or partial output, token counts, activated-skill provenance, and lifecycle timestamps/events. History is independent of profile storage, so profile edits/deletion do not remove past runs.
- The Agents page lists task history in pages of 50, opens full task details and lifecycle events, and supports explicit per-record deletion. History reads do not contact providers. The store is protected with restrictive local file permissions and caps history at 1,000 records; users must delete older records before another task can be started at the limit.
- A task is recorded before runtime execution. Provider `generated` maps to `completed`; provider approval, blocked, and cancelled statuses remain distinct; other runtime/provider failures map to `failed`. Tasks still marked running after an unclean app shutdown are marked `interrupted` on the next startup; no provider request is resumed automatically. During a normal app shutdown, active tasks are cancelled and the runtime waits for their history result to be finalized before closing the database.
- An approval-required task can be retried once with consent using the same task ID. This appends lifecycle events to the original record instead of creating a duplicate.
- The runtime does not infer or select skills. Callers must explicitly select skill names.
- The runtime does not yet invoke tools. A typed tool registry and authorization preflight are now registered separately. Tool definitions use typed Go input/output handlers, strict JSON decoding, and explicit validators. Per-agent tool grants are stored separately and default to deny. Global execution policy and usage ceilings are checked before authorization; unknown cost, external data, write operations, destructive operations, and tools explicitly marked as approval-required can require approval. Authorization preflight decisions are recorded in `tool-audit.jsonl` without storing raw input. The current registry has no production adapters and no invocation method or tool loop; the agent prompt still correctly states that no tools are available. See [Typed Tool Registry and Authorization](tool-execution-architecture.md).

## Next increments

1. Add a narrowly scoped, low-risk tool invocation path with one-time approval binding, policy re-checks, pre-execution usage recording, and complete execution audit events.
2. Add bounded plan/execute/observe loops only after the invocation path is tested and authorization/audit records cover the full operation lifecycle.
3. Add multi-agent delegation only after individual agents and tool execution are reliable.
