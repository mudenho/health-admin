# EXP-003 quota-preserving document rotation

EXP-003 remains fixed-model within an experiment. This change only modifies provider execution/retry policy.

## Provider transient policy

- A Gemini `503`/timeout marks the current document `DEFERRED_PROVIDER_ERROR`; it is not a failed research sample.
- Each document has at most 3 provider attempts per UTC quota day.
- Pending/unattempted validation documents are always processed before deferred documents.
- When no pending documents remain, one eligible deferred document is promoted for another attempt.
- Provider-wide cooldowns are conservative: 10 minutes after the first transient, 1 hour after the second, and 4 hours
  thereafter until a successful classification resets the circuit.
- `429 RESOURCE_EXHAUSTED` pauses all work until Gemini's retry time.

## New API key/project reset

The Research UI exposes **Reset for new API key** for waiting multimodal experiments. Use it only after changing Gemini
credentials/project. It preserves completed predictions, but for unfinished jobs it clears quota/provider state and old
Gemini Files API URIs because those resources may not be readable under new credentials.

## Research integrity

Do not switch models inside an existing EXP-003 run. If a different Gemini model is required, register a separate
experiment (for example EXP-003B) with one fixed model across all validation documents.
