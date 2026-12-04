# Model routing preferences

Agent Hub exposes four provider-independent ranking preferences: reliability,
intelligence, speed, and balance. The global default is persisted in the
versioned application settings file and defaults to balance. A conversation
may store an override; an empty override means inherit the global default.

## Routing stages

1. Analyze the request structure and derive conservative context and tool-use
   requirements. Do not guess image/audio requirements or task difficulty from
   natural-language keywords.
2. Filter candidates by provider enablement, known capability metadata,
   known context-window limits, availability, pricing permission, and execution
   policy. Unknown context limits are not treated as proof of incompatibility.
3. Rank only eligible candidates using the selected preference.
4. Execute through the normal provider service, preserving consent, budget,
   and usage checks.
5. For eligible known-free models, exhaust the ranked candidate list on
   retryable failures, provided no response text has streamed. Stop on user
   cancellation, approval/policy/budget decisions, request deadlines, or
   non-retryable failures.

Provider identity is not a ranking preference. Any connected provider can
supply a candidate.

## Evidence rules

- Reliability comes from outcomes of user-requested generations, not
  background health inference.
- Speed comes from observed latency of user-requested generations.
- Intelligence requires trusted benchmark/model metadata.
- Missing evidence remains unknown; it must not be fabricated or treated as a
  high score.
- Balance averages only valid, available evidence dimensions.
- Unknown pricing is not free. Paid or unknown-priced candidates require the
  corresponding explicit policy permission.

The pure ranking package is intentionally separate from provider adapters.
Adapters report capabilities and metadata; they do not implement ranking.
The request analyzer estimates text-token demand using a conservative
bytes-per-token heuristic plus per-message overhead and a fixed allowance for
each image attachment; it is not a provider tokenizer. It marks tool calling
as required only when tool definitions or tool-call history are present, and
image input as required whenever conversation history contains image
attachments. Model capability metadata that is not supplied by a provider
remains unknown; the router does not fabricate support for tool calling or
multimodal input.

## Current automatic-chat integration

The chat composer now offers an explicit Auto provider option. When selected,
the backend discovers models from enabled providers during the user's send
action, excludes providers disallowed by execution policy, filters known
context-window mismatches and required capabilities, then ranks compatible
models using the conversation override or global preference. Image-bearing
conversations require an explicit provider-declared or runtime-verified
image-understanding input capability.

Reliability and speed use locally observed completed chat outcomes. Intelligence
remains unknown until trusted benchmark metadata is integrated. Providers that
do not expose pricing metadata are treated as unknown-priced, not free; the
automatic path asks for approval before using them. When trusted metadata marks
a model as free, the usage estimate records zero model cost. Provider data
handling and the configured execution policy can still require approval.

Manual provider/model selection remains available. Approval retries are pinned to
the exact provider/model shown to the user, and the candidate is rediscovered
before execution so current capability and pricing metadata are rechecked.
Automatic routing exhausts all ranked, eligible known-free candidates rather than
stopping after a fixed attempt count. Fallback is allowed only for retryable
provider failures (HTTP 408, 425, 429, 5xx, qualifying network timeouts,
incomplete transport responses, and a specifically identified model-plan
restriction) and only when the failed attempt emitted no text. A generic HTTP
403 is not retryable. A Cloudflare model-specific Workers Free plan restriction
marks that model unavailable in the persisted local catalog so subsequent
requests do not repeatedly select it. An explicit model-catalog refresh or a
provider configuration/credential change can clear that observation. Client
errors, cancellation, request deadlines, approval/policy/budget rejections, and
other non-retryable failures stop the sequence. If any partial text has
streamed, fallback stops rather than mixing responses that the UI cannot
retract. Every attempt is independently usage-accounted and rechecks current
provider enablement, execution policy, catalog eligibility, and pricing. Paid
or unknown-priced models are never automatic fallback targets. Approval remains
pinned to the exact provider/model shown in the approval prompt; approving one
candidate does not silently approve another. When all eligible candidates fail,
the user receives an explicit exhaustion message. Successful fallback is
disclosed in the generation result, and the actual selected provider/model is
returned with the saved chat result. Trusted benchmark ingestion remains future
work. Provider model catalogs are persisted locally across application
restarts. Cache entries are scoped to the provider's current configuration and
one-way credential fingerprint; configuration changes, credential rotation,
and explicit refreshes invalidate or replace the cached catalog. Startup loads
valid cached catalogs without contacting providers. First-time discovery and
explicit **Refresh models** actions perform network discovery. A failed explicit refresh reports its error but preserves the last-known catalog
for later use; it never silently reports that stale data was freshly refreshed. The current OpenAI-compatible and
Cloudflare model-list adapters report pricing as unknown, so they require
approval rather than being assumed free.

## Capability metadata ingestion

The OpenAI-compatible adapter reads model-level context/output limits and
explicit tool-calling metadata when the provider includes it in its model
catalog. It recognizes a boolean `capabilities.tool_calling` declaration or
the `supported_parameters` entries `tools` / `tool_choice`. When a
`supported_parameters` list is present without either entry, tool calling is
recorded as explicitly unsupported. When neither metadata form exists, support
remains unknown. The adapter's implementation of the tool-calling endpoint is
not treated as proof that every model supports tools. These claims are marked
provider-API-declared, not runtime-verified. No probe generation is sent.

