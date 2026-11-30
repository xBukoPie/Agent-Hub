# UI Foundation

## Design read

A Windows-first desktop workspace for technical users who move between models, agents, projects, and execution tools. The visual language is a focused dark workbench: restrained surfaces, clear hierarchy, compact technical labels, and a soft chartreuse action accent. It avoids decorative AI gradients and uses motion only for spatial feedback and state changes.

## Navigation

- Workspace: Chat, Projects, Knowledge
- Execution: Agents, Swarm workspace
- Ecosystem: Integrations, Models
- System: Activity, Settings

Agent Management and Swarm Execution are separate surfaces. Agent profiles represent reusable definitions; swarm nodes represent task-scoped execution roles.

## Visual tokens

| Token | Value | Use |
|---|---|---|
| Background | #0c1011 | Application canvas |
| Surface | #111718 | Sidebar and panels |
| Raised surface | #151d1d | Cards and menus |
| Border | #26302e | Structural separation |
| Primary text | #e8eee8 | Main content |
| Muted text | #8b9891 | Supporting content |
| Accent | #c9f27c | Primary actions and active states |
| Mint / blue / amber | Soft semantic tints | Distinguish categories, not status alone |

Typography uses Windows-native system fonts with Cascadia Code / Consolas for technical labels. No remote font download is required.

## Interaction model

- Sidebar navigation changes the active workspace locally.
- Sidebar collapse/expand is local presentation state.
- Ctrl+K opens workspace search; Escape closes it.
- Ctrl+N starts a fresh local chat preview.
- Chat suggestions populate the composer.
- Sending a draft adds it to a temporary local preview list and explicitly does not call a model.
- File selection only displays a local preview notice; no file is uploaded or parsed.
- Settings toggles affect the current interface session only.

## Deliberate exclusions

No provider API calls, model routing, agent execution, swarm orchestration, MCP or CLI connections, external application control, cloud sync, file indexing, or persistent storage are implemented in this milestone.

## Review checklist

- All nine navigation destinations are reachable.
- Main surfaces have desktop and narrow-window layouts.
- Controls expose keyboard focus states and accessible labels.
- Motion respects the reduced-motion media preference and the local Reduce motion setting.
- Empty/unconfigured states do not imply a real connection or execution.
