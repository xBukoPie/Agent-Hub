# Chat and Workspace Media Attachments Implementation Plan

> **For agentic workers:** Implement task-by-task with test-first changes. Every task ends with focused tests and a commit directly to `main`.

**Goal:** Let users attach original audio and video files to chats and workspace assets, and send them only through providers and models that explicitly support both the media modality and the original file format.

**Architecture:** Use a shared local-first media asset store for original bytes and metadata. Conversation messages and workspace records reference stored assets rather than embedding large base64 payloads in SQLite. Model routing checks model capability declarations and provider-adapter transport support independently; unsupported combinations fail closed. No transcoding, microphone recording, or silent format conversion.

**Tech Stack:** Go, SQLite, Wails 3, Svelte 5, TypeScript, existing provider-neutral model gateway and router.

**Spec:** User-approved media plan in the Agent Hub conversation (2026-12-02): preserve original files; support audio and video attachments; select only providers that support the uploaded formats.

## Global Constraints

- Commit directly to `main`; do not create branches.
- Preserve original bytes and filenames; do not convert or re-encode media.
- Keep original media in local application storage; send externally only when a user submits a request requiring it and existing consent/policy permits it.
- Do not infer media-format support from a generic audio/video modality declaration.
- A route is eligible only when both the model capability and provider transport support the exact MIME type/container.
- Unknown capability or transport support is not treated as supported.
- Do not add heavyweight media-processing dependencies.
- Existing image attachment behavior and legacy conversation databases must continue working.
- User runs the project tests locally; do not claim tests were run unless actually executed.

## Review Focus

- A model declares audio input but the adapter cannot transmit the uploaded container: reject before generation.
- A video-capable model is connected through an adapter without a video transport: reject before generation.
- Legacy conversations lack media metadata columns: migrate without losing existing messages or image attachments.
- A media file is renamed or has a misleading extension: validate MIME/container from file bytes where feasible and never trust the extension alone.
- Large or malformed files are selected: enforce per-file and aggregate limits before persistence or provider submission.

---

### Task 1: Shared local media asset store

**Files:**
- Create: `internal/mediaasset/store.go`
- Create: `internal/mediaasset/store_test.go`
- Modify: `main.go` (construct and inject the store)
- Modify: `internal/conversationstore/store.go` (persist asset references)
- Modify: `internal/conversationstore/store_test.go`

**Interfaces:**
- Define `mediaasset.Asset` with stable ID, original name, MIME type, byte size, SHA-256, media kind, and creation time.
- Define a store API to import bytes, read by asset ID, and delete by asset ID.
- Store original bytes under the app data directory with restrictive permissions and atomic writes. Never accept a caller-supplied filesystem path as an asset ID.
- Persist asset metadata/references in SQLite; keep large binary data out of message rows.
- Preserve existing image attachment schema and data during migration.

- [ ] Write tests for exact-byte round trips, metadata, duplicate names, invalid IDs, size limits, and path traversal attempts.
- [ ] Run focused tests and verify the expected failures.
- [ ] Implement the smallest store and persistence changes.
- [ ] Run `go test ./internal/mediaasset ./internal/conversationstore`.
- [ ] Commit as `Add local media asset storage`.

### Task 2: Audio attachment transport and routing

**Files:**
- Modify: `internal/modelgateway/types.go`
- Modify: `internal/modelrouter/analyzer.go`
- Modify: `internal/modelrouter/analyzer_test.go`
- Modify: `internal/modelrouter/router.go`
- Modify: `internal/chatservice/service.go`
- Modify: `internal/chatservice/service_test.go`
- Modify: `internal/providers/openaicompat/provider.go`
- Modify: `internal/providers/openaicompat/provider_test.go`
- Modify: `internal/providers/cloudflareworkersai/provider.go`
- Modify: `internal/providers/cloudflareworkersai/provider_test.go`

**Interfaces:**
- Add provider-neutral audio attachment metadata and byte access without changing existing image attachment callers.
- Analyze audio-bearing history as requiring `OperationAudioUnderstanding` input.
- Keep format support adapter-specific. The initial OpenAI-compatible chat-completions transport may send only formats explicitly supported by its documented wire format; unsupported formats must be rejected, not converted.
- Validate media kind, MIME type, file signature/container where feasible, file count, per-file size, and aggregate size on the backend.
- Cloudflare's current text-only adapter must explicitly reject audio attachments.

