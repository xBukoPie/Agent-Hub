# Model Gateway Foundation

## Scope

The Model Gateway establishes a provider-neutral Go contract, a concurrency-safe provider registry, model discovery delegation, and explicit request routing. The OpenAI-compatible adapter supports text generation, image input, WAV/MP3 audio input, function tools, and optional streaming. Cloudflare Workers AI currently supports text generation only.

## Package boundary

```text
Application / future chat service
            |
            v
internal/modelgateway.Router
            |
            v
internal/modelgateway.Registry
            |
            v
       Provider interface
            |
            v
 Provider-specific adapter (future)
```

The gateway is an independent domain package. It is not registered directly as a Wails service and does not depend on the frontend or application configuration package. A later application-facing adapter can expose a controlled subset of gateway operations to Svelte.

## Contracts

- `Provider` describes the adapter boundary: provider metadata, model discovery, and generation. The message contract can carry image, audio, and video references, while each adapter independently decides which payloads it can transmit.
- `ProviderDescriptor` identifies a provider independently from any model.
- `ModelRef` always identifies both the provider and provider-scoped model ID.
- `Model` carries capabilities, lifecycle status, legacy availability, pricing status, and limits as separate metadata.
- Lifecycle status is one of `listed`, `ready`, `paid`, `exhausted`, `unavailable`, or `temporary_error`.
- A model returned by a provider's catalog is only `listed`; it is not considered `ready` merely because discovery succeeded.
- Legacy catalog entries without an explicit lifecycle status are mapped conservatively by `Model.EffectiveStatus()`: paid pricing becomes `paid`, explicit unavailability becomes `unavailable`, and other entries remain `listed`.
- Pricing remains a separate axis: `PricingUnknown`, `PricingFree`, and `PricingPaid` are distinct. Unknown pricing is not treated as free.
- The router excludes explicitly `exhausted` and `unavailable` models. Paid status still requires paid approval, and temporary-error/listed models remain candidates for later user requests.
- `Router` routes explicitly to the provider selected by `ModelRef`; it does not silently choose a different provider or model.

## Current behavior

- Providers are registered once by unique, non-empty ID.
- Registry reads are safe for concurrent use.
- Provider listings are returned in stable ID order.
- Model discovery verifies that each returned model belongs to the provider that supplied it.
- Generation requests are validated before reaching a provider.
- Provider errors are wrapped while preserving their original cause for `errors.Is` / `errors.As`.
- A response with no model reference is normalized to the requested model. A response naming a different model is rejected.

## OpenAI-compatible HTTP adapter

The first concrete adapter is implemented in `internal/providers/openaicompat`. It implements the gateway's `Provider` interface and uses only the Go standard library.

### Configuration

The adapter accepts:
- A provider ID and display name.
- An absolute HTTP or HTTPS base URL. A common base URL includes the API prefix, for example `https://api.example.com/v1`.
- An optional `APIKeySource`, which retrieves a credential at request time.
- An optional custom `http.Client` for tests or application-controlled transport settings.

The base URL cannot contain embedded credentials, query parameters, or a fragment. Plain HTTP is restricted to localhost and loopback IP addresses so provider API keys are not sent to remote endpoints without TLS. If an API key source returns an empty key, the request is sent without an Authorization header; this supports local endpoints that do not require authentication.

The adapter does not persist credentials. The application provides an implementation backed by Windows Credential Manager. Never place keys in the ordinary settings JSON or log them.

### Supported endpoints and payloads

- `GET {baseURL}/models`: maps the returned `data[].id` values to provider-scoped models.
- `POST {baseURL}/chat/completions`: maps text messages, optional temperature, and optional max output tokens to a chat completion request. It also supports image content parts, WAV/MP3 `input_audio` parts, function-tool calls, and optional SSE streaming.

Model capability, availability, and pricing fields remain unknown unless a separate trusted source supplies them. The model list endpoint alone is not treated as proof that a model is currently usable, free, or supports a particular modality.

The adapter maps the first returned choice's text content, tool calls, and prompt/completion token counts. Streaming uses the optional SSE path when the endpoint returns an event stream; completed JSON responses are handled without issuing a duplicate inference request. Image content is passed as image URL data parts. Audio is sent as the provider-compatible `input_audio` data/format structure for WAV and MP3 only.

### Errors and cancellation

Non-2xx responses return a typed `*HTTPError` containing the status code, provider message, error type/code, and Retry-After header when supplied. Callers can inspect it with `errors.As`. Request contexts are passed to the HTTP client, so cancellation and deadlines propagate to in-flight requests.

