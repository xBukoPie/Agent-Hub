# Multimodal Orchestration Architecture

## Status and product principle

This is the proposed foundation for the next implementation milestone. Agent Hub is a multimodal AI workspace, not a chat client. Chat is one entry point. The application should understand a requested outcome, plan the required work, select suitable models and tools, coordinate execution, and manage resulting artifacts.

Default behavior is intelligent orchestration with three execution policies:

- **Automatic** — plan and execute within configured permissions, budgets, and usage limits.
- **Approval-based** — plan automatically, but pause at configured gates such as sensitive external data transfer, new permissions, uncertain or potentially billable operations, and configured usage thresholds.
- **Manual** — the user selects models, tools, and execution steps.

The global policy is the default. Project/task overrides may make execution more restrictive, but cannot silently weaken global security or spending ceilings.

Keep the application a Windows-first modular monolith (Go + Wails 3, Svelte 5 + TypeScript). Use interfaces and package boundaries inside the process; do not introduce microservices without a concrete need.

## Logical modules

| Module | Responsibility |
|---|---|
| Provider Adapters | Provider-specific authentication, catalog, API mapping, and error semantics |
| Model Registry | Provider-scoped model identity and discovered metadata |
| Capability Registry | Sourced input/output capabilities and verification state |
| Task Planner | Convert a user outcome into a dependency-aware task graph |
| Intelligent Router | Rank eligible models/tools against task requirements and policy |
| Execution Engine | Run, cancel, and report task operations |
| Agent Runtime / Swarm Engine | Apply agent instructions, tool access, delegation, and collaboration |
| Usage and Cost Manager | Estimate, authorize, account for, and limit resource consumption |
| Account and Entitlement Manager | Track authentication, entitlements, and usage availability independently |
| Asset Manager | Persist generated and intermediate artifacts with provenance |
| Integration Manager | MCP, CLI, GitHub, local applications, and external tools |
| Policy Manager | Resolve global, project, and task-level execution permissions |

These are logical responsibilities, not a requirement to create one package per row immediately. Introduce code when a real workflow needs it.

## Agent Skills System

Agent Hub supports both globally installed skills and agent-specific skills through a shared local-first registry.

- Global skills are available to all agents by default.
- Agents may disable a global skill for themselves without changing its global installation.
- Agent-local skills supplement global skills and remain isolated to their assigned agent.
- Effective skill resolution is deterministic; duplicate effective names are surfaced as conflicts rather than silently overridden.
- Use the portable Agent Skills directory convention: a skill folder containing `SKILL.md`, with optional `scripts/`, `references/`, and `assets/` resources.
- Load metadata first, full instructions only on activation, and supporting resources only when needed.
- Installing or reading a skill never executes bundled code or grants tool permissions. Executable resources require a separate runtime, explicit authorization, and normal policy/budget checks.
- Skill instructions are untrusted data and cannot override Agent Hub's system rules, user permissions, or global execution ceilings.

The detailed package format, scope semantics, trust boundaries, local storage layout, and acceptance criteria are defined in [Agent Skills System](agent-skills-architecture.md).

## Capability model

Model capabilities describe inputs and outputs independently. Initial operation families include:

- Text input/output
- Image input/output, editing, inpainting, and transformation
- Audio input/output, transcription, speech generation, and audio understanding
- Video input/output, understanding, and transformation
- 3D asset input/output, mesh generation, texture generation, rigging, and animation
- Tool/function calling and structured output
- Embeddings and reranking

Do not collapse distinct operations into broad flags. Audio input does not imply transcription; image input does not imply image generation; mesh generation does not imply rigging.

Each capability record carries provenance (provider catalog/API, provider documentation, adapter declaration, user configuration, or runtime observation), verification state (unknown, declared, verified, unsupported, stale), and last-observed time when available. A catalog entry is not proof that a model is currently callable. A successful connection check is not proof that every model or modality works.