Automatic agent-tool model preflight is exposed separately from generation.
It ranks only models whose provider model catalog explicitly declares native
tool-calling support. Unknown capability metadata is excluded; the fact that
an adapter implements the tool-calling protocol is not sufficient evidence.
Preflight sends catalog metadata requests only, not inference probes. The
selected candidate is returned for the task runtime to pin for all tool-loop
turns. Paid or unknown-priced candidates require explicit approval for that
exact provider/model before task content is sent.

## Automatic agent-task routing

The Agents task launcher exposes an explicit Auto option. When enabled, the
runtime first resolves the agent's currently granted tools and analyzes the
prepared task context. If tools are available, candidate models must have
explicit provider-declared tool-calling metadata and the provider adapter must
implement the native tool-calling contract. If no tools are granted, the task
uses ordinary text-model routing. The selected provider/model is pinned for
the entire task and any cost-approval retry. The selection is saved in task
history. This preflight uses cached model catalogs and does not send a model
probe; task content is sent only after any required cost approval.

Known model output-token ceilings are also enforced: a model is rejected
when its declared maximum output is below the request's required output
budget. Unknown output limits remain unknown rather than being guessed.
Conflicting tool-capability declarations are resolved conservatively as
unsupported until the metadata is reconciled.


## Runtime capability evidence

Agent Hub now persists runtime evidence for native tool calling separately from
provider-owned model catalogs. A correctly formed function-call response from
an actual user-requested agent task records tool calling as runtime-verified for
that provider/model pair. A provider error is recorded as unsupported only when
it explicitly states that tool calling or the supplied tool parameters are not
supported and uses a relevant client-error status. Generic client errors,
timeouts, rate limits, cancellations, empty text responses, and malformed
tool-call envelopes do not downgrade capability metadata.

Runtime evidence is stored locally in `model-capabilities.json`. It contains
provider/model identifiers, the capability state, and an observation timestamp;
it does not store prompts, tool arguments, or provider responses. Runtime
observations take precedence over older provider declarations for the same
operation and are exposed through the provider service's
`ListCapabilityEvidence` method. `ClearCapabilityEvidence` removes local
runtime observations for one model or a provider; it does not alter the
provider's catalog. Saving or deleting a provider clears its prior runtime
observations. Each observation is also bound to a fingerprint of the provider
configuration and credential, so a changed endpoint or rotated credential will
not reuse old evidence. This verification currently covers native tool calling
only. Other modalities and operations remain unknown until their real
execution paths exist and can produce reliable evidence.


## Reviewing runtime capability evidence

The Models page exposes locally stored runtime capability observations. Each
entry identifies the provider, model, operation, verification result, and last
observation time. The user can clear an individual model's runtime evidence.
Clearing does not alter provider-owned model catalog declarations. The model
catalog shows the effective tool-calling evidence source separately from the
general capability summary. Evidence is created only by actual user-requested
agent tasks; opening or refreshing the Models page does not send inference
requests.


## Multimodal model metadata and filtering

The OpenAI-compatible catalog adapter reads explicit
`architecture.input_modalities` and `architecture.output_modalities` lists.
Image, audio, and video input are recorded as separate operations from image,
speech/audio, and video output. Direction is never inferred from the opposite
direction. A missing modality list remains unknown; it is not interpreted as
unsupported or supported. These declarations are provider-API metadata, not
runtime verification.

The model router can filter candidates by required image/audio/video input and
output operations when those requirements are supplied. A model must have an
explicit declared or runtime-verified capability for the exact operation and
direction. Explicit unsupported or stale evidence rejects that capability.
The chat message contract carries image attachments. The request analyzer
detects image-bearing messages in the full conversation history and requires
image-understanding input during Auto candidate selection, approval
revalidation, and every fallback attempt. Models without explicit declared or
runtime-verified image input support are excluded. If no compatible model is
available, Auto fails closed without sending the image to a text-only model.
Image-aware routing covers image input. Audio attachments are also available: the composer accepts WAV/MP3 only when an enabled OpenAI-compatible adapter and a model with explicit audio-input metadata are available. The adapter independently validates the MIME/container and sends the original bytes. Cloudflare Workers AI rejects audio. Video assets can be imported and previewed locally, but the composer blocks submission because neither current adapter has native video transport. Model-declared video capability metadata does not override this adapter-level limitation.

## Audio and video attachment routing

Audio routing requires both model and adapter support. The chat composer checks for explicit model-declared audio input and an enabled OpenAI-compatible adapter that supports the selected WAV/MP3 MIME type. The backend and adapter repeat format and container validation before provider submission. Audio is not converted to another format. Cloudflare Workers AI is excluded because its current chat adapter rejects audio payloads.

Video currently has no eligible chat route. Video files are stored and previewed locally, but the composer refuses to submit a message while a video is attached. Both current adapters reject video at the transport boundary. A future adapter must implement and test a documented native video request format before video can become sendable; catalog modality declarations alone are insufficient.
