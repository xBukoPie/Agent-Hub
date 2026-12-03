# Integration Architecture

## Status

- **Roadmap:** Phase 7 — Integrations.
- **Decision status:** Architecture baseline for the first MCP integration slice.
- **Platform:** Windows-first, local-first, modular monolith.
- **Current implementation:** The Integrations page is still a placeholder. The application has a typed tool registry, per-agent grants, approval gates, usage accounting, and audit logging, but it has no MCP client, CLI-agent integration, or external-application connector yet.
- **First implementation target:** Manage local MCP servers over stdio, connect on explicit user action, and discover their advertised tools without executing them. Tool invocation is a separate milestone.

## Goals

1. Connect external tool servers without coupling Agent Hub to one vendor or runtime.
2. Reuse the existing tool authorization, budget, approval, and audit boundaries.
3. Keep integration configuration local and secrets in the operating-system credential store.
4. Make connection state truthful: configured, connecting, connected, disconnected, or error.
5. Keep each integration independently manageable and prevent implicit access inheritance.
6. Support CLI agents and application-specific integrations through separate adapters rather than treating every executable as an MCP server.

## Integration categories

### MCP servers

MCP is the first integration target because it provides a protocol-level contract for tool discovery and invocation. The first transport is stdio, where Agent Hub launches a configured process and communicates over newline-delimited JSON-RPC. Streamable HTTP can be added later behind the same client boundary.

Use the official Go MCP SDK rather than implementing JSON-RPC, framing, protocol negotiation, pagination, and cancellation manually. Pin a stable SDK release that supports the current protocol revision and required legacy revisions; do not adopt a pre-release solely to obtain the newest feature.

### CLI agents

CLI integrations are distinct from MCP servers. Discovery may identify known executables and report their installed versions, but detection alone must not launch an agent, authenticate, access files, or execute a task. Each supported CLI needs an explicit adapter describing its invocation contract, input/output handling, cancellation, and supported capabilities.

### External applications

Desktop applications require application-specific connectors. A detected application is not automatically controllable. Each connector must declare exactly which operations it supports and which local resources it can access. MCP servers exposed by an application should be treated as MCP integrations, not as proof that arbitrary desktop automation is available.

## MCP server configuration

A saved server definition should contain only non-secret configuration:

- Stable generated ID and display name.
- Transport kind (stdio initially).
- Executable path or executable name.
- Argument list, stored as individual arguments rather than a shell command string.
- Enabled/disabled state.
- Creation and update timestamps.
- Optional working directory only when explicitly supplied.
- A schema version for future migration.

Do not persist arbitrary environment-variable values in the configuration file. Secret environment values require a separate credential-reference design and must never be returned to the frontend or written to logs.

Validation must reject empty executable names, oversized names/arguments, NUL bytes, excessive argument counts, invalid IDs, and unsupported transport kinds. Never concatenate executable and arguments into a shell command. Start the configured executable directly with an argument vector; do not invoke a shell as an intermediary.

A saved definition is inert. Adding or editing it does not launch a process. Connection is an explicit user action. Disabling or deleting a definition must stop its active process first; if shutdown fails, report that failure rather than silently discarding the running-process reference.

## Connection lifecycle

1. **Configured:** A valid definition is saved; no process is running.
2. **Connecting:** The user explicitly requests connection. The service launches the process and performs MCP protocol negotiation with bounded timeouts.
3. **Connected:** The MCP client has completed negotiation and can list the server's advertised capabilities.
4. **Disconnected:** The process/session has been closed or exited.
5. **Error:** Launch, negotiation, discovery, or shutdown failed. Keep a safe diagnostic summary, not raw secrets or unbounded server output.

The first slice discovers tools and displays metadata only. It does not call tools, read resources, fetch prompts, or pass server instructions into an agent context.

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

The existing tool registry currently registers compiled handlers. Bridging remote MCP tools requires a deliberate dynamic-adapter design with strict JSON-schema validation, per-integration lifecycle checks, output limits, and cancellation propagation. Do not bypass the registry or call MCP tools directly from the model runtime to accelerate the integration.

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

The add/edit flow must explain that saving a server does not connect it. The Connect action must make the configured process launch explicit. Errors should distinguish invalid configuration, executable not found, process exit, protocol negotiation failure, timeout, and tool discovery failure.

Discovered tool details should be inspectable without granting or executing them. Per-agent permissions belong in the agent/tool permission surface and must remain independently controlled.

## Implementation sequence

### Phase 7.1 — MCP connection and discovery

1. Add versioned local configuration storage for MCP server definitions.
2. Add a Wails service for list/save/enable/disable/remove/connect/disconnect/refresh operations.
3. Use the official Go MCP SDK for stdio process transport and protocol negotiation.
4. Capture actual process/session status and bounded diagnostics.
5. Discover and display tools, resources, and prompts as metadata only; the first UI may expose tool metadata first and defer resource/prompt browsing.
6. Add tests for configuration validation, persistence, process startup failure, negotiation failure, process exit, timeout, cancellation, and shutdown.
7. Do not invoke discovered tools in this phase.

### Phase 7.2 — MCP tool authorization bridge

1. Define stable namespaced IDs for discovered remote tools.
2. Add strict schema validation at the remote invocation boundary.
3. Register remote adapters through the existing tool authorization service.
4. Preserve per-agent deny-by-default grants, external-data policy, budget reservations, approval tokens, audit records, timeouts, and cancellation.
5. Ensure disconnect, server removal, tool-list changes, and permission revocation prevent stale calls.
6. Test adversarial schemas, malformed arguments/results, oversized output, disconnect races, and policy changes during approval.

### Phase 7.3 — MCP resources and prompts

Add read-only resource and prompt discovery with explicit user selection, bounded reads, source attribution, and untrusted-content handling. Do not automatically inject server resources or prompts into Chat, Agents, or Swarm.

### Phase 7.4 — CLI agent discovery

Add on-demand or startup-safe detection for a small, explicit list of supported CLI executables. Detection must not execute user tasks or silently authenticate. Each CLI requires its own adapter and permission model before execution can be enabled.

### Phase 7.5 — External application connectors

Add application-specific connectors only when there is a concrete supported workflow and a tested capability contract. Do not ship generic claims of desktop control.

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
- Discovered tool metadata is visible but cannot be invoked in this phase.
- Disconnect and application shutdown close sessions and terminate managed processes within bounded time.
- No Project, Vault, skill, or agent permission is inherited.
- Windows CI covers configuration, lifecycle, cancellation, and discovery tests.
