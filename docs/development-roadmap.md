# Agent Hub Development Roadmap

**Baseline:** Agent-Hub Shared Technical Specification and Implementation Plan v1.1  
**Updated:** 2026-12-04  
**Branch policy:** Owner-directed development commits go directly to `main`.  
**Release policy:** Do not publish a pre-release until the agreed implementation scope and release gates are complete.

This roadmap consolidates the remaining work identified by the source-based implementation audit. It is an execution plan, not a claim that the listed work is already implemented or tested.

## Current position

Milestones 0 and 5 are complete at their documented scope. Milestones 1–4 have substantial foundations, while Milestones 6–9 still have material implementation or validation gaps. A milestone is not complete merely because its main screen or backend package exists.

| Milestone | Current status | Remaining work |
|---|---|---|
| 0 — Discovery and Specification | Complete | Revisit only when evidence justifies a change |
| 1 — Application Foundation | Core implemented | Windows desktop acceptance; startup/idle resource baseline; persistence and recovery review |
| 2 — Model Gateway | Core implemented; reliability work ongoing | Finish lifecycle persistence/expiry, provider-specific quota classification, provider coverage, pricing/availability evidence, fallback regression coverage |
| 3 — Unified Chat and Workspace | Core implemented; desktop review outstanding | Prior-message editing/regeneration; generic supported-document understanding; compact/restored/maximized UI review |
| 4 — Agent Management and Runtime | Core implemented | Full desktop acceptance; external CLI execution/authentication is tracked under Milestone 7 |
| 5 — Swarm Execution Engine | Core implemented; D1–D7 user-tested | Validate consolidation/conflict handling and advanced collaboration strategies; preserve resource limits |
| 6 — Knowledge and Vault System | Local foundation implemented and user-tested | Cloud adapters/sync/conflict resolution; controlled note editing; retrieval/source improvements; Swarm retrieval; optional semantic/visual features |
| 7 — Integration Manager | Partial; stdio MCP core implemented | Streamable HTTP MCP; CLI execution/auth; external API integrations; safe credential references; resource preview and desktop integration validation |
| 8 — Advanced Workflows | Partial | Conditional branches; external event/webhook triggers; reusable templates/teams where justified; tray/background desktop acceptance |
| 9 — Optimization and Distribution | Core foundation implemented; not release-ready | Performance/security reviews; production trust-key provisioning; signed release; local install/upgrade/rollback/uninstall; target-device measurements |

## Execution sequence

The sequence below is dependency-aware. Work may overlap only when it does not weaken shared contracts or security boundaries. Implementation should be completed before the consolidated regression and acceptance pass.

### Workstream A — Model Gateway reliability (Milestone 2)

1. Audit every provider adapter's error mapping and model lifecycle transitions.
2. Persist runtime observations consistently across restart and catalog refresh.
3. Add provider-aware distinction between exhausted quota, transient rate limits, authentication failures, model-not-found, and plan restrictions.
4. Define safe expiry/reset behavior for exhausted and temporary-error states; never convert unknown pricing into free pricing.
5. Ensure routing excludes known paid, exhausted, and unavailable models; paid use still requires consent.
6. Verify bounded fallback, cancellation, partial-stream behavior, usage reservations, and budget enforcement.
7. Expand provider adapter coverage only where the provider contract and tests can be maintained.

**Acceptance:** deterministic unit tests for every lifecycle transition and provider error class; persistence/restart tests; routing/fallback tests proving paid consent and budget policies cannot be bypassed; no background model probes.

### Workstream B — Agent runtime and CLI execution (Milestones 4 and 7)

1. Define a versioned execution-adapter contract for external CLIs.
2. Implement explicit executable discovery, version/capability checks, and authentication-state reporting without exposing credentials.
3. Add user-configurable per-agent CLI selection and working-directory boundaries.
4. Implement bounded process execution, cancellation, timeouts, output limits, and process-tree cleanup.
5. Treat CLI output as untrusted; do not infer tool permissions from CLI output or agent instructions.
6. Require explicit approval for filesystem writes, command execution, network access, and other sensitive actions.
7. Persist task status and logs without recording secrets; recover interrupted processes safely after restart.

**Acceptance:** tests with fake CLI executables for success, missing binary, unsupported version, authentication failure, timeout, cancellation, oversized output, process exit, and restart recovery; permission-denial and approval tests; local Windows smoke test with supported real CLIs.

### Workstream C — Knowledge and Vault completion (Milestone 6)

1. Finalize storage-provider interfaces without weakening the existing local Markdown source of truth.
2. Select and document the first supported cloud storage adapter based on API support, OAuth/security requirements, and conflict semantics.
3. Implement explicit connect/disconnect, sync-now, pause/resume, and per-Vault sync status.
4. Define conflict handling that never silently overwrites divergent edits; preserve recoverable copies and make resolution observable.
5. Add controlled note creation/editing with explicit user permission, path-scope enforcement, atomic writes, and recovery.
6. Improve source references and retrieval ranking while retaining a local lexical fallback.
7. Add explicit opt-in Swarm Knowledge retrieval with the same Project/Vault scope checks and bounded untrusted excerpts.
8. Evaluate Jev-style enhancement, semantic search, and visual knowledge graphs separately; do not make them prerequisites for reliable local retrieval.

**Acceptance:** offline local use; existing Obsidian Vault compatibility; scoped access and traversal/reparse-point tests; sync add/change/delete/conflict tests; interrupted-sync recovery; no data loss in simulated conflicts; source traceability; note-edit approval tests.

### Workstream D — Integration Manager completion (Milestone 7)