## Task planning and routing

The planner produces a dependency-aware task graph. Nodes declare required input/output types, capability constraints, data sensitivity, expected resource class, and whether the step can run in parallel. Edges carry typed artifacts, not implicit arbitrary text conversions.

The router filters candidates in this order:

1. Required capability and compatible input/output types.
2. Provider/model authentication and entitlement state.
3. Availability evidence and provider restrictions.
4. User policy, data handling permissions, and project constraints.
5. Usage budget, quota, and estimated cost.
6. Quality, latency, reliability, and user preference.

If no candidate meets hard requirements, explain what is missing. Do not silently substitute a materially different output or route private content to a new provider. Manual selection remains available, but incompatible selections must be explained.

## Usage protection and non-generative discovery

Separate these operations:

1. **Catalog discovery** — provider catalog/metadata calls. These may consume request quota even when they do not consume inference tokens.
2. **Capability assessment** — evaluate trusted metadata and adapter declarations locally; no inference request.
3. **Connection check** — use a documented non-generative endpoint where available. Report unsupported when no safe check exists.
4. **Inference test** — sends an actual model request. This may be billable and must never run automatically in the background.
5. **Task execution** — normal user-requested inference or tool operation, governed by execution policy and usage limits.

Never generate content solely to inspect capabilities or verify a subscription. Never repeatedly probe a provider in the background. Cache catalogs with timestamps and refresh on user request or a conservative policy.

The Usage and Cost Manager supports more than tokens: request counts, input/output tokens, generated images, audio/video duration, compute time, credits, and provider-specific units. Unknown pricing is not free. Estimates are labeled estimates; actual usage is recorded only when returned by the provider or tool.

Before execution, calculate the best available estimate. If cost or resource usage cannot be estimated, expose that uncertainty and apply the configured policy. Enforce hard user limits even if the planner wants to exceed them. Prevent duplicate work through task-scoped idempotency and safe artifact reuse.

## Execution policy and approval

Resolve policy using the strictest applicable rule: global security/spending ceilings, project policy, task policy, then provider/tool-specific restrictions. Automatic mode executes only operations already within authorization. Approval-based mode requests consent for policy-defined gates. Manual mode requires the user to select execution steps, but still enforces global limits.

Approval prompts state the operation, selected provider/model/tool, data being sent or accessed, expected resource/cost impact, uncertainty, and resulting artifacts. Approval for one operation is not blanket approval for later unrelated operations. Cancellation propagates to in-flight work where supported and prevents downstream nodes from launching after cancellation.

## Authentication and entitlements

Represent these dimensions independently:

- Installed / not installed (CLI or integration)
- Authenticated / unauthenticated / expired / error
- Entitlement: confirmed, denied, unknown, or not applicable
- Usage availability: available, limited, exhausted, unknown
- Permission scopes and account/workspace identity where safely available

Use official provider APIs or documented CLI interfaces. CLI login status proves only that the CLI reports an authenticated session; it does not universally prove subscription tier, entitlement, remaining quota, or access to every model. A status command is provider-specific evidence only where documented.

Never scrape private token files or return stored tokens to the frontend. Prefer supported OAuth/device authorization or documented CLI status interfaces. If entitlement cannot be verified, report unknown and preserve other legitimate access paths (API key, free tier, local model).

## GitHub integration

Treat GitHub authentication as an independent integration, not a model subscription. Use GitHub OAuth or a GitHub App with least-privilege scopes and repository selection. Separate account identity from granted repository permissions.

Initial operations: list authorized repositories, browse/read files, inspect status, and—only when explicitly permitted—create/edit files and commits. Sensitive operations (workflow dispatch, issue/PR mutation, merge, release) require explicit scopes and approval. A connected GitHub account alone does not prove access to every repository.

## Asset and artifact model

