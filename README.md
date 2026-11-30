# Agent Hub

A Windows-first desktop workspace for working with multiple AI models and agents through a unified environment.

## Current direction

- **Desktop runtime:** Go + Wails 3
- **Frontend:** Svelte + TypeScript + Vite
- **Initial platform:** Windows
- **Architecture:** Modular monolith
- **Development branch policy:** All project-owner development commits are made directly to `main`. No development branches are created. Branches are reserved for external contributors.

## UI-first milestone

The first implementation milestone establishes the application shell and user experience before connecting backend systems.

The initial interface will include:

- Chat workspace
- Projects and Knowledge
- Agent management and Swarm workspace
- Integrations and Models
- Activity and Settings
- Shared navigation, search, dialogs, notifications, and reusable controls

At this stage, interactions are local presentation behavior only. Model requests, agent execution, MCP/CLI connections, cloud synchronization, and backend persistence are intentionally out of scope.

## Architecture principles

- Keep model capabilities, agent capabilities, and execution-environment capabilities distinct.
- Preserve proven behavior when integrating components from AgentAPI.
- Keep local operation viable; cloud features remain optional.
- Make permissions, execution, and resource usage visible and controllable.
- Prefer small, testable modules over distributed services or unnecessary abstractions.
- Verify behavior, not only compilation.

## Development requirements

Wails 3 currently requires Go 1.26 or newer and Node.js/npm for frontend development. Windows builds use WebView2.

See the official [Wails documentation](https://wails.io/) for installation and setup.


## UI foundation status

The first interface shell is now in frontend/. It contains the nine primary workspaces, a collapsible navigation rail, local command search, a chat composer preview, sample project/agent views, a swarm execution diagram, and settings controls.

All content and interactions in this milestone are illustrative and local to the running interface. No model request, agent execution, provider connection, MCP/CLI action, or persistence operation is performed.

### Run the interface preview

Requirements: Node.js 22.12+ and npm.

```powershell
cd frontend
npm install
npm run dev
```

Open the local address printed by Vite (the configured default is http://127.0.0.1:9245).

### Run the Wails desktop shell

Requirements: Go 1.26+, Node.js/npm, and WebView2 on Windows.

```powershell
cd frontend
npm install
npm run build
cd ..
go run .
```

The frontend must be built before the first desktop launch because Wails embeds frontend/dist into the executable.