1. Add Streamable HTTP MCP transport with explicit endpoint and trust configuration.
2. Keep stdio and HTTP server lifecycle, discovery, and tool identity behavior consistent.
3. Add secure credential references and narrowly scoped custom environment configuration; never persist secret values in ordinary integration configuration.
4. Add bounded binary-resource handling only for explicitly supported media types and safe previews.
5. Add external API integration contracts and implement only concrete, maintainable adapters.
6. Ensure all remote actions continue through per-agent grants, approval tokens, usage policy, audit, cancellation, and output limits.
7. Validate connection loss, server restart, tool removal, schema changes, and active-call cancellation.

**Acceptance:** protocol conformance tests; fake HTTP/stdio MCP servers; credential redaction; deny-by-default tests; approval-token single-use tests; server disconnect and cancellation tests; local Windows connection review.

### Workstream E — Workflow automation completion (Milestone 8)

1. Define a small, typed condition model before adding arbitrary expressions or scripting.
2. Add conditional branches with explicit handling for missing, invalid, and untrusted values.
3. Add external event/webhook triggers only with authenticated ingress, replay protection, rate limits, and user-visible enable/disable controls.
4. Reuse the existing Agent Task runtime and preserve provider consent, usage budgets, tool approvals, and audit history.
5. Define overlap, missed-event, retry, and duplicate-delivery behavior; do not silently rerun uncertain tasks.
6. Add reusable templates or persistent teams only where they reduce repeated setup without copying permissions.
7. Complete tray/background lifecycle review on Windows.

**Acceptance:** deterministic condition tests; webhook authentication/replay/rate-limit tests; duplicate and out-of-order event tests; approval/budget tests; restart and cancellation tests; tray close/reopen/quit acceptance.

### Workstream F — Chat, UI, and capability accessibility (Milestones 1, 3, 4, 7)

1. Complete desktop review at compact, restored, maximized, and full-screen sizes.
2. Fix verified navigation, scrolling, focus, layout, and accessibility issues from that review.
3. Implement prior-message edit/regenerate only with clear history semantics and safe cancellation of subsequent work.
4. Add generic document understanding only for explicit supported formats, with bounded extraction and clear unsupported-format errors.
5. Make capability labels reflect the selected model, provider adapter, connected integration, and permission state—not assumptions.
6. Ensure preview/browser mode never presents unavailable desktop capabilities as operational.

**Acceptance:** keyboard/focus/navigation checks; screenshot-based layout review at defined window sizes; attachment format tests; edit/regenerate history tests; capability matrix tests.

### Workstream G — Security, performance, and distribution (Milestone 9)

1. Review trust boundaries across providers, agents, tools, MCP, CLI, Vault scopes, workflow triggers, logs, and update handoff.
2. Review Windows path handling, symlinks/junctions/reparse points, process launch, secret storage, and local database migrations.
3. Measure startup, idle CPU/memory, chat responsiveness, and parallel execution on the target low-end Windows device.
4. Reduce measurable regressions without adding unnecessary background polling or heavyweight dependencies.
5. Provision exactly three production public keys only after independent custodians have generated and safely retained their private keys.
6. Require two independent valid signatures for each signed release; private keys must never be sent through chat, committed, or stored in CI secrets.
7. Publish no unsigned release as trusted. Verify manifest, signatures, asset size, and digest before installation.
8. Complete local first-install, upgrade, failed-update rollback, startup acknowledgement, and uninstall tests while verifying that user data remains intact.
9. Decide whether Authenticode signing is in scope and document SmartScreen implications.
10. Publish the pre-release only after the implementation and release gates below pass.

**Acceptance:** security review with no unresolved critical/high issue; measured resource baseline and documented results; Windows installer/update/rollback/uninstall checklist passed; signed-release verification using production public keys; recovery instructions tested.

## Consolidated validation gate

After implementation workstreams A–G are complete, run one coordinated validation pass:

- `go test ./...`
- Frontend dependency lockfile install, Svelte/TypeScript checks, and production build.
- Release tooling and signature-verification tests.
- Windows package build and hosted install smoke test.
- Provider adapter, lifecycle, fallback, budget, cancellation, and streaming tests.
- Agent/CLI, tool authorization, MCP, and process-isolation tests.
- Swarm concurrency, dependencies, context isolation, recovery, and history tests.
- Vault scope, indexing, retrieval, sync, conflict, and editing tests.
- Workflow conditions, event delivery, scheduling, approval, and recovery tests.
- Windows desktop acceptance at required window sizes, tray behavior, and update lifecycle.
- Target-device startup/idle/active resource measurements.
- Final review of logs, secrets, data migration, and recovery documentation.

A failed gate returns the affected workstream to implementation. Do not waive a failing security, data-integrity, paid-consent, or permission test to preserve a release date.

## Release completion criteria

The initial public pre-release is eligible only when:

- The core workflows are usable end to end.
- The selected initial-release feature scope is implemented and documented.
- All required automated tests and Windows acceptance checks pass.
- No critical known security, data-loss, or core-workflow defects remain.
- The installer preserves existing user data and the updater can recover from a failed update.
- Production trust keys are provisioned and signed release verification succeeds.
- Performance results are measured and documented on the target Windows device.
- The README, setup instructions, architecture notes, known limitations, and recovery procedure match the actual build.

## Scope discipline

The v1.1 specification explicitly marks some Milestone 8 items as potential features and not mandatory for the initial release. This roadmap tracks the outstanding work so it is visible; it does not automatically make every speculative enhancement a release blocker. Before implementation, optional items such as visual knowledge graphs, semantic/vector indexing, and additional collaboration strategies should be justified against practical value, performance cost, and maintenance burden. The user's current instruction is to complete the outstanding implementation-plan work before the consolidated test pass; any scope reduction should therefore be agreed and recorded rather than silently assumed.
