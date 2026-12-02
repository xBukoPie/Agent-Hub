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

## Image messages

The Chat composer accepts up to four PNG, JPEG, WebP, or GIF images per message. Each image is limited to 5 MiB and the combined decoded image size is limited to 10 MiB. SVG and other file types are rejected. The frontend previews selected images and displays persisted image attachments in conversation history.

Image attachments are stored in the local SQLite conversation database alongside message metadata. Existing databases are migrated by adding an attachments JSON column; existing text-only messages remain readable. The database file retains the existing restrictive local file permissions.

The chat service validates the data URL and decoded size, then requires an explicit provider-declared or runtime-verified image-understanding input capability for the selected model. The OpenAI-compatible adapter sends images as chat-completions content parts. The Cloudflare Workers AI adapter rejects image attachments rather than silently dropping them.

Image messages can use either a manually selected compatible model or Auto routing. Auto analyzes all image attachments in conversation history and selects only models with explicit provider-declared or runtime-verified image-understanding input support. The same requirement is rechecked for approval retries and fallback candidates. If no compatible model is declared, Auto fails closed without sending the image to a text-only model. Provider capability declarations are not a runtime guarantee that every endpoint accepts a particular image format or size; an endpoint may still reject a request. Image token usage uses a fixed per-image estimate for budget preflight and is reconciled against provider usage when available; actual image tokenization varies by provider and image dimensions.

## Approval behavior

Unknown provider pricing remains unknown and is not treated as free. The existing execution policy can require confirmation for unknown cost and external data. The frontend asks for confirmation when the backend returns `approval_required`; the backend repeats policy checks when the approved request is retried. Hard policy blocks cannot be overridden by the consent flag.

## Usage estimates

The initial chat estimate is approximate: text input tokens are estimated from UTF-8 byte length, a fixed image allowance is added per attached image, and a fixed output allowance is reserved. Text context is capped at 1 MB, image data URLs are capped at 14 MiB, and at most 100 previous messages are loaded into the request. This is not a provider quote or a guarantee of actual token usage. Actual usage is recorded only when returned by the provider. If the provider does not return usage or the request fails, the estimate remains labeled as an estimate.

## Limitations

- Streaming is used when supported by the provider; a non-streaming request is used when streaming is explicitly unsupported.
- Manual model selection and capability-aware Auto routing are supported.
- Automatic fallback is limited to up to three known-free candidates, retryable failures, and failures before any response text streams.
- Image attachments are supported; audio and video attachments are not yet implemented.
- No task planner, agents, tools, MCP, or swarm execution.
- Conversation database is local plaintext; operating-system account permissions are not equivalent to database encryption.
- Provider privacy and retention policies still apply when prompts are sent to cloud providers.
