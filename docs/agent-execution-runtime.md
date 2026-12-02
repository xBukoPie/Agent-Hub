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

- Agent profiles are now persisted locally as versioned JSON records. The Agents page can create, edit, list, and delete profiles. The current one-turn RunTask API still accepts a supplied profile snapshot; a profile-backed task launcher is a later increment.
- One task maps to one provider/model generation. No planning loop, tool calls, retries, automatic model selection, or agent delegation exists yet.
- Task results are returned to the caller and are not yet persisted as a task-history database.
- The runtime does not infer or select skills. Callers must explicitly select skill names.
- The runtime has no independent permission system. Provider usage and consent controls remain enforced by the provider service; no tools are exposed.

## Next increments

1. Persist agent profiles and assignments as first-class records.
2. Add task history and lifecycle state, including cancellation and failure traces.
3. Add a typed tool registry with independent per-agent permissions, approvals, and execution-policy enforcement.
4. Add bounded plan/execute/observe loops after tool authorization and audit records are complete.
5. Add multi-agent delegation only after individual agents and tool execution are reliable.
