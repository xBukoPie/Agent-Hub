# Agent Hub — Contributor Guidance

## Project constraints

- The owner-directed development workflow commits directly to main.
- Do not create, delete, or rewrite contributor branches.
- Preserve existing behavior unless a requested change has a clear benefit and regression checks.
- Keep the application Windows-first for the initial release.
- Keep the architecture a modular monolith; do not introduce microservices without a concrete requirement.
- Distinguish model capabilities, agent capabilities, and execution-environment capabilities.

## Current implementation boundary

The project has moved beyond the initial UI prototype. Chat, provider/model operations, saved agent profiles, bounded agent tasks, tool authorization, usage accounting, bounded parallel Swarm orchestration, and explicit read-only cross-agent task-output sharing are connected to backend services.

Continue implementing only explicitly scoped capabilities. Projects and Knowledge remain incomplete; do not imply MCP/CLI execution, cloud synchronization, or knowledge indexing is available until those features are implemented and tested.

Use illustrative data only when it is visibly identified as sample/preview content. Never present mock statuses as real connectivity or execution.

## Implementation standards

- Prefer the smallest complete change.
- Keep modules focused and avoid unnecessary dependencies.
- Verify actual behavior; compilation alone is insufficient.
- Report checks that could not be run.
- Do not claim third-party agent skills are installed unless their files are present in the active environment.

## Design guidance

Use UI/UX Pro Max guidance for application UI, especially accessibility, interaction feedback, performance, responsive layouts, typography, and semantic color. Taste Skill v2 explicitly targets landing pages and portfolios rather than dashboards or multi-step product UI; do not force its landing-page conventions onto this application.

Graphify is useful once the codebase is large enough to analyze. Superpowers planning/TDD/debugging/review practices should be used for multi-step implementation when available. Ponytail's smallest-complete-change principle and Caveman's concise-output principle are standing preferences.
