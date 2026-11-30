# Provider Adapter Architecture

## Why provider-specific adapters are required

Agent Hub must not assume that every model provider exposes the same API shape, authentication method, model catalog, or request semantics. An OpenAI-compatible endpoint is one provider type, not the universal provider contract.

Examples of provider-specific differences that the gateway must be able to represent include:

- Authentication that uses API keys, account-scoped tokens, OAuth, or a local credential helper.
- Required account, project, tenant, workspace, region, or deployment identifiers.
- Provider-specific endpoint construction and URL path parameters.
- Different model discovery APIs, pagination, filtering, and model identifiers.
- Request and response formats that differ from OpenAI Chat Completions.
- Required headers, API versions, request options, and content formats.
- Different availability, quota, rate-limit, and pricing APIs.
- Providers that expose only inference, only a catalog, or different capabilities across models.

Cloudflare Workers AI is a useful example of why a provider cannot be represented by only a display name, base URL, and bearer API key. Its integration may require account-specific configuration and provider-specific API behavior. The exact requirements should be verified against the provider's current official documentation when its adapter is implemented.

## Target architecture

Keep the existing provider-neutral `modelgateway.Provider` interface as the boundary used by routing. Implement provider-specific behavior behind adapters and select adapters through a registry/factory rather than hard-coding one adapter in the provider service.

Conceptually:

```text
Provider Management UI
        |
        v
Provider Configuration Service
        |
        +---- validates provider-specific configuration
        +---- stores non-secret configuration
        +---- stores secrets in the OS credential store
        |
        v
Provider Adapter Factory / Registry
        |
        +---- OpenAI-compatible adapter
        +---- Cloudflare Workers AI adapter
        +---- future native provider adapters
        |
        v
Model Gateway Provider interface
        |
        v
Router / model discovery / generation
```

### Provider definition

A persisted provider definition should identify its adapter kind and hold validated, versioned, non-secret configuration. Configuration should be typed per adapter rather than a bag of arbitrary strings.

A future configuration shape should conceptually include:

- Stable provider ID and display name.
- Adapter kind, such as `openai-compatible` or `cloudflare-workers-ai`.
- Enabled state.
- Adapter-specific non-secret settings, such as account or project identifiers, endpoint options, and region.
- References to credentials stored separately in the operating system credential store.
- A configuration schema version for safe migrations.

Secrets must never be written to `providers.json`, returned to the frontend after storage, or included in logs. The frontend should receive only safe metadata such as whether a required credential is configured.

### Adapter contract

Each adapter owns the provider-specific details:

1. Validate required configuration before saving or connecting.
2. Resolve credentials securely at request time.
3. Build the correct endpoint and headers.
4. Discover models using the provider's own catalog API, including pagination where applicable.
5. Map provider model metadata into the gateway's normalized model representation without inventing unknown capabilities, pricing, or limits.
6. Translate normalized generation requests into the provider's supported request format.
7. Normalize responses and errors while preserving useful provider error codes, retry information, and request IDs.
8. Respect context cancellation, timeouts, response-size limits, and safe logging rules.
9. Declare supported operations and capabilities; do not imply that every provider supports every gateway feature.

The gateway interface may need to evolve as streaming, tool calls, multimodal inputs, embeddings, and other operations are implemented. Avoid adding provider-specific fields to the common request type unless they represent a broadly meaningful capability. Use typed adapter options or explicit extension points for provider-only parameters.

## Configuration and UI implications

The provider form should become adapter-aware:

- Selecting a provider type changes the required fields and validation.
- Credential fields explain what kind of credential is expected and which permissions are required.
- Provider-specific fields are shown only when relevant.
- Connection testing reports which stage failed: configuration validation, credential resolution, endpoint reachability, authentication, or model discovery.
- Model discovery status is independent from generation availability.
- Editing a provider must preserve existing secrets when the user leaves secret fields blank.
- Provider configuration should be exportable only with secrets omitted.

Do not make a single generic URL + API key form the permanent provider configuration model.

## Implementation sequence

1. Introduce a typed provider kind and versioned adapter-specific configuration model.
2. Add an adapter factory/registry and remove the provider service's direct dependency on the OpenAI-compatible implementation.
3. Keep the existing OpenAI-compatible provider working through the new factory; add regression tests before changing behavior.
4. Add provider-specific credential requirements and validation without exposing secrets to the frontend.
5. Implement one native adapter (Cloudflare Workers AI is a candidate) only after checking its current official API documentation and testing model discovery and generation independently.
6. Add adapter contract tests for pagination, authentication failures, rate limits, malformed responses, cancellation, and provider-specific configuration.
7. Expose adapter capabilities in the UI so unsupported operations are clearly unavailable rather than silently approximated.

## Current implementation status

This document describes the target design, not completed functionality. The current provider service still creates the OpenAI-compatible adapter directly, and the provider configuration currently stores a base URL without an adapter-specific configuration schema. Cloudflare Workers AI and other native provider adapters are not implemented yet.
