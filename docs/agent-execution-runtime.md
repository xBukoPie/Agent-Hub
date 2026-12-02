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
- The runtime does not yet expose tools to the model. A typed tool registry now has an asynchronous invocation boundary for application-controlled callers. The service validates exact typed input, checks per-agent grants and global policy, obtains a one-time approval token when needed, atomically reserves usage, writes an execution-start audit event, and runs a handler with a deadline/cancellation context. Results can be retrieved by execution ID; lifecycle updates are emitted as `tool:execution:updated`. Approval tokens are bound to agent, tool, and exact input, expire after five minutes, and are single-use. The service rechecks permissions and policy immediately before handler invocation. The audit log stores input hashes, not raw inputs. No production adapters or model-facing tool loop are registered yet, so the agent prompt still correctly states that no tools are available. See [Typed Tool Registry and Authorization](tool-execution-architecture.md).

## Next increments

1. Register and test the first narrowly scoped, low-risk built-in tool adapter; keep it unavailable to agents until its input/output contract and permission controls are verified.
2. Add the model-facing tool-call protocol with bounded rounds, strict tool schemas, and explicit continuation limits. Do not introduce an open-ended autonomous loop.
3. Add multi-agent delegation only after single-agent tool calls, lifecycle auditing, cancellation, and usage enforcement are reliable.