Response bodies are size-limited. Credentials are sent only in the Authorization header and are not included in adapter-generated error messages.

### Verification

```powershell
go test ./internal/modelgateway ./internal/providers/openaicompat
go test ./...
```

The adapter tests use `httptest`; they do not contact external services or require paid API credentials.

## Provider credential management

Provider API keys are stored separately from application settings.

### Architecture

- `internal/credentials.Store` defines Set, Get, and Delete operations keyed by provider ID.
- Windows builds use Windows Credential Manager generic credentials through `github.com/danieljoos/wincred`.
- Non-Windows development builds expose an explicit unsupported implementation; they do not silently fall back to plaintext files.
- Credential targets are application-scoped and deterministic: `AgentHub/provider/{providerID}/api-key`.
- Provider IDs are validated before becoming part of a credential target.
- The Windows Credential Manager credential blob limit is enforced at 2,560 bytes.
- `credentials.KeySource` adapts a stored provider key to the adapter's request-time `APIKey(ctx)` interface.

### Wails service boundary

`internal/credentialservice.Service` exposes three frontend operations:

- `SaveProviderCredential(providerID, secret)`
- `HasProviderCredential(providerID)`
- `DeleteProviderCredential(providerID)`

The frontend can submit a secret and request its deletion, but there is no method that returns a stored secret to JavaScript. The service logs provider IDs and operation outcomes only; it must never log credential values or authorization headers.

The frontend bridge wrappers are in `frontend/src/lib/backend.ts`. They are infrastructure for the future provider settings UI; no credential-entry UI is enabled in this increment.

### Security boundaries

- The normal `settings.json` remains non-secret.
- The adapter retrieves credentials through an injected source only when making a request.
- Credential values necessarily exist briefly in application memory during save and request operations; this design does not claim to eliminate that exposure.
- Windows Credential Manager protects stored credentials using the current Windows user's credential context. It is not protection against malware or code already running as that user.
- Credential Manager generic credential blobs are limited in size; this implementation rejects values above 2,560 bytes.
- No plaintext-file fallback is provided on unsupported platforms.

## Provider management

The first provider-management service is exposed by `internal/providerservice` and registered with Wails.

### Persisted provider definitions

Provider metadata is stored separately from appearance preferences in:

- Windows: `%AppData%\\AgentHub\\providers.json`
- Other development platforms: the user configuration directory under `AgentHub/providers.json`

The versioned provider document stores only provider ID, display name, API base URL, and enabled state. API keys are not written to this file. The provider store validates IDs, names, duplicate IDs, and schema versions, and uses a temporary file plus rename for writes.

### Supported management operations

The Wails service currently exposes:

- `ListProviders()`
- `SaveProvider(input)`
- `SetProviderEnabled(providerID, enabled)`
- `DeleteProvider(providerID)`
- `TestProviderConnection(providerID)`
- `ListProviderModels(providerID)`

The first adapter kind is `openai-compatible`. A connection test calls the provider's model-list endpoint; it is not a generation test and does not prove that every listed model can generate responses. HTTP 401/403 errors are surfaced as an authentication-required status. Model pricing and capabilities remain unknown unless another trusted source supplies them.

Removing a provider also requests deletion of its associated stored credential. The frontend receives only a boolean credential-presence indicator, never the stored key.

### Current limitations

- The configured provider adapters expose OpenAI-compatible and Cloudflare Workers AI APIs; arbitrary provider-specific protocols and authentication flows are not covered by the current adapters.
- Provider connection-test results and explicit model-generation test results are session-local. They are not repeated automatically at startup, and the application does not continuously probe providers or models in the background. A specifically identified model-plan restriction returned during a user-requested automatic generation is persisted as an unavailable catalog observation; an explicit catalog refresh or provider configuration/credential change can clear it.
- Provider catalogs do not reliably expose pricing, quotas, or every capability. Missing metadata remains unknown, and unknown pricing requires approval.
- Cloudflare Workers AI currently supports text chat only. It rejects image, audio, and video attachments.
- The OpenAI-compatible adapter supports image input and WAV/MP3 audio input, but not native video transport. Video remains local-only and cannot be submitted from Chat.
- The workspace media library is local and workspace-wide; project-specific media ownership is not implemented.

## Deliberate non-goals

The current implementation does not provide:
- A universal provider protocol or automatic compatibility shim for arbitrary APIs.
- Provider-specific OAuth/device-login flows beyond the credentials supported by the current adapters.
- Continuous background inference probes, quota polling, or guaranteed preflight cost estimates.
- Native video transport, frame extraction, transcoding, or AI video analysis.
- Project-specific media asset ownership or cloud media synchronization.