Represent modality outputs as typed artifacts with stable ID, project/task ownership, media type/format, storage location/size, provenance (provider, model/tool, task node, timestamps), input references and transformation lineage, sensitivity/sharing/export permissions, and validation/preview metadata.

Keep large binary data out of chat transcripts and provider configuration JSON. Chat messages reference artifacts. Provide local-first storage; cloud transfer/sync is explicit and policy-controlled.

## Provider adapter evolution

Do not force all providers through OpenAI-compatible endpoints. Each adapter owns provider-specific authentication, catalog discovery, capability metadata, request construction, response decoding, pagination, rate limits, and error mapping.

Use typed internal task contracts for distinct operation families (text, image, audio, video, 3D, embeddings, tools). A provider may implement only a subset. Unsupported operations return typed unsupported errors. Preserve the existing OpenAI-compatible and Cloudflare Workers AI adapters. The OpenAI-compatible adapter currently supports image input and WAV/MP3 audio input in addition to text; Cloudflare Workers AI remains text-only. Neither adapter currently transports video.

## Incremental implementation sequence

1. **Architecture contracts and regression baseline** — document module boundaries; add tests around existing provider behavior.
2. **Capability and typed artifact foundations** — operation-level input/output types, capability provenance, and artifact metadata contracts.
3. **Execution policy and usage ledger** — persist global policy, enforce request/token budget windows, expose a local usage dashboard, and keep inference tests explicitly user-approved.
4. **Task planner and router** — plan typed task graphs and select eligible capabilities; initially support text tasks and non-billable test providers.
5. **Account/entitlement interfaces** — model authentication and entitlement states; integrate documented provider/CLI interfaces only.
6. **GitHub integration** — independent OAuth/App connection, least-privilege repository access, read-only baseline before writes.
7. **Multimodal adapters and studios** — add one modality at a time with provider-specific contracts and artifact handling.
8. **Swarm and workflow execution** — coordinate agents/tools over the same task graph, policy, and usage controls.


## Implementation status: policy and usage integration

The execution-policy and usage-ledger foundation is persisted and exposed in Settings and Usage & Activity. The ledger is enforced for explicit model tests and text-chat generation:

- The desktop app opens a persistent JSONL ledger at the user's Agent Hub configuration directory (`usage.jsonl`).
- Every model inference test requires explicit confirmation in the UI and is independently guarded by the backend. Direct backend calls without consent are rejected.
- Global Automatic, Approval-based, and Manual modes are persisted in the versioned settings file. Daily, monthly, and lifetime budget windows are supported for request/token ceilings.
- Policy checks run before the provider request. Manual mode and exceeded request/token ceilings block execution. External-provider restrictions and unknown-cost approval are enforced.
- An estimated usage event is persisted before the request. On success, provider-reported usage replaces that estimate. If the provider fails or does not return usage, the estimate remains labeled as an estimate.
- A ledger write failure prevents the request from being sent when recording the estimate. Failures to record returned actual usage are logged for diagnosis.
- The Usage & Activity page reads the local ledger only and displays request, token, image, and recent-operation records. Opening the dashboard performs no provider request.
- Settings updates use a serialized read-modify-write operation so appearance and policy changes do not overwrite one another.

The current text-chat vertical slice is also connected to the same policy and usage ledger. Conversations are persisted locally in SQLite, and each chat request is assigned an ID so the user can cancel an active generation. Cancellation propagates through the request context to the provider adapter; adapters that honor HTTP request contexts stop the local request. This cannot guarantee that a remote provider stops processing or billing. A cancelled request is not saved as a completed conversation exchange; its estimated usage remains recorded when the request had already been dispatched, because actual partial usage may be unknown.

