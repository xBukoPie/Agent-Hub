# Integration Architecture

## Status

- **Roadmap:** Phase 7 — Integrations.
- **Decision status:** Phase 7 implementation completed for MCP-compatible integrations and read-only CLI discovery.
- **Platform:** Windows-first, local-first, modular monolith.
- **Implemented:** Local stdio MCP server configuration and lifecycle; protocol negotiation; tool/resource/prompt discovery; dynamically registered MCP tools routed through the existing authorization service; explicit resource/prompt previews; on-demand CLI PATH detection.
- **External application scope:** Any application that exposes a compatible MCP server can be connected through the MCP integration. Direct connectors for applications without MCP remain deferred until a specific workflow and capability contract are selected. Generic desktop automation is not supported.
- **Limitations:** MCP configuration currently has no credential-reference or environment-variable support. CLI executables are detected but not launched. HTTP MCP transport, binary resource preview, automatic background connection, and automatic context injection are not implemented.

## Goals

1. Connect external tool servers without coupling Agent Hub to one vendor or runtime.
2. Reuse the existing tool authorization, budget, approval, and audit boundaries.
3. Keep integration configuration local and secrets in the operating-system credential store.
4. Make connection state truthful: configured, connecting, connected, disconnected, or error.
5. Keep each integration independently manageable and prevent implicit access inheritance.
6. Support CLI agents and application-specific integrations through separate adapters rather than treating every executable as an MCP server.

## Integration categories

### MCP servers

MCP is the first integration target because it provides a protocol-level contract for tool discovery and invocation. The current transport is stdio, where Agent Hub launches a configured process and communicates through the SDK-managed MCP JSON-RPC transport. Streamable HTTP is not implemented yet.

Use the official Go MCP SDK rather than implementing JSON-RPC, framing, protocol negotiation, pagination, and cancellation manually. Pin a stable SDK release that supports the current protocol revision and required legacy revisions; do not adopt a pre-release solely to obtain the newest feature.

### CLI agents

CLI integrations are distinct from MCP servers. The current on-demand detector checks PATH for Claude Code (`claude`), OpenAI Codex CLI (`codex`), Gemini CLI (`gemini`), and OpenCode (`opencode`). It reports the resolved executable path only; it does not run `--version`, authenticate, read user files, or execute tasks. CLI task execution remains disabled until each executable has a dedicated adapter and permission contract.

### External applications

Applications that expose a compatible MCP server are supported through the MCP connection manager. Their advertised tools use the same per-agent deny-by-default grants, external-data policy, usage accounting, approval gates, audit trail, output limits, and cancellation. A user-configured server name can identify the target application in the workspace. This does not imply that Agent Hub can control unrelated desktop UI or access arbitrary application data.

Applications without MCP require a dedicated adapter that declares exact operations, data boundaries, and permission requirements. No generic desktop-control connector is shipped in this phase.

## MCP server configuration

A saved server definition should contain only non-secret configuration:

- Stable generated ID and display name.
- Transport kind (stdio only in the current implementation).
- Executable path or executable name.
- Argument list, stored as individual arguments rather than a shell command string.
- Enabled/disabled state.
- Creation and update timestamps.
- Optional working directory only when explicitly supplied.
- A schema version for future migration.

MCP child processes receive only an allowlist of operating-system environment variables needed for process startup and common runtime paths. Unknown parent environment variables, including Agent Hub provider secrets, are not inherited. Arbitrary environment-variable values and credential references are not yet supported. Do not place secrets in command arguments.

Validation must reject empty executable names, oversized names/arguments, NUL bytes, excessive argument counts, invalid IDs, and unsupported transport kinds. Never concatenate executable and arguments into a shell command. Start the configured executable directly with an argument vector; do not invoke a shell as an intermediary.

A saved definition is inert. Adding or editing it does not launch a process. Connection is an explicit user action. Disabling or deleting a definition must stop its active process first; if shutdown fails, report that failure rather than silently discarding the running-process reference.

## Connection lifecycle

1. **Configured:** A valid definition is saved; no process is running.
2. **Connecting:** The user explicitly requests connection. The service launches the process and performs MCP protocol negotiation with bounded timeouts.
3. **Connected:** The MCP client has completed negotiation and can list the server's advertised capabilities.
4. **Disconnected:** The process/session has been closed or exited.
5. **Error:** Launch, negotiation, discovery, or shutdown failed. Keep a safe diagnostic summary, not raw secrets or unbounded server output.

The connection manager discovers tools, resources, and prompts. Tool metadata is dynamically registered through the existing tool authorization service, but each tool remains denied for every agent until explicitly granted. All remote MCP calls require user approval and are marked as external-service/external-data operations. Resource reads and prompt previews require an explicit user action, are bounded, and are displayed as untrusted content; they are not automatically inserted into Chat, Agents, or Swarm context.

Use bounded connection and request timeouts, bounded protocol frames, bounded captured stderr, and cancellation-aware shutdown. A process that exits unexpectedly must transition to disconnected/error and release its session resources. Application shutdown must close all sessions and wait for managed processes to exit within a bounded interval.

## Tool discovery and authorization boundary

An MCP server's tool list is untrusted metadata. It is not an authorization grant.

