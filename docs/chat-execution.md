# Local Conversation and Guarded Chat Execution

## Scope

This milestone connects the Chat workspace to the existing text-generation gateway and adds local conversation persistence. It deliberately does not implement streaming, automatic model routing, tool execution, multimodal attachments, or agent/swarm planning.

## Local persistence

Conversation data is stored in SQLite at:

- Windows: `%AppData%\AgentHub\conversations.db`

The database is local to the current Windows user profile. The application creates its parent directory with restrictive permissions and applies owner-only file permissions where supported. SQLite uses write-ahead logging and full synchronous durability. Conversations and messages are stored as text; this milestone does not encrypt the database.

The store supports listing, restoring, and deleting conversations. Completed user/assistant exchanges are committed in a single transaction. Failed provider calls are not saved as completed exchanges. Attachments are not persisted in this milestone.

## Execution flow

1. The frontend chooses one configured provider and discovered model.
2. The Go chat service loads prior messages from the local conversation store.
3. The provider service checks provider enablement, execution policy, approval gates, and usage ceilings.
4. A blocked or unapproved request is stopped before inference.
5. Once permitted, an estimated usage record is written before the provider call.
6. The selected provider adapter performs one non-streaming text-generation request.
7. Provider-reported token usage supersedes the estimate when returned.
8. The completed exchange is saved locally and returned to the frontend.

Provider calls use the configured adapter and credential store. Credentials are not returned to the frontend. Chat prompts are sent only to the selected provider; Agent Hub does not synchronize conversation history to an Agent Hub cloud service.

## Image message transport foundation

The provider-neutral message contract now has an optional image attachment list. The OpenAI-compatible adapter encodes attached images using the chat-completions content-parts format with data URLs; ordinary text-only messages retain the existing string content format. The Cloudflare Workers AI adapter explicitly rejects image attachments rather than silently dropping them.

This is a backend transport foundation only. The Chat composer does not yet select, validate, preview, persist, or submit image attachments, and automatic routing does not yet select image-capable models. Those pieces must be completed before image input is available in the application UI. Provider capability declarations are metadata, not a runtime guarantee that every endpoint accepts a particular image format or size.

## Approval behavior

Unknown provider pricing remains unknown and is not treated as free. The existing execution policy can require confirmation for unknown cost and external data. The frontend asks for confirmation when the backend returns `approval_required`; the backend repeats policy checks when the approved request is retried. Hard policy blocks cannot be overridden by the consent flag.

## Usage estimates

The initial text-chat estimate is intentionally conservative and approximate: input tokens are estimated from UTF-8 byte length and a fixed output allowance is reserved. Combined conversation content is capped at 1 MB per request, and at most 100 previous messages are loaded into the request. It is not a provider quote or a guarantee of actual token usage. Actual usage is recorded only when returned by the provider. If the provider does not return usage or the request fails, the estimate remains labeled as an estimate.

## Limitations

- Non-streaming generation only.
- Explicit provider/model selection only.
- No automatic model fallback.
- No attachments or multimodal message content.
- No task planner, agents, tools, MCP, or swarm execution.
- Conversation database is local plaintext; operating-system account permissions are not equivalent to database encryption.
- Provider privacy and retention policies still apply when prompts are sent to cloud providers.
