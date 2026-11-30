# Model Gateway Foundation

## Scope

The Model Gateway establishes a provider-neutral Go contract, a concurrency-safe provider registry, model discovery delegation, and explicit request routing. A first OpenAI-compatible HTTP adapter is implemented; it supports non-streaming text requests.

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

- `Provider` describes the adapter boundary: provider metadata, model discovery, and text generation.
- `ProviderDescriptor` identifies a provider independently from any model.
- `ModelRef` always identifies both the provider and provider-scoped model ID.
- `Model` carries capabilities, availability, pricing status, and limits as separate metadata.
- `PricingUnknown`, `PricingFree`, and `PricingPaid` are distinct states. Unknown pricing is not treated as free.
- `AvailabilityUnknown`, `AvailabilityAvailable`, and `AvailabilityUnavailable` are distinct states.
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
- `POST {baseURL}/chat/completions`: maps text messages, optional temperature, and optional max output tokens to a chat completion request.

Model capability, availability, and pricing fields remain unknown unless a separate trusted source supplies them. The model list endpoint alone is not treated as proof that a model is currently usable, free, or supports a particular modality.

The adapter maps the first returned choice's text content and prompt/completion token counts. Streaming, tool calls, multimodal message content, and provider-specific request extensions are not supported in this increment.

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

- Only OpenAI-compatible `/models` and `/chat/completions` endpoints are supported.
- The Models workspace supports adding, editing, enabling, disabling, removing, testing, and discovering models for configured providers.
- Model discovery runs automatically when the provider list loads or is refreshed, and can also be refreshed per provider. The application does not continuously poll providers.
- Provider connection status is session-local and must be tested again after restarting the application.
- The provider form can save a credential when adding or editing. Leaving the key field blank preserves an existing key.
- The adapter remains text-only and non-streaming. Model selection in Chat is not yet connected to this catalog.

## Deliberate non-goals

This increment does not implement:
- Provider-specific HTTP clients or API compatibility shims.
- Provider-specific authentication flows beyond bearer API keys.
- Credential-entry UI in the Models workspace.
- Provider connection tests, availability probes, quotas, or pricing discovery.
- Streaming, tool calls, image/audio payloads, retries, automatic fallback, or load balancing.
- Wails service registration for model discovery/generation or changes to the Models UI. The separate credential lifecycle service is registered.

Those features should be introduced behind these contracts when a concrete provider adapter is selected. Credentials must not be placed in the ordinary settings JSON or logged.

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

When the provider list loads or is refreshed, Agent Hub automatically discovers models for every enabled provider. Discovery runs sequentially to avoid unnecessary request bursts. Each provider's discovered model list is shown in its own collapsible section, with a per-provider count and a manual refresh option. The catalog overview reports the total discovered model count across configured providers.

The **Test all discovered models** action runs a sequential availability test across discovered models belonging to enabled providers. A single confirmation explains that each test sends a generation request and may consume quota or incur charges. Progress is displayed, and the user can stop the batch after the current request finishes. Disabled providers are excluded from batch tests.


## Provider-specific adapter direction

The OpenAI-compatible adapter is only the first adapter, not the assumed shape for every provider. Native integrations may require provider-specific authentication, account or project identifiers, endpoint construction, headers, catalog APIs, pagination, and request/response mapping. See [Provider Adapter Architecture](provider-adapter-architecture.md) for the target design and implementation sequence. This is an architectural plan; native Cloudflare Workers AI support has not been implemented.


### Batch provider connection testing

The Models workspace provides a **Test all providers** action. It checks every configured provider sequentially using the existing provider connection test, which requests that provider's model catalog. The action does not send model-generation requests and is separate from **Test all discovered models**. Disabled providers are included in the results as disabled without making a network request. Progress is shown while the batch runs, and the user can stop it after the current provider check finishes. Individual provider checks and model batch testing are prevented from overlapping with the provider batch.
