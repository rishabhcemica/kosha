# ADR 0003 — LLM Provider Strategy

## Status
Accepted (revised)

## Context
The system needs an LLM for two distinct workloads:
- **Parsing** (high-frequency, low-complexity): Telegram messages and bank SMS → structured Transaction/Investment records
- **Reasoning** (low-frequency, high-complexity): spending analysis, forecasting, prescriptive suggestions

The user wants flexibility to switch models without changing code.

## Decision
Use **OpenRouter** as the sole LLM gateway. OpenRouter exposes a unified API for many providers (Anthropic, OpenAI, Google, Mistral, etc.). Two model slots configured via environment variables:

- `KOSHA_PARSER_MODEL` — default `anthropic/claude-haiku-4-5`
- `KOSHA_REASONER_MODEL` — default `anthropic/claude-opus-4-7`

Both can be swapped to any OpenRouter-supported model (e.g. `openai/gpt-4o-mini`, `google/gemini-2.5-pro`) without code changes.

## Alternatives considered
- Direct Anthropic API — locks us to one provider, requires separate keys for fallback
- Self-hosted (Ollama) — slow, requires local GPU, rejected

## Consequences
- One API key (OpenRouter) to manage
- Easy A/B testing of models by changing env var
- OpenRouter adds a small latency overhead and markup, but flexibility outweighs cost for this scale
- Go code uses an `LLMClient` interface that talks to OpenRouter's OpenAI-compatible endpoint
