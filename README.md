# Agent Hub

A Windows-first desktop workspace for working with multiple AI models and agents through a unified environment.

## Implementation status

See [Implementation Audit](docs/implementation-audit.md) for the current milestone assessment, capability boundaries, and release gates.

See [Development Roadmap](docs/development-roadmap.md) for the consolidated remaining implementation work, dependencies, acceptance criteria, and final validation gate.

## Current direction

- **Desktop runtime:** Go + Wails 3
- **Frontend:** Svelte 5 + TypeScript + Vite
- **Initial platform:** Windows
- **Architecture:** Modular monolith
- **Development branch policy:** All project-owner development commits are made directly to `main`. No development branches are created. Branches are reserved for external contributors.

## Architecture principles

- Keep model capabilities, agent capabilities, and execution-environment capabilities distinct.
- Preserve proven behavior when integrating components from AgentAPI.
- Keep local operation viable; cloud features remain optional.
- Make permissions, execution, and resource usage visible and controllable.
- Prefer small, testable modules over distributed services or unnecessary abstractions.
- Verify behavior, not only compilation.

## Current implementation

### UI foundation

The interface includes ten primary workspaces: Chat, Projects, Knowledge, Agents, Swarm, Workflows, Integrations, Models, Activity, and Settings. Navigation, command search, and the monochrome charcoal theme are implemented.

Chat is connected to local conversation storage, configured providers, model selection, streaming where supported, policy checks, and usage accounting. Agent profiles, bounded task execution, and the Swarm workspace are connected to local backend services. Swarm supports saved teams, validated task graphs, bounded parallel runs (up to two active child tasks across the application), dependency gating, explicitly selected read-only context sharing, approval pauses, child-task history, and coordinator-generated plan drafts that users must review and save manually.

Workflow Automation supports saved, ordered sequences of Agent profiles, explicit manual execution, step-by-step run history, cancellation, and approval-aware continuation. Every step uses the existing Agent Task runtime and its provider consent, usage, tool authorization, and audit policies. Prior step output is bounded and treated as untrusted reference data. Runs are local and are never automatically retried after application restart. Recurring schedules and external triggers are not implemented yet. See [Workflow Automation](docs/workflow-automation.md) for its execution and security boundaries.

Projects use local SQLite records with create/edit/archive/restore and archive-gated permanent deletion. A Project can reference existing conversations, media assets, Vaults, Agent Task history, and Swarm Run history without copying or taking ownership of those records. Project details can open linked Agent Task and Swarm Run history directly. Chat can persist an active Project context per conversation while retaining other Project associations. Deleting a conversation, media asset, Agent Task, or Swarm Run cleans its Project references; startup reconciliation also removes dangling references. Project links are organizational metadata and do not grant execution or tool permissions.

The Knowledge workspace supports local Vault registration and verification, explicit Project/Vault path scopes, scoped read-only Markdown browsing, manual indexing and refresh, and bounded local lexical search. Chat and single-agent tasks can retrieve bounded Knowledge excerpts only when the user explicitly opts in. Notes remain untrusted reference data. Note editing, semantic/vector search, automatic background indexing, and Swarm Knowledge retrieval are not implemented. MCP server connections and governed remote-tool execution are implemented. CLI discovery is on-demand and read-only; CLI task execution and cloud sync are not implemented.

### Backend foundation

The first Go backend layer is now present:

- Wails application service registered with the desktop runtime.
- Frontend calls for application health and appearance settings.
- Versioned JSON configuration stored in the user's application config directory.
- Structured JSON logging stored in the user's cache directory.
- Unit tests for configuration and service persistence.

Only appearance preferences are stored in the settings file. Provider API keys are handled by the separate credential service and are never written to this JSON configuration.

See [Backend Foundation](docs/backend-foundation.md) for the architecture, storage locations, service contract, and verification steps.

The Project and Knowledge boundaries and implementation details are documented in [Workspace and Knowledge Architecture](docs/workspace-and-knowledge-architecture.md).

### Model Gateway foundation

The provider-neutral gateway package is present under `internal/modelgateway`:

- Provider contract for model discovery and generation, with a message contract for text and media attachments.
- Thread-safe provider registry with duplicate-ID protection.
- Provider-scoped model references and metadata for capabilities, availability, pricing status, and model limits.
- Explicit routing to the selected provider.
- Request validation and provider/model mismatch checks.

The OpenAI-compatible adapter is implemented under `internal/providers/openaicompat`:

- Configurable HTTP/HTTPS base URL and provider identity.
- API-key retrieval through an injected credential-source interface; no credentials are persisted by the adapter.
- Model discovery through `/models` and generation through `/chat/completions`.
- Text, image input, WAV/MP3 audio input, function tools, and optional Server-Sent Events streaming.
- Typed HTTP errors, response-size limits, request cancellation, and mock-server tests.

