# Swarm Execution Engine — Manual Team Orchestration

## Goal

Replace the illustrative Swarm workspace with a real, bounded manual-team workflow. Users assemble a team from saved agent profiles, define task nodes and dependencies, execute the graph through the existing profile-backed agent runtime, and inspect the parent run and child task history.

This is the first Swarm Engine slice. It deliberately establishes the execution and persistence contract before adding coordinator-generated task decomposition.

## Existing contracts to reuse

- Saved agent profile records remain the source of agent identity, instructions, provider/model preference, and assigned reviewed skills.
- Every child task runs through ProfileTaskService.RunProfileTask; do not call the raw runtime directly.
- Child tasks retain existing provider consent, capability routing, per-agent tool grants, exact-call approval, usage reservation, audit, cancellation, and task-history behavior.
- Swarm orchestration does not grant tools, change policy, bypass unknown-pricing approval, or treat skill text as authorization.
- Parent run records store child task IDs and status references. Full prompts/results remain in the existing agent task history store; do not duplicate full model output in the swarm store.

## First-slice scope

1. Persist reusable swarm definitions:
   - Name and description.
   - A bounded list of saved agent profile IDs.
   - A bounded list of manually authored task nodes.
   - Each task is assigned to one member and may depend on earlier task nodes.
2. Validate definitions before persistence:
   - All agent IDs exist and are unique.
   - All task IDs are unique and task assignments belong to the selected team.
   - Dependency IDs exist, are not self-references, and form an acyclic graph.
   - Bound team size, task count, text sizes, and total definition size.
3. Execute a validated graph sequentially in deterministic topological order:
   - No more than one child agent task is active for a swarm run in this increment.
   - A child receives only the output of its declared direct dependencies, clearly delimited as untrusted task results.
   - A failed, blocked, cancelled, or approval-required child pauses downstream scheduling.
   - Completed child task IDs are never replayed when continuing a paused run.
4. Persist parent run lifecycle and child task references separately from agent task history.
   - Recover active runs as interrupted on startup; never auto-resume provider inference after restart.
   - Support explicit cancellation of the active child and parent run.
   - Expose list/get/run/continue/cancel methods through a dedicated Wails service.
5. Replace the Swarm workspace mock with a usable manual-team UI:
   - Create/edit/delete swarm definitions.
   - Select existing saved agents only.
   - Add, edit, reorder, and remove task nodes and dependencies.
   - Start a run, view task state, and inspect child task history.
   - Surface provider-consent and tool-approval pauses using the existing approval flows.
6. Document that autonomous coordinator planning, parallel scheduling, and cross-agent shared memory are deferred to later increments.

## Explicit non-goals

- No model-generated task graph in this slice.
- No agent profile creation from a swarm.
- No implicit tool grants or shared permission pools.
- No parallel child execution yet; deterministic sequential execution reduces approval and cancellation ambiguity in the first release.
- No restart-safe provider continuation or persistence of approval tokens.
- No shared writable workspace, filesystem tools, MCP/CLI calls, external service integrations, or automatic skill selection.
- No silent fallback to another agent or model when a child fails.

## Test-first implementation sequence

### A. Definition validation and persistence

- Add tests for valid definitions, missing agents, duplicate members/tasks, tasks assigned outside the team, missing/self dependencies, cycles, excessive sizes, malformed stores, atomic persistence, and deterministic topological order.
- Implement versioned local JSON storage with restrictive permissions and atomic replacement.
- Keep profile existence validation in the service layer, not the generic store.

### B. Run lifecycle and orchestration

- Add tests for task ordering, dependency output handoff, no execution of downstream tasks after failure, pause/resume after provider approval, pause/resume after tool approval, no replay of completed children, cancellation, shutdown recovery, and history persistence failures.
- Route all child execution through ProfileTaskService.
- Use existing TaskHistoryStore records as the source of child results when resuming.
- Bound each run to 6 member agents and 12 task nodes; preserve the existing 120-second child task timeout and task/tool call ceilings.

### C. Wails and frontend

- Register a dedicated swarm service and add typed frontend bridge methods.
- Replace only the Swarm workspace placeholder; avoid unrelated UI refactors.
- Show explicit real states only from backend results. Never show a swarm as running from local preview state alone.
- Keep keyboard access, focus visibility, reduced-motion support, and responsive layout.

### D. Documentation and review

- Update the agent execution and tool execution docs with the real Swarm boundary.
- State clearly that autonomous delegation and parallel execution are future work.
- Review permission inheritance, approval continuation, cancellation, recovery, and data duplication.

## Acceptance criteria

- A user can save a team composed only of existing agent profiles.
- A user can define a valid dependency graph and the backend rejects cycles or invalid assignments.
- A run executes child tasks in deterministic topological order through the profile-backed runtime.
- Each child retains its own profile, skills, model/provider policy, tool grants, usage, audit, cancellation, and task history.
- Only explicitly declared dependency outputs are handed to downstream tasks, and they are labeled untrusted.
- Provider approval or tool approval pauses the parent run without replaying completed child tasks.
- Cancellation stops the active child and prevents later nodes from starting.
- App restart marks unfinished swarm runs interrupted and does not resume inference automatically.
- Every new backend path has focused tests; frontend checks/build are expected to remain green.
