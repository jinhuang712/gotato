# 068. Gemini is a fourth wire API

Decided: 2026-12-11

## The problem
Google Gemini's REST protocol (`streamGenerateContent?alt=sse`) differs from OpenAI Chat Completions: it puts the model in the URL path, authenticates with `x-goog-api-key`, carries `systemInstruction`, `tools[].functionDeclarations`, `contents` with `functionCall` and multimodal `functionResponse` parts, `thought` and `thoughtSignature` fields, `generationConfig.thinkingConfig`, and sometimes returns errors in a JSON array (`[{"error":...}]`). Routing Gemini only through Chat Completions left `@ai-sdk/google` out of the built-in catalog, lost native thinking controls and multimodal tool responses, and pushed Gemini quirks into the OpenAI chat adapter.

## The choice
- Implement `wire.Gemini` in `models/wire` as the fourth shipped `wire.API`, and `catalog.WireGemini` (`"google-gemini"`) in `models/catalog`, following [001](001-one-implementation-per-wire-api.md) (one implementation per wire API, no vendor SDK).
- Keep `models/wire` free of provider addresses (`Connection.Endpoint` holds the full `:streamGenerateContent?alt=sse` URL); `models/catalog` maps `@ai-sdk/google` to `https://generativelanguage.googleapis.com/v1beta/models`, and `models/provider` builds the full model endpoint from it.
- Carry Gemini `thought` and `thoughtSignature` parts in Gemini-tagged `ContentPart.Signature` artifacts, keep `ToolCall.Signature` in the `{"google":{"thought_signature":...}}` JSON object form shared with `ChatCompletions`, and parse `[{"error":...}]` error bodies and Gemini overflow wording in `models/wire`.

## Not chosen
- Leaving Gemini on `ChatCompletions` alone: keeps `@ai-sdk/google` out of the built-in catalog and omits native `thinkingConfig`, multimodal `functionResponse`, and REST `thought` handling.
- Importing a Google GenAI SDK: brings vendor SDK dependencies into every program that imports `models` ([001](001-one-implementation-per-wire-api.md), [063](063-the-tree-is-cut-by-units-and-the-model-layer-stands-alone.md)).

## Consequences
Google's models ship in `models/catalog/snapshot.json.gz` and connect with `GEMINI_API_KEY` or `GOOGLE_API_KEY` without custom `models.json` entries. Every shipped wire check, `models/wiretest`, `internal/wireplay`, `internal/workload`, `gatewayconf`, and `gotato-eval` covers all four wire APIs. Live tool-loop and thinking runs against a funded Gemini API remain to be executed.
