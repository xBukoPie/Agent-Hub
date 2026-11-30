# Model Gateway Foundation

## Scope

The first Model Gateway increment establishes a provider-neutral Go contract, a concurrency-safe provider registry, model discovery delegation, and explicit request routing. It intentionally does not connect to external provider APIs yet.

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

## Deliberate non-goals

This increment does not implement:
- Provider-specific HTTP clients or API compatibility shims.
- API key entry, secure credential storage, or authentication flows.
- Provider connection tests, availability probes, quotas, or pricing discovery.
- Streaming, tool calls, image/audio payloads, retries, automatic fallback, or load balancing.
- Wails service registration or changes to the Models UI.

Those features should be introduced behind these contracts when a concrete provider adapter is selected. Credentials must not be placed in the ordinary settings JSON or logged.

## Verification

From the repository root:

```powershell
go test ./internal/modelgateway
go test ./...
```

The package tests cover provider registration, duplicate rejection, deterministic listing, provider-scoped model discovery, request validation, and selected-provider routing.