The Cloudflare Workers AI adapter currently supports text chat only. Model capability declarations and adapter transport support are separate checks; a model declaration alone does not make an unsupported payload transportable.

See [Model Gateway Foundation](docs/model-gateway.md) for package boundaries, adapter configuration, supported API behavior, and deliberate non-goals.


### Chat media attachments

Agent Hub uses a local-first media asset store. Original audio/video bytes are kept outside SQLite; conversation messages retain validated asset references and metadata. The workspace media library lists reusable local assets without loading their bytes until needed. Reusing an asset does not duplicate its stored file, and removing it from a draft does not delete the library asset.

- **Audio:** WAV and MP3 can be submitted through the OpenAI-compatible adapter only when the selected model explicitly declares audio input. The adapter validates the MIME/container and sends the original bytes using its `input_audio` payload. Cloudflare Workers AI does not currently accept audio attachments.
- **Video:** MP4, MOV, WebM, and AVI containers are signature-checked, stored, previewed, and reusable locally. Video attachments cannot currently be submitted to any configured provider adapter; the composer blocks sending while a video is attached. No frame extraction, transcoding, or video analysis is implemented.
- **Limits:** Up to four audio/video assets combined per message. Audio and video each have a separate 25 MiB per-file and combined-per-kind request limit. Images have their existing separate limits.
- **Privacy and consent:** Media remains local until a user submits a supported request. Provider transfer is subject to the normal execution policy, cost approval, and selected provider/model.
- **Playback:** Video playback depends on Windows WebView2 and installed codec support. A file may pass container validation and still fail to play on a particular system. Imported videos do not currently include caption tracks.
- **Scope:** The media library remains workspace-wide. Projects can store explicit references to existing media assets without moving or duplicating their bytes. Project-to-Vault associations, the Knowledge workspace integration, and persistent Project context in Chat are implemented.

See [Model Gateway Foundation](docs/model-gateway.md), [Model Routing](docs/model-routing.md), and [Multimodal Orchestration Architecture](docs/multimodal-orchestration-architecture.md) for adapter and routing details.


### Integrations

The Integrations workspace supports local MCP servers over stdio using the official Go MCP SDK. Server definitions are stored locally and remain inert until the user explicitly connects. Executables are launched directly with an argument vector; Agent Hub does not invoke a shell or persist arbitrary environment-variable values.

- **MCP connection and discovery:** Save, edit, enable, connect, disconnect, refresh, and remove local MCP server definitions. The workspace displays negotiated server identity and discovered tools, resources, and prompts.
- **Remote tool authorization:** Discovered tools are registered through the existing tool authorization service. Every remote tool starts denied for every agent, is marked as an external-service/external-data operation, and requires user approval for each call. JSON Schema input validation, bounded outputs, usage accounting, audit records, timeouts, and cancellation are preserved. Remote annotations cannot lower the approval requirement.
- **Resources and prompts:** Users can explicitly preview advertised text resources and prompt results. Previews are bounded and labeled as untrusted. They are not automatically inserted into Chat, Agent, or Swarm context. Binary resource previews are not supported.
- **CLI discovery:** A user-triggered PATH lookup checks for Claude Code, OpenAI Codex CLI, Gemini CLI, and OpenCode. It does not execute the programs, inspect versions, authenticate, or run tasks. CLI execution adapters are not implemented.
- **External applications:** Applications that expose an MCP server can be connected through the same MCP workspace and security boundary. Applications without an MCP interface require a dedicated scoped adapter; generic desktop automation is not claimed.
- **Credentials:** MCP child processes receive a small allowlist of operating-system environment variables; unknown parent environment variables and Agent Hub provider secrets are not inherited. Credential references are not yet supported. Do not place secrets in command arguments.

See [Integration Architecture](docs/integration-architecture.md) for implementation boundaries, security behavior, and limitations.

### Workflow automation

The Workflows workspace supports manual and recurring daily/weekly runs. Schedules use the selected local time zone, can be paused or resumed, and are persisted locally. Scheduled runs use the same Agent Task execution, provider-consent, budget, tool-approval, and audit boundaries as manual runs. Only one workflow run can be active at a time; missed or busy schedule occurrences are skipped rather than queued.

The default runtime mode is **While Agent Hub is open**. Users may opt into **Continue in background**, which hides the main window to the system tray when closed. Agent Hub must remain running for schedules to execute. Choosing Quit, ending the process, signing out, or shutting down stops scheduling; missed runs are not replayed after restart. This is not a Windows service and does not start automatically at login.


## Development requirements