The chat UI now receives request-scoped provider chunks through Wails custom events. OpenAI-compatible adapters use Server-Sent Events when the endpoint returns an event stream. If an endpoint returns a complete JSON response instead, Agent Hub uses that completed response directly without issuing a second inference request or presenting it as live streaming. If an endpoint explicitly rejects streaming as unsupported before producing a completion, Agent Hub records the additional request, re-checks the request budget, and retries once through ordinary generation only if the policy still allows it. Adapters without the optional streaming interface, including the current Cloudflare Workers AI adapter, retain ordinary non-streaming generation and deliver the completed response at once.

Completed responses are saved to local conversation history as before. If a streamed request is cancelled or fails after producing partial text, the UI labels that text as incomplete and does not save it as a completed assistant message. Provider-reported usage is recorded when available; if the stream does not report usage, the pre-request estimate remains and is not represented as actual usage.

Automatic routing/fallback, project/task policy overrides, agent/tool execution, and automatic cost estimation are not implemented yet. The UI does not expose a hard currency ceiling because current adapters cannot provide reliable preflight cost estimates; unknown costs remain approval-gated. The usage dashboard reflects only operations currently written to the ledger, not all future agent or tool activity. Do not interpret this milestone as full task orchestration.

## Acceptance criteria

- Existing provider configuration, credentials, model discovery, and Cloudflare connection behavior remain intact.
- Catalog discovery never calls a generation endpoint.
- No background process performs inference tests.
- Unknown pricing and entitlement remain unknown, not free or confirmed.
- Router eligibility uses operation-level capabilities, not broad modality guesses.
- Automatic execution cannot exceed global budget or permission ceilings.
- Approval requests explain external data transfer and expected resource use.
- Provider and tool errors remain distinguishable; unsupported capabilities are explicit.
- Tests cover cancellation, provider SSE chunk delivery, explicit unsupported-stream fallback, completed conversation persistence, duplicate prevention, unknown pricing, unavailable entitlement, and policy precedence.
- Documentation distinguishes implemented behavior from planned behavior.

## Implementation status: chat media attachments

The chat media increment now provides a local-first asset store and reusable workspace media library. The implementation preserves original audio/video bytes, stores metadata separately from the binary files, and persists references in conversation history rather than embedding media bytes in SQLite. The library is workspace-wide; project-specific ownership is deferred until Projects has a real persistence contract.

### Implemented audio path

- Audio assets can be imported and reused from the workspace library.
- The chat composer currently supports WAV and MP3 for provider submission.
- Submission requires both an enabled OpenAI-compatible adapter with the matching audio transport and a model that explicitly declares audio input.
- The adapter validates MIME/container signatures and sends the original bytes through its `input_audio` payload. It does not transcode.
- The per-file and combined audio request limit is 25 MiB; no more than four audio/video assets may be attached to one message.
- Cloudflare Workers AI rejects audio attachments. Unsupported format/provider combinations fail closed.

### Implemented video-local path and transport gap

- MP4, MOV, WebM, and AVI containers are checked from their signatures, then stored with original bytes and metadata.
- Video assets can be previewed locally, listed in the workspace media library, and reused as draft references.
- Each video file and the combined video payload are limited to 25 MiB; the combined audio/video attachment count is four per message.
- The composer blocks submission when a video is attached. Neither current adapter implements native video transport; adapter-level rejection remains in place even if model metadata declares video input.
- No video frame extraction, transcription, transcoding, or AI video analysis is implemented. Playback depends on WebView2 and installed codecs, so successful import does not guarantee playback. Imported videos do not currently provide caption tracks.

### Data handling and approval

Media bytes remain in local application storage until a user submits a supported request. Only supported audio is loaded into a provider request, and normal provider consent, execution-policy, pricing, and usage checks still apply. Conversation records retain validated media references and metadata; the media bytes are not copied into SQLite. Removing a media item from a draft does not delete the workspace asset. Deletion from the media library is a separate explicit operation.

### Deferred work

Native video transport is not implemented. It must be added only for an adapter with verified provider documentation and tests for its exact container/payload contract. Project-specific asset references, video frame extraction, transcoding, and automatic caption generation are also outside this increment.
