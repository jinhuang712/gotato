# Gotato — Features of the model layer

What the model layer does on its own, for any program that calls a model: the module `models`, which imports nothing else of this repository. What a Session does with its model is the runtime's, in [F7: Model](../runtime/FEATURES.md#f7-model). How the bridge works inside is in [specs/model.md](specs/model.md).

Status marks: ✅ built · 🚧 built, with the gap named beside it · ⬜ planned. A ✅ says the feature is built, not that it has been proved in real use.

## Summary

```text
Features
└── ✅ F7: Model — any provider that speaks a supported wire API
    ├── ✅ F7.1: Four wire APIs
    ├── ✅ F7.2: State a model's facts — Gotato guesses none
    ├── ✅ F7.3: Sampling — carried on a request, and refused where a wire cannot carry it
    ├── ✅ F7.4: Retries — which errors, how often, how long
    ├── ✅ F7.5: A request refused as too long — recognized as `context_overflow`
    ├── ✅ F7.6: Recover a cut stream — opened again for a caller that listens
    ├── ✅ F7.7: Prompt cache retention — the cache the provider is asked for
    ├── ✅ F7.8: Replace a layer — wire, connection, retry, meaning of an error
    ├── ✅ F7.9: A catalog of providers — their models and facts, built in and refreshed on demand
    └── 🚧 F7.10: Commentary and answer — what a text is to the person, in one word for every provider; OpenAI's label is not yet run against a real model
```

## F7: Model

A provider is configuration, not code. The model bridge has four layers, each with a default a team can replace, and any vendor that speaks a supported wire API works without new code.

### F7.1: Four wire APIs

Gotato speaks Chat Completions, Responses, Anthropic Messages and Gemini, each implemented once. A connection is an endpoint, a key and headers; an empty key sends none, so a local server works.

