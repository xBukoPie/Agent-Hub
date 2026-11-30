# Backend Foundation

## Purpose

This milestone turns the UI-only prototype into a desktop application with a real Go service layer. It deliberately does not add agent execution, MCP/CLI execution, or cloud synchronization.

## Runtime architecture

```text
Svelte 5 interface
    |
    | Wails v3 service bindings (Call.ByName)
    v
internal/appservice
    |                         |
    v                         v
internal/config          internal/logging          internal/credentialservice
settings.json             agent-hub.log            |
                                                   v
                                             internal/credentials
                                             Windows Credential Manager
    |                         |
User config directory     User cache directory
```

The application remains a modular monolith. The Wails-facing application service is an adapter: it exposes a small, stable frontend contract and delegates persistence to a separate configuration package. Future domain modules should be registered as their own services rather than added to this service. Provider credential lifecycle operations are exposed by a separate `credentialservice.Service`.

## Current service contract

| Method | Purpose |
|---|---|
| `GetAppInfo()` | Returns application name, version, platform, and architecture. |
| `GetHealth()` | Returns a local service health response and UTC timestamp. |
| `GetAppearance()` | Reads persisted appearance preferences. |
| `UpdateAppearance(appearance)` | Persists appearance preferences. |

Wails v3 exposes registered service methods to the frontend. The frontend bridge uses the Wails runtime's name-based call API so the browser-only Vite preview can remain independent of generated binding files.

## Configuration

The current settings file is stored at:

- Windows: `%AppData%\AgentHub\settings.json`
- Other development platforms: the platform's user configuration directory under `AgentHub/settings.json`

The file is versioned with `schemaVersion`. Writes use a temporary file followed by an atomic rename to reduce the risk of partial configuration files.

Only non-secret preferences are stored here. Provider credentials use Windows Credential Manager through `internal/credentials` and `internal/credentialservice`; they must never be added to this JSON file. See `docs/model-gateway.md` for the credential contract.

Malformed configuration and unsupported future schema versions return explicit errors. The application does not silently overwrite an unreadable settings file.

## Logging

Structured JSON logs are written to:

- Windows: `%LocalAppData%\AgentHub\logs\agent-hub.log`
- Other development platforms: the platform's user cache directory under `AgentHub/logs/agent-hub.log`

The current logger appends to one file. Log rotation, retention, export, and redaction policies remain future work. Do not log provider secrets, authorization headers, or message contents.

## Frontend behavior

- The desktop frontend checks the backend health method during startup.
- If the service responds, appearance preferences are loaded from disk and changes are persisted immediately.
- If the UI is opened with Vite in a regular browser, Wails calls are unavailable. The interface remains usable in preview mode and preference changes remain session-only.
- A failed persistence call is surfaced to the user; the UI does not claim the preference was saved.

## Local verification

From the repository root:

```powershell
go test ./...
cd frontend
npm install
npm run check
npm run build
cd ..
go run .
```

The current bridge calls the Wails runtime by package-qualified service method name, so generated binding files are not required for this service contract.

## Boundaries and next work

This foundation is not a database, agent runtime, or synchronization engine. The Model Gateway and provider-neutral interfaces are documented in `docs/model-gateway.md`. Provider secrets are managed separately through Windows Credential Manager.