Credentials must not be placed in ordinary settings JSON or logged.

## Verification

From the repository root:

```powershell
go test ./internal/modelgateway
go test ./...
```

The package tests cover provider registration, duplicate rejection, deterministic listing, provider-scoped model discovery, request validation, and selected-provider routing.


## Provider and model availability intelligence

Provider connection checks and model generation tests are separate signals:

- A provider connection check calls its model-list endpoint. It confirms that the configured endpoint can currently return a catalog; it does not prove that a listed model can generate.
- A model availability test is an explicit, user-triggered, small generation request. It can consume provider quota or incur charges. The UI asks for confirmation before sending it.
- A successful generation marks that model available at the time of the test. An explicit model-not-found response marks it unavailable. Authentication failures, rate limits, timeouts, and other errors do not incorrectly mark the model unavailable.
- Model test results are session-local and are not a guarantee of future availability.

The catalog supports model-name/ID search and availability/pricing filters. Capability metadata is marked known only when a provider or trusted metadata source explicitly supplies it. The generic OpenAI-compatible models endpoint does not reliably provide pricing, capability, context-window, or quota information, so those values remain unknown rather than being inferred. Quota monitoring requires provider-specific APIs and is not implemented by this increment.


### Automatic discovery and batch testing

When the provider list loads, Agent Hub restores valid persisted catalogs for enabled providers. A valid cached catalog is used across application restarts without contacting the provider. First-time discovery, a provider configuration/credential change, or an explicit **Refresh models** action performs network discovery. Refreshes run sequentially to avoid unnecessary request bursts. Each provider's model list is shown in its own collapsible section, with a per-provider count and a manual refresh option. The catalog overview reports the total discovered model count across configured providers.

The **Test all discovered models** action runs a sequential availability test across discovered models belonging to enabled providers. A single confirmation explains that each test sends a generation request and may consume quota or incur charges. Progress is displayed, and the user can stop the batch after the current request finishes. Disabled providers are excluded from batch tests.


## Provider-specific adapter direction

The OpenAI-compatible adapter is only the first adapter, not the assumed shape for every provider. Native integrations may require provider-specific authentication, account or project identifiers, endpoint construction, headers, catalog APIs, pagination, and request/response mapping. See [Provider Adapter Architecture](provider-adapter-architecture.md) for the target design and implementation sequence. This is an architectural plan; native Cloudflare Workers AI support has not been implemented.


### Batch provider connection testing

The Models workspace provides a **Test all providers** action. It checks every configured provider sequentially using the existing provider connection test, which requests that provider's model catalog. The action does not send model-generation requests and is separate from **Test all discovered models**. Disabled providers are included in the results as disabled without making a network request. Progress is shown while the batch runs, and the user can stop it after the current provider check finishes. Individual provider checks and model batch testing are prevented from overlapping with the provider batch.

## Media attachment behavior

The gateway message contract carries image, audio, and video attachments, but capability metadata and adapter transport support are separate requirements. A provider/model must explicitly declare the relevant input capability, and the adapter must support the exact media format. Unknown metadata is not treated as support.

### Audio

The OpenAI-compatible adapter accepts `audio/wav`, `audio/wave`, `audio/x-wav`, and `audio/mpeg` (WAV and MP3). It validates the WAV RIFF/WAVE or MP3 frame signature and sends the original bytes; it does not transcode. Each audio file and the combined audio payload are limited to 25 MiB per message. The chat composer requires explicit model-declared audio input and an enabled OpenAI-compatible adapter. Cloudflare Workers AI rejects audio attachments.

### Video

The media store and chat contract can preserve video assets, but neither current provider adapter implements native video transport. OpenAI-compatible and Cloudflare Workers AI adapters reject video attachments before sending a provider request. A model catalog's declared video-input modality is not evidence that the adapter can transmit video. The chat composer therefore blocks submission while a video attachment is selected. No video frames are extracted and no media is transcoded.

### Local media storage

The media asset store writes original bytes and JSON metadata to the user's local application data area. Asset IDs are generated internally; files are written atomically with restrictive permissions, and metadata records include original filename, MIME type, kind, size, SHA-256, and creation time. Conversation history stores asset references rather than media bytes in SQLite. The workspace library is currently workspace-wide, not project-scoped. Removing a draft reference does not remove the underlying asset; explicit library deletion does.
