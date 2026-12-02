# Model routing preferences

Agent Hub exposes four provider-independent ranking preferences: reliability,
intelligence, speed, and balance. The global default is persisted in the
versioned application settings file and defaults to balance. A conversation
may store an override; an empty override means inherit the global default.

## Routing stages

1. Analyze the request and derive capability/context requirements.
2. Filter candidates by provider enablement, model capabilities, context
   window, availability, pricing permission, and execution policy.
3. Rank only the eligible candidates using the selected preference.
4. Execute the top candidate through the normal provider service, preserving
   consent, budget, and usage checks.
5. Future fallback may consider only remaining candidates that still satisfy
   the original requirements and policy; automatic fallback is not implemented yet.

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

## Current automatic-chat integration

The chat composer now offers an explicit Auto provider option. When selected,
the backend discovers models from enabled providers during the user's send
action, excludes providers disallowed by execution policy, filters known
context-window mismatches, and ranks compatible text models using the
conversation override or global preference.

Reliability and speed use locally observed completed chat outcomes. Intelligence
remains unknown until trusted benchmark metadata is integrated. Providers that
do not expose pricing metadata are treated as unknown-priced, not free; the
automatic path asks for approval before using them. When trusted metadata marks
a model as free, the usage estimate records zero model cost. Provider data
handling and the configured execution policy can still require approval.

Manual provider/model selection remains available. Approval retries are pinned to
the exact provider/model shown to the user, and the candidate is rediscovered
before execution so current capability and pricing metadata are rechecked.
Automatic routing can try up to three known-free candidates in ranked order.
Fallback is allowed only for retryable provider failures (HTTP 408, 425, 429,
5xx, qualifying network timeouts, or incomplete transport responses) and only
when the failed attempt emitted no text. Client errors, cancellation, request
deadlines, approval/policy/budget rejections, and other non-retryable failures
stop the sequence. If any partial text has streamed, fallback stops rather than
mixing responses that the UI cannot retract. Every attempt is independently
usage-accounted and rechecks current provider enablement, execution policy,
catalog eligibility, and pricing. Paid or unknown-priced models are never
automatic fallback targets. Approval remains pinned to the exact provider/model
shown in the approval prompt; approving one candidate does not silently approve
another. Successful fallback is disclosed in the generation result, and the
actual selected provider/model is returned with the saved chat result. Trusted
benchmark ingestion remains future work. Provider model catalogs are cached in
memory for five minutes. Cache
entries are scoped to the provider's current configuration and credential
fingerprint, and invalidated when a provider is saved, enabled or disabled,
deleted, or the service starts. A manual connection test forces a fresh catalog
request; ordinary model listing and Auto routing reuse a fresh cache entry.
Failed refreshes do not fall back to stale catalog data. The current OpenAI-compatible and
Cloudflare model-list adapters report pricing as unknown, so they require
approval rather than being assumed free.