- Go 1.26+
- Node.js 24 and npm
- Wails 3 CLI v3.0.0
- NSIS (Windows installer packaging; `makensis` must be available on `PATH`)
- WebView2 Runtime on Windows

See the official [Wails documentation](https://v3.wails.io/) for installation and setup.

## Run the browser-only UI preview

```powershell
cd frontend
npm install
npm run dev
```

Open the local address printed by Vite (the configured default is http://127.0.0.1:9245). The browser preview has no Go backend; settings changes are session-only.

## Run the desktop application

From the repository root:

```powershell
cd frontend
npm install
npm run check
npm run build
cd ..
go test ./...
go run .
```

The frontend must be built before the first desktop launch because Wails embeds `frontend/dist` into the executable. The current frontend bridge calls registered Wails service methods by name through the Wails runtime.

### Build the Windows installer (smoke package)

Install the pinned Wails CLI and NSIS, then run this command from the repository root:

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0
wails3 package GOOS=windows INSTALL_SCOPE=user
```

The packaging task installs frontend dependencies with `npm ci`, runs the Svelte/TypeScript check, builds the frontend, verifies that the application and package metadata agree, and builds the Windows x64 executable and NSIS installer.

Outputs:

- `bin/Agent-Hub.exe`
- `bin/Agent-Hub-amd64-installer.exe`

The default `user` scope installs under the current user's `%LOCALAPPDATA%\\Programs\\Agent Hub` directory and does not request administrator privileges. The installer includes a selectable Desktop shortcut and a Start Menu shortcut. It generates the WebView2 bootstrapper and runs it only when the runtime is not already detected.

**This is a smoke package, not a public release.** It has no validated high-resolution application icon and is unsigned. Local installation, upgrade, rollback, and uninstall behavior still require manual verification. Uninstall removes the installed application files and shortcuts only; it does not recursively delete AppData, WebView2 profile data, Vaults, Projects, credentials, or configuration.

The `Windows Package Check` GitHub Actions workflow can be run manually and automatically validates changes to its own workflow or `.gitignore`. It builds the installer but does not upload Actions artifacts or publish a GitHub Release. A separate `Windows Testing Release` workflow runs only when an explicit `vMAJOR.MINOR.PATCH` tag is pushed. It verifies that the tag matches all application version metadata, builds the Windows x64 executable and per-user installer, generates SHA-256 checksums, and publishes the files as an **unsigned testing prerelease** in this repository. It does not upload Actions artifacts or create a stable/latest release. No tag has been published as part of implementing this workflow. The smoke package has passed hosted Windows packaging validation; local install/upgrade/rollback/uninstall testing is still pending. Production signing and the in-app/independent updater remain unimplemented. The 2-of-3 Ed25519 verification foundation is being implemented separately; no production public keys have been provisioned and the unsigned testing workflow remains untrusted. See [Release Signing and Key Management](docs/release-signing-and-key-management.md).

### Provider credential management

Windows builds use Windows Credential Manager for provider API keys through `internal/credentials`. A dedicated Wails service supports saving, checking, and deleting credentials without returning stored secret values to the frontend. Unsupported platforms explicitly report secure storage as unavailable rather than falling back to plaintext files.

See [Model Gateway Foundation](docs/model-gateway.md) for credential storage boundaries and adapter behavior.

### Provider management

The Models workspace now has a first functional provider manager backed by `internal/providerservice` and `internal/providerconfig`. It supports OpenAI-compatible provider definitions, credential-presence checks, enable/disable, removal, connection checks through `GET /models`, and explicit model discovery.

Provider metadata is stored in `providers.json`; API keys remain in Windows Credential Manager. Connection results are session-local. Chat uses the configured provider/model catalog; actual support still depends on the selected adapter and model.

See [Model Gateway Foundation](docs/model-gateway.md) for current provider-management behavior and limitations.


### Provider availability and model catalog intelligence

The Models workspace now distinguishes provider connectivity from model-level generation availability. Users can explicitly test a discovered model with a small generation request after confirming that it may consume quota or incur charges. Successful tests and explicit model-not-found responses update the session-local availability signal; authentication errors, rate limits, and other failures remain distinct and do not falsely mark a model unavailable.

The discovered model catalog supports name/ID search and availability/pricing filters. Capabilities are reported as unknown unless a provider or trusted metadata source supplies them. Generic OpenAI-compatible model listings do not reliably expose pricing, quota, capability, or context-window details; these are not guessed. Provider-specific quota monitoring and continuous background polling remain out of scope.


Provider model catalogs are automatically discovered for enabled providers when the provider list loads or refreshes. Each provider has a collapsible model list, and the overview displays the total discovered model count. Users can run availability tests for all discovered models in enabled providers with one confirmation; tests run sequentially, show progress, and can be stopped after the current request.