- Discovered tools must be namespaced by the owning integration ID to prevent collisions.
- Tool names, descriptions, schemas, and annotations must be bounded and validated before display or registration.
- A server cannot register Go handlers or modify the built-in registry directly.
- A discovered tool is not automatically available to every agent.
- Agent Hub must not inherit tool permissions from a Project, Vault, skill, another agent, or another MCP server.
- The default permission is denied.
- Future invocation must route through the existing typed tool authorization service, usage ledger, one-time approval mechanism, and append-only audit trail.
- External MCP calls must be marked as external-service and external-data operations. Unknown cost remains unknown; it is never assumed free.
- Write or destructive operations require approval. A remote server's own annotations cannot weaken Agent Hub policy.
- MCP tool output and server-provided instructions are untrusted data. They cannot change system policy, tool grants, approval state, or permissions.

Remote MCP tools use a dedicated dynamic registry path. Their input schemas are resolved locally (external schema references are not fetched) and validated before invocation. Calls go through the normal per-agent permission checks, approval tokens, policy evaluation, usage reservations, and audit logging. Disconnect, process exit, refresh removal, and application shutdown unregister dynamic tools and cancel active calls. Remote annotations are treated as untrusted hints and cannot reduce the default write-risk/approval policy.

## Permissions and data boundaries

- A Project association does not grant access to an MCP server.
- A Vault association does not grant filesystem access to an MCP server.
- An agent's skill assignment does not grant MCP tools.
- A tool grant applies to one agent and one exact namespaced tool ID.
- Revoking a grant must prevent future calls and cancel any active call where cancellation is supported.
- Secrets must remain in the OS credential store and never appear in UI diagnostics, task history, or audit records.
- Raw tool arguments and results must not be written to audit logs. Store hashes and bounded lifecycle metadata instead.

## UI requirements

The Integrations workspace should show real backend state, not static sample statuses.

For each MCP server, display:
- Name and transport.
- Actual connection state.
- Server implementation name/version after successful negotiation.
- Last connection or error summary.
- Discovered tool count.
- Explicit Connect, Disconnect, Refresh tools, Edit, and Remove actions as applicable.

The add/edit flow explains that saving a server does not connect it. The Connect action explicitly launches the configured process. Errors are surfaced as bounded connection or discovery diagnostics.

Discovered tool details are inspectable without executing them. The authorization bridge registers eligible tools, but every tool starts denied for every agent. Per-agent permissions remain independently controlled.

## Implementation sequence

### Phase 7.1 — MCP connection and discovery

**Status: Implemented**

- Versioned local JSON configuration and Wails management APIs.
- Explicit stdio process startup with direct argument arrays; no shell intermediary.
- SDK-managed protocol negotiation, connection state, bounded diagnostics, discovery pagination, and process shutdown.
- Discovery for tools, resources, and prompts.
- Tests for configuration persistence/validation, missing executables, fake lifecycle transitions, and a real stdio MCP subprocess handshake. Windows CI verifies the package and desktop build.

### Phase 7.2 — MCP tool authorization bridge

**Status: Implemented**

- Namespaced tool IDs fingerprint server identity/version, tool name, description, and input schema.
- Strict local JSON Schema resolution and validation; remote references are never fetched.
- Dynamic adapters register only through the existing tool authorization service.
- Every remote MCP tool is deny-by-default, marked external-service/external-data, conservatively classified as write-risk, and requires user approval on every invocation. Server annotations cannot weaken this.
- Usage reservations, audit logging, bounded output, timeouts, and cancellation remain active.
- Disconnect, process exit, tool-list refresh, and shutdown unregister stale tools and cancel active calls.
- Tests cover explicit agent grants, approval, schema enforcement, external-reference rejection, and disconnect cancellation.

### Phase 7.3 — MCP resources and prompts

**Status: Implemented**

- Explicit text-resource previews are limited to 256 KiB and reject binary content.
- Prompt previews validate required/known arguments and are limited to 64 KiB.
- Both preview types carry an untrusted-content notice and are never automatically inserted into Chat, Agents, or Swarm.

### Phase 7.4 — CLI agent discovery

**Status: Implemented**

- On-demand PATH lookup for Claude Code, OpenAI Codex CLI, Gemini CLI, and OpenCode.
- Detection does not execute the CLI, probe its version, authenticate, or run tasks.
- CLI execution remains disabled until dedicated adapters and permission models are implemented.

### Phase 7.5 — External application connectors

**Status: Implemented for MCP-compatible apps**

- Applications that expose a compatible MCP server can be integrated through the same connection manager and governed tool bridge.
- Applications without MCP require a separate scoped adapter after a concrete workflow is defined.
- No generic desktop automation or unrestricted UI control is provided.

## Non-goals

- Automatically connecting every configured server at startup.
- Automatically executing discovered tools.
- Automatically trusting server annotations or tool descriptions.
- Running arbitrary shell strings.
- Passing all Vault paths or Project data to external integrations.
- Automatically installing MCP servers or CLI agents.
- Silent background authentication, inference, or process execution.
- Treating MCP support as equivalent to unrestricted local computer control.

## Acceptance criteria for Phase 7.1

- Server definitions persist across application restarts without storing secrets.
- Saving a definition never launches a process.
- Connect launches the exact configured executable with the exact argument vector and no shell intermediary.
- Connection status reflects the real process and negotiated MCP session.
- Invalid configuration and protocol failures are surfaced as bounded, useful errors.
- Discovered tools remain unavailable to agents until individually granted; every remote invocation requires user approval.
- Disconnect and application shutdown close sessions and terminate managed processes within bounded time.
- No Project, Vault, skill, or agent permission is inherited.
- Windows CI covers configuration, lifecycle, cancellation, and discovery tests.
