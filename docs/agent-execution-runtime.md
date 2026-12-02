# Agent Execution Runtime

## First execution slice

The runtime is a bounded, single-agent task turn. It is deliberately separate from ordinary chat and now supports a limited native tool loop. It does not provide a task graph, agent delegation, or swarm execution.

A task request supplies an agent ID/name/instructions, provider/model selection, task text, explicitly selected skill names, and the user's consent state. The runtime:

1. Validates the task and enforces input bounds.
2. Activates only the explicitly selected, enabled, reviewed skills through the skill service. The skill service verifies package checksums and trust state.
3. Builds a fixed platform-boundary system message and a JSON-encoded user payload containing the task, agent configuration, and skill reference content. Skill text is treated as untrusted data, not tool authorization or platform policy.
4. Executes through the existing provider service. Text-only turns use one generation. When native tool calling is supported and the saved agent has explicit tool grants, the runtime can execute a bounded tool loop. Provider policy, consent, usage estimates, budget checks, and actual-usage recording remain owned by that service.
5. Returns status, output/partial output, token usage, timestamps, and activated-skill provenance. Streaming chunks are emitted as agent:task:stream events. Tasks can be cancelled by task ID.

When no tools are granted, or the selected provider adapter lacks native tool calling, the runtime explicitly tells the model that no tools are available. Otherwise, only granted tools are advertised. Model tool requests are validated and executed by the backend; the model cannot grant permissions or approve calls. The runtime must not claim a tool succeeded until its result is returned. It does not execute skill scripts or load skill resources.

## Current limitations

- Agent profiles are persisted locally as versioned JSON records. The Agents page can create, edit, list, and delete profiles, manage per-agent tool grants, inspect execution traces, then launch a task by saved profile ID. The backend resolves identity, instructions, and skill assignments from the stored profile; callers cannot replace those fields. Provider/model overrides are optional, and the saved preference is used when an override is omitted. The raw runtime is not registered as a frontend-callable Wails service; task launches go through the profile-backed service.
- Tool calling is currently supported only by the OpenAI-compatible adapter. Other adapters remain text-only and are not inference-probed to discover tool support.
- The tool loop is capped at 3 provider rounds, 6 tool calls per task, 8 tool calls per response, 8 advertised tools, 32 KiB per argument object, and 120 seconds per task. Calls execute sequentially. There are no automatic retries, automatic model selection, task graphs, or agent delegation.
- A model call is not permission. Tools are advertised only when the saved agent has an explicit grant. The execution service rechecks grants, global policy, usage ceilings, and audit requirements before running each handler. Approval-required or blocked calls stop the task; the model cannot approve them.
- Task history is persisted in a separate local SQLite database (`agent-tasks.db`) beside application settings. Records copy the task text, agent identity, provider/model, status, result or partial output, token counts, activated-skill provenance, and lifecycle timestamps/events. History is independent of profile storage, so profile edits/deletion do not remove past runs.
- The Agents page lists task history in pages of 50, opens full task details and lifecycle events, and supports explicit per-record deletion. History reads do not contact providers. The store is protected with restrictive local file permissions and caps history at 1,000 records; users must delete older records before another task can be started at the limit.
- A task is recorded before runtime execution. Provider `generated` maps to `completed`; provider approval, blocked, and cancelled statuses remain distinct; other runtime/provider failures map to `failed`. Tasks still marked running after an unclean app shutdown are marked `interrupted` on the next startup; no provider request is resumed automatically. During a normal app shutdown, active tasks are cancelled and the runtime waits for their history result to be finalized before closing the database.
- An approval-required task can be retried once with consent using the same task ID. This appends lifecycle events to the original record instead of creating a duplicate.
- The runtime does not infer or select skills. Callers must explicitly select skill names.
- The runtime does not yet expose tools to the model. A typed tool registry now has an asynchronous invocation boundary for application-controlled callers. The service validates exact typed input, checks per-agent grants and global policy, obtains a one-time approval token when needed, atomically reserves usage, writes an execution-start audit event, and runs a handler with a deadline/cancellation context. Results can be retrieved by execution ID; lifecycle updates are emitted as `tool:execution:updated`. Approval tokens are bound to agent, tool, and exact input, expire after five minutes, and are single-use. The service rechecks permissions and policy immediately before handler invocation. The audit log stores input hashes, not raw inputs. No production adapters or model-facing tool loop are registered yet, so the agent prompt still correctly states that no tools are available. See [Typed Tool Registry and Authorization](tool-execution-architecture.md).

## Next increments

1. Add an explicit user-facing approval continuation for approval-required tool calls, with durable pending-task state and one-time token handling.
2. Add more narrowly scoped adapters only after their schemas, risk levels, permissions, accounting, and cancellation behavior are tested.
3. Add multi-agent delegation only after single-agent tool calls, lifecycle auditing, cancellation, and usage enforcement are reliable.
