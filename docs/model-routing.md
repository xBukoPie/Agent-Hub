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
5. If a request fails, fallback may only consider remaining candidates that
   still satisfy the original requirements and policy.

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