- [ ] Add tests for analyzer requirements, router exclusion of unsupported candidates, direct-model fail-closed validation, audio wire encoding, unsupported MIME rejection, and Cloudflare rejection.
- [ ] Verify the tests fail for the missing behavior.
- [ ] Implement audio routing and transport.
- [ ] Run `go test ./internal/modelgateway ./internal/modelrouter ./internal/chatservice ./internal/providers/openaicompat ./internal/providers/cloudflareworkersai`.
- [ ] Commit as `Add capability-aware audio attachments`.

### Task 3: Audio attachment UI and conversation playback

**Files:**
- Modify: `frontend/src/lib/backend.ts`
- Modify: `frontend/src/App.svelte`
- Modify: `frontend/src/app.css`

**Interfaces:**
- Extend the composer to select and preview audio files without changing their bytes.
- Render saved audio attachments with native playback controls and original filenames.
- Support only formats accepted by at least one configured provider adapter; explain why a selected model cannot accept a chosen format.
- Auto routing must filter by both audio capability and transport format.
- Keep approval bound to the exact provider/model as current image attachments do.

- [ ] Add UI-level validation and helper tests where the existing frontend test setup permits.
- [ ] Implement audio selection, removal, playback, and send flow.
- [ ] Run `cd frontend && npm run check && npm run build`.
- [ ] Commit as `Add audio attachments to chat`.

### Task 4: Video transport and routing

**Files:**
- Modify: `internal/modelgateway/types.go`
- Modify: `internal/modelrouter/analyzer.go`
- Modify: `internal/modelrouter/analyzer_test.go`
- Modify: `internal/modelrouter/router.go`
- Modify: `internal/chatservice/service.go`
- Modify: `internal/chatservice/service_test.go`
- Create or modify: provider-specific video transport adapter files and tests, only for a provider whose documented request format is verified.

**Interfaces:**
- Add video attachment references and require `OperationVideoUnderstanding` input.
- Do not assume a generic OpenAI-compatible chat-completions endpoint supports video just because model metadata declares video input.
- Implement video transmission only for adapters with a documented native transport and explicit supported-container rules. Until then, video remains locally stored and is clearly marked as not sendable through that adapter.
- Never extract frames or transcode audio/video in this milestone.

- [ ] Add tests for video capability filtering, adapter transport rejection, supported container mapping, and exact-byte preservation.
- [ ] Verify expected failures before implementation.
- [ ] Implement only verified native transports.
- [ ] Run affected Go tests.
- [ ] Commit as `Add native video attachment transport`.

### Task 5: Video attachment UI and workspace asset references

**Files:**
- Modify: `frontend/src/lib/backend.ts`
- Modify: `frontend/src/App.svelte`
- Modify: `frontend/src/app.css`
- Modify: workspace/project services and tests once their current persistence contracts are inspected.

**Interfaces:**
- Add video selection, removal, metadata preview, and playback using the original file.
- Make media assets reusable from chat and workspace records without duplicating the binary file.
- Clearly distinguish local preview/storage from provider-send capability.
- Preserve the existing local-first/no-cloud-sync behavior.

- [ ] Add tests for asset references, removal behavior, and workspace reuse.
- [ ] Implement video UI and workspace references.
- [ ] Run `go test ./...`, `cd frontend && npm run check && npm run build`.
- [ ] Commit as `Add video and workspace media attachments`.

### Task 6: Documentation and final review

**Files:**
- Modify: `README.md`
- Modify: `docs/multimodal-orchestration-architecture.md`
- Modify: `docs/model-gateway.md`
- Modify: `docs/model-routing.md`

- [ ] Document supported media formats per adapter, size limits, local storage behavior, provider submission/consent, and known transport gaps.
- [ ] Review migration safety, data handling, and fail-closed routing.
- [ ] Run the full Go and frontend checks.
- [ ] Commit as `Document audio and video attachment support`.