- **Design:** [6 Stay inside the boundary](../runtime/DESIGNS.md#6-stay-inside-the-boundary)
- **How it works:** [specs/model.md](specs/model.md)
- **Why:** [001 One implementation per wire API](../runtime/plan/decisions/001-one-implementation-per-wire-api.md), [045 A model bridge in layers](../runtime/plan/decisions/045-the-gateway-is-layered-and-each-layer-can-be-replaced.md), [068 Gemini is a fourth wire API](../runtime/plan/decisions/068-gemini-is-a-fourth-wire-api.md)

**Stories:**

- A team points the bridge at its provider's endpoint with a key and a wire API, and runs an agent with no new code.
- A developer brings a model client of their own.

- The cache key goes in the body field or header you name; a provider that keys by a session header needs it named, or every Turn is cold.
- Gotato sends no cache markers on the chat wire, so a gain there needs something between you and the model to add them.

### F7.2: State a model's facts

The model bridge reads nothing from an address or a name. The team states what a model is, and a fact left out has the cautious answer. A catalog of providers and their models ships beside the bridge, in `models/catalog`, for a program that wants those facts looked up, and the bridge never reads it. The catalog takes whether a model takes images from its source, and the image size of Anthropic's models, which the source does not state, from a measure of 2026-12-04: the count of an image's tokens stops growing at a model's limit. It states the thinking binding of 5 Anthropic models, which the source does not state either: on 2026-12-07 each refused a reply's reasoning that came back under another system part, and the 9 others took it. It states which 8 Anthropic models take a system message in the middle of a conversation: each is named on the provider's page of such messages and took one on 2026-12-08, and Claude Sonnet 5, which took one though the page says it has none, is left out. It takes the image size of OpenAI's models that read an image at its original detail, 6,000 pixels on the long edge and 10 megapixels, from the limit OpenAI's own agent tool sends them an image at, and the Responses wire asks for that detail when a model's limit is past the 2,048 pixels the API otherwise shrinks an image to.

- **Design:** [6 Stay inside the boundary](../runtime/DESIGNS.md#6-stay-inside-the-boundary)
- **How it works:** [specs/model.md](specs/model.md)
- **Why:** [045 A model bridge in layers](../runtime/plan/decisions/045-the-gateway-is-layered-and-each-layer-can-be-replaced.md)

**Stories:**

- A team states its model's window once, and compaction takes its ceiling from it.

| Fact | Means | If left out |
|---|---|---|
| window | the context window in tokens, or unknown written out | the bridge refuses the model |
| cache retention | how long the provider keeps the prompt cache ([F7.7: Prompt cache retention](#f77-prompt-cache-retention)) | the provider's default |
| price tier | the prompt size past which the provider charges a higher rate ([F5.5.6: Past the soft ceiling](../runtime/FEATURES.md#f556-past-the-soft-ceiling)) | the runtime's default soft ceiling |
| round reasoning | the provider takes back only the current Round's reasoning ([F4.3: Reasoning goes back for the current Round](../runtime/FEATURES.md#f43-reasoning-goes-back-for-the-current-round)) | every reasoning artifact is sent |
| thinking binding | the provider checks the prefix a thinking block was written under | nothing is sent about it |
| system message | the model takes a system message in the middle of a conversation, which the Anthropic wire sends a notice as | a notice is text in a user turn |
| progress notes | the model writes notes for the person between its tool calls, which its provider sends only when asked ([F7.10: Commentary and answer](#f710-commentary-and-answer)) | none are asked for |
| images | the model takes images | the model is taken to read text alone |
| image size | the longest edge and the most pixels of an image the model reads in full | unknown |

- A notice sent as a system message was read with real models on 2026-12-08, beside the same notice as text in the user turn. `claude-haiku-5-5` and `claude-sonnet-5-5` each took it in in 20 of 20 replies in either form, after a prompt and after a Tool Result. Reasoning written right after one was taken back in the next request by both. The request after one writes the notice's own tokens to the prompt cache a second time, about 40 for a notice of one sentence, and reads everything before it.
- Not yet run against a real provider: Gemini's native wire and thought signature, DeepSeek's rule on reasoning, and whether the `developer` role of the Responses wire can carry a notice.

### F7.3: Sampling

A request carries its Sampling: temperature, the output limit and reasoning settings. The reasoning effort goes on Responses, on Anthropic Messages and on Gemini (`thinkingConfig`), and the reasoning summary on Responses alone; a request that sets one on a wire that cannot carry it is refused as `not_supported` before anything is sent. A model's description holds its defaults, and who overrides them is the caller's matter: in the runtime, the Agent ([F7.3: Sampling](../runtime/FEATURES.md#f73-sampling)).

- **Design:** [10 Each layer does one job, and each default can be replaced](../runtime/DESIGNS.md#10-each-layer-does-one-job-and-each-default-can-be-replaced)
- **How it works:** [specs/model.md](specs/model.md)
- **Why:** [045 A model bridge in layers](../runtime/plan/decisions/045-the-gateway-is-layered-and-each-layer-can-be-replaced.md), [047 A value set only through its layer, any other way refused](../runtime/plan/decisions/047-a-value-a-layer-owns-is-set-only-through-that-layer.md)

### F7.4: Retries

A call is sent again when no response came, on 429 except a hard quota, on 500, 502, 503, 504 or 529, or when the error says rate-limited, overloaded or unavailable. A provider's wait wins over the backoff.

- **Design:** [4 A failure stays local](../runtime/DESIGNS.md#4-a-failure-stays-local)
- **How it works:** [specs/model.md](specs/model.md)
- **Why:** [035 Ran, and retry](../runtime/plan/decisions/035-the-runtime-says-whether-an-error-ran-and-whether-to-retry.md)

**Stories:**

- A provider returns 503 for a second, and the caller never notices.

- The default is 2 retries, a 200 ms backoff and a 60 s longest wait; a team sets its own or none.
- A refusal as too long is never retried.
- An error the provider sends mid-stream is marked retryable, but the bridge does not send it again once the stream started; a cut stream is the exception ([F7.6: Recover a cut stream](#f76-recover-a-cut-stream)).

### F7.5: A request refused as too long

A 400 or 413 that says the request is too long or holds more images than one request takes, or a stop for the context window mid-reply, is recognized as `context_overflow`. What follows is the caller's matter: a Session compacts and tries once more ([F7.5: A request refused as too long](../runtime/FEATURES.md#f75-a-request-refused-as-too-long)).

- **How it works:** [specs/model.md](specs/model.md)
- **Why:** [035 Ran, and retry](../runtime/plan/decisions/035-the-runtime-says-whether-an-error-ran-and-whether-to-retry.md)

**Stories:**

- A team's provider words its refusal differently, and the team adds the wording to the default classifier.

- A refusal for its images is known in the 2 wordings Anthropic's API answered on 2026-12-07, for 601 images in a user message and for 603 in Tool Results; no other provider's wording is known.

### F7.6: Recover a cut stream

A stream cut after some output is opened again with the same request, within the retry count, when the caller listens for it. A caller that does not listen gets a Retryable error instead, because sending again would show it the same output twice. What a Session does with the reply it had is the runtime's ([F7.6: Recover a cut stream](../runtime/FEATURES.md#f76-recover-a-cut-stream)).

- **Design:** [4 A failure stays local](../runtime/DESIGNS.md#4-a-failure-stays-local)
- **How it works:** [specs/model.md](specs/model.md)

### F7.7: Prompt cache retention

The team states how long its provider keeps the prompt cache, once, on the model, and the bridge asks the provider for that cache. What a Session times by it is the runtime's ([F7.7: Prompt cache retention](../runtime/FEATURES.md#f77-prompt-cache-retention)).

- **How it works:** [specs/model.md](specs/model.md)
- **Why:** [045 A model bridge in layers](../runtime/plan/decisions/045-the-gateway-is-layered-and-each-layer-can-be-replaced.md)

What the bridge asks for depends on the wire:

- The Anthropic wire asks for the one-hour cache when retention is an hour or more, which doubles the price of a cache write.
- The Responses wire asks for 30 minutes when it is exactly 30 minutes, which is the API's default from GPT-5.6 on.
- Any other retention keeps the provider's default.

The catalog states the life of two providers' caches, as their pages said on 2026-12-08: an hour for Anthropic's models, at the price of a write to that cache, twice the input's, and 30 minutes for OpenAI's from GPT-5.6 on, the ones priced for cache writes. `models/provider` takes it from there, and 5 minutes for any other model. With `claude-haiku-5-5` on the same day, a message sent 6 and a half minutes after the one before read all 3,935 tokens that one had written. A short task with no pause pays for the hour and does not use it: 24 trials of 8 such tasks cost $0.0725, and would have cost $0.0583 with the 5-minute cache.

### F7.8: Replace a layer

Each layer of the bridge has a default a team can replace.

- **Design:** [10 Each layer does one job, and each default can be replaced](../runtime/DESIGNS.md#10-each-layer-does-one-job-and-each-default-can-be-replaced)
- **How it works:** [specs/model.md](specs/model.md)
- **Why:** [045 A model bridge in layers](../runtime/plan/decisions/045-the-gateway-is-layered-and-each-layer-can-be-replaced.md)

**Stories:**

- A team whose provider needs a signed request supplies its own HTTP client.

| Layer | Default | A team replaces it with |
|---|---|---|
| wire API | the four above | its own encoder of a request and decoder of a reply |
| connection | an HTTP client with a 10 s connect and a 60 s response-header timeout | a client that signs, refreshes a token or goes through a proxy |
| retry | as in [F7.4: Retries](#f74-retries) | its own counts and waits, or none |
| meaning of an error | the default classifier | usually a function that calls the default and changes its answer |

A test writes a wire API outside the package `wire` with the exported names alone, and runs it on the connection, the retry and the classifier as they are, so a name such a wire needs stays exported.

### F7.9: A catalog of providers

A catalog of providers and their models ships with the layer, in `models/catalog`: each provider's wire API and endpoint, and each model's window, efforts and rates. A copy is built in, and a program fetches a newer one when it asks and keeps it. The facts Gotato states itself, which the source does not, are put over every copy when it is read, so a copy kept before a fact was stated has it. `models/provider` builds a Model from a provider of the catalog and a key, so a program that lets a person pick a model needs no table of its own. The bridge itself never reads the catalog ([F7.2: State a model's facts](#f72-state-a-models-facts)).

- **Design:** [6 Stay inside the boundary](../runtime/DESIGNS.md#6-stay-inside-the-boundary)

**Stories:**

- A program shows a person the models of the providers they have a key for, and builds the one they pick.
- A provider adds a model, and a program refreshes the catalog to offer it, with no new release.

### F7.10: Commentary and answer

A model that works with tools says things on the way, and then gives its answer. A program that shows a reply wants to tell the two apart, so a piece of a reply has a phase: `commentary` or `answer`. A wire API translates what its provider says into these words, and a program reads no provider's own.

- **How it works:** [specs/model.md](specs/model.md)

**Stories:**

- A window keeps what the model says on the way with the work it belongs to, and shows the answer by itself.

| Provider | What it says | How it is read |
|---|---|---|
| Anthropic, Claude Opus 5.5, Sonnet 5.5, Fable 5, 5.1 and 5.2 | notes between tool calls, as thinking blocks apart from the text, when the request asks for them | each note is commentary; the text has no phase |
| OpenAI, on the Responses wire | `commentary` or `final_answer` on each message | as its phase, sent back with the message, as the provider asks |
| Any other, such as Claude Haiku 5.5, GLM and DeepSeek | nothing; their thinking is reasoning, and they write text before a tool call too | the text has no phase while it streams |

- Text with no phase is told by its reply: commentary when the reply goes on to call a tool, the answer when it calls none. That is known when the model begins to write the call, which is an event of its own, or when the reply ends.
- The notes are a beta of the provider's, so an endpoint between may refuse them; a model of a team's own provider states none.
- A model that writes notes writes text on the way too. On 2026-12-08 `claude-sonnet-5-5` wrote one note in a bare tool loop, and it went back in the next request. Through the harness the same day, 4 runs of a small fix on `claude-sonnet-5-5` and `claude-opus-5-5` held no note, and each of the 3 on the first held a text of 91 to 144 characters before a tool call.
- The length of a text does not say what it is. Before a tool call `claude-haiku-5-5` and `glm-5.3-flash` wrote 118 to 221 characters through the harness, and `glm-5.3-flash` 930 in a bare tool loop; the answers were 321 to 604.
- Whether OpenAI names the phase before the text or only with the finished message is not yet verified; both are read.
