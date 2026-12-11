# Model

An agent is only as steady as the call to its model, and that call crosses a network Gotato does not control. Providers shed load, cut streams, refuse long requests and word the same failure in different ways. The Model Extension keeps all of that outside the core, which sees one small interface and one kind of error answer. This spec is the `models/wire` part of the [map](../../runtime/specs/ARCHITECTURE.md): a package of the module `models`, which imports nothing of the runtime. A default wait or count is a value of the package `wire`, and its doc comment is its home.

## TL;DR
- A Model is two methods: `Stream` returns a stream of events, and `Config` says what the model is. The core reads the stream and builds the reply from it.
- The model bridge, package `wire`, is four layers, each with a default a team can replace: the wire API, the connection, the retry and the meaning of an error.
- A model is described once, by a `models.ModelConfig`. The team states the facts; Gotato guesses none from an address or a name.
- The core asks the error two questions, "was this too long?" and "may a retry pass?", so it never reads a provider's words.

## A reply is a stream

The Session starts a call, reads events until `done`, and always closes the stream.

```text
 Session                         Model                          provider
    │ Stream(ctx, ModelRequest) ──▶│ ──────── request ──────────▶ │
    │ ◀── ModelStream, or an error │                               │
    │ Recv ──▶ text_delta, reasoning_delta, reasoning_done         │
    │ Recv ──▶ tool_call_opened (its ID and its Tool)              │
    │ Recv ──▶ tool_call (whole call, with its ID)                 │
    │ Recv ──▶ usage                                               │
    │ Recv ──▶ done (stop_reason)      ◀──── end of stream ─────── │
    │ Close                                                        │
```

The reply is a Message put together event by event, and each delta is also sent on as an Event. A stream that ends with no `done`, a tool call with no ID, or an event of an unknown kind is a protocol failure, never a finished answer. A reply that grows past the Message limit is stopped while it streams.

A delta carries the phase its provider gave it, `commentary` or `answer`, and so does the Part it ends up in ([F7.10: Commentary and answer](../FEATURES.md#f710-commentary-and-answer)). A phase that is worked out, because a tool call followed or none did, is `Message.PhaseOf` and is never stored, so only what a provider said goes back to it. Anthropic's notes are Parts of reasoning with the phase `commentary`, since the provider takes them back as the thinking blocks they came in.

## A model is described once

`Model.Config()` returns a `models.ModelConfig`. The runtime reads it; no side door and no table is behind it.

```text
 ModelConfig
 ├── Name        the id the provider knows
 ├── Facts       what the model is, as the team states it
 │    ├── Window            tokens, or "unknown", written out
 │    ├── CacheRetention    how long the provider keeps the prompt cache (0 = unknown)
 │    ├── PriceTierTokens   the prompt size past which a higher rate starts (0 = none)
 │    ├── RoundReasoning    the provider takes back only the current Round's reasoning
 │    ├── ThinkingBinding   the provider checks the prefix a thinking block was written under
 │    ├── MidSystem         the model takes a system message in the middle of a conversation
 │    ├── ProgressNotes     the model writes notes for the person between its tool calls
 │    ├── Images            the model takes images
 │    └── ImageEdgePixels   the longest edge and the most pixels of an image it reads in full (0 = unknown),
 │        ImagePixels       past which the provider shrinks it
 └── Sampling    the model's default Temperature, MaxTokens, ReasoningEffort, ReasoningSummary
```

- **Facts are not guessed.** Nothing is derived from a provider's address or a model's name, and a fact left out has the cautious answer, which every provider accepts.
- **The window is stated.** `wire.New` refuses a window left out. An unknown window leaves compaction with no ceiling, so it runs only after a refusal as too long.
- **A price tier is a soft ceiling.** A Session on a model priced higher past a prompt size compacts when a Run ends past it; one that states none has the runtime's default.
- **Sampling holds defaults.** A Session's own sampling overrides them field by field.
- **A wrapper forwards it for free.** A wrapper that embeds a `models.Model` has `Config` already, so no wrapper hides a fact.

## The model bridge is four layers

`wire.New(wire, connection, config, opts...)` joins four layers, and each has a default a team can replace without copying the code around it.

```text
 wire.New( wire,                connection,           config,                 opts... )
                │                      │                   │                       │
                ▼                      ▼                   ▼                       ▼
        ┌──────────────┐      ┌────────────────┐   models.ModelConfig     WithRetry(Retry)
        │ API          │      │ Connection     │                          WithClassifier(f)
        │ Encode(Call) │─────▶│ Endpoint       │
        │  → Request   │      │ APIKey, Headers│       wire.Client
        │ Decoder      │      │ HTTPClient     │       send, retry, restart, read SSE,
        └──────────────┘      └────────────────┘       classify errors
```

```text
 layer            default                          replace it with
 wire API         ChatCompletions, Responses,      your own wire.API value
                  AnthropicMessages, Gemini
 connection       Connection, NewHTTPClient        an HTTPClient whose RoundTripper signs
                                                   or refreshes a credential
 retry            DefaultRetry                     WithRetry(Retry{...}); Retry{} is off
 error meaning    DefaultClassifier                WithClassifier, usually wrapping the default
```

### The wire API

A `wire.API` writes one request and reads its reply, and does nothing else: it never sends, retries or classifies. A new protocol is one type outside Gotato, passed to `wire.New`: it reuses the connection, the retry and the classifier, and no vendor SDK enters your service. Nothing under the wire reads its bytes, so the wire keeps the rule that a request only grows at its end for its own bytes.

The table shows how the facts steer a shipped wire, and where each wire puts an image of a Tool Result.

| Fact | Chat Completions | Responses | Anthropic Messages | Gemini |
|---|---|---|---|---|
| `RoundReasoning` | earlier Rounds' reasoning left out | earlier Rounds' reasoning left out | earlier Rounds' reasoning left out, and a cache marker where the last Round started | earlier Rounds' reasoning left out; unsigned cross-model tool-call groups carry `skip_thought_signature_validator` on the first call |
| `CacheRetention` | not used | `prompt_cache_options` with ttl 30m, only when exactly 30m | `cache_control` ttl 1h on every marker, only when 1h or more | not used |
| `ThinkingBinding` | not used | not used | `thinking` block_binding `drop_block`, with its beta header | not used |
| `MidSystem` | not used | not used | a notice is a message of the role `system`, where it follows a user turn or a Tool Result and is last or before a reply; notices in a row are one such message | not used |
| `ProgressNotes` | not used | not used | `thinking` display `updates`, with its beta header; thinking that then has a text is a note | not used |
| `Sampling.ReasoningEffort` | refused as `not_supported` | sent | sent as `output_config.effort` | sent as `generationConfig.thinkingConfig` with `includeThoughts: true` |
| `Sampling.ReasoningSummary` | refused as `not_supported` | sent | refused as `not_supported` | refused as `not_supported` |
| An image in a Tool Result | moved into one user message after the results, the tool message noting it | an `input_image` in the `function_call_output`, in the order of the result's Parts | an `image` block in the `tool_result`, in the order of the result's Parts | `inlineData` parts in `functionResponse.parts` |
| `ImageEdgePixels` | not used | past 2,048, every image is sent with `detail` `original`, and otherwise with `auto` | not used | not used |

### The connection

`Connection` says where to send the request and as whom, whatever wire is spoken over it. Its `Endpoint` is the complete URL, path included, so the bridge keeps no table of providers' addresses. Its headers go under the wire's own, so none can replace the credential. Any other authentication, a signed request or a token that expires, goes in the HTTP client's `RoundTripper`, as for MCP (decision [025: Callers, credentials, quotas](../../runtime/plan/decisions/025-callers-credentials-and-quotas-belong-to-the-service.md)).

### The retry and the meaning of an error

Retry says how often, and the Classifier says what a failure means. Both are below, in *Retries live in three places* and *How an error is classified*.

## Retries live in three places

Each layer repairs the failure it can see, and no layer repairs another's.

```text
 layer              sees                          does
 model, send        no response yet               send again: transport error, 429 (not a hard
                                                  quota), 500, 502, 503, 504, 529, or words
                                                  that say rate limit, overloaded, unavailable
 model, stream      a stream cut                  open the stream again with the same request
 Session, Turn      "request too long", before    ask the TurnPreparer to shorten it,
                    any output                    then call once more (once per Turn)
 caller             everything else               reads Retryable and decides
```

The bridge's two layers act within its `Retry`: a count, a first wait that grows with jitter, and a cap on every wait. A provider's `Retry-After` wins over the backoff, and the cap keeps it from holding a Run for an hour. Each repeat is stored as a `model_retried` Event. A mistake in the settings, such as a distrusted certificate or a host that does not exist, fails at once. An error the provider sends in the middle of a stream is never sent again by the bridge: the stream began, so the caller decides.

## A stream cut after output

A cut after output is sent again only when its caller listens for the retry, and the caller drops what it had; a Session is one such caller.

```text
 reply_started A ─ text_delta ─ text_delta ─ ✂ cut
                                              │ model: ReportModelRetry
                                              ▼
                  model_retried ─▶ reply_cut_off A ─▶ reply_started B ─ text_delta ─ ... ─ reply_ended B
                                    (text kept as a log)   (the whole new reply)
```

The first reply stays on the Record as a Cut-off reply, only as a log: no notice follows it, so the Context never sends it to a model. A reader that sees `model_retried` throws away the deltas since the last `reply_started`. A caller that reads the Client with no Session gets a Retryable error instead, because sending again would show it the same output twice. When the attempts run out, the Run fails with `model_failure`, and the reply cut last is kept with a notice of the cut, which the model of the next Run reads.

## Reasoning goes back for the current Round

Replay is decided from the Record and the model's facts alone, so every Instance sends the same bytes.

```text
 Round 1                          Round 2 (the current Round)
 user ─ reply+reasoning ─ tool    user ─ reply+reasoning ─ tool result ─ reply+reasoning
        └── sent WITHOUT it ──┘          └──────────── sent WITH it ─────────────────┘
        (RoundReasoning set)             (RoundReasoning not set: all reasoning, always)
```

A Round starts at the last user Message; Tool Results and notices never start one, and a Steer does. The cut is always everything before the Round, and it never moves back, so the bytes already sent stay the same and the cache holds. A model whose team does not state the fact gets all of the reasoning, because some providers refuse a request that leaves it out and every provider accepts it.

## How an error is classified

The model bridge answers two questions by method, and the core reads only those. The Classifier is what the bridge asks to fill them.

```text
 error from Stream or Recv
   │ ctx ended?      ─▶ canceled / deadline_exceeded   (Run's ctx, or the call's deadline)
   │ stream ended without done ─▶ model_protocol_failure
   │ coded protocol_failure or not_supported ─▶ kept as it is
   │ ContextOverflow() true ─▶ context_overflow        (400/413 whose words say "too long" or "too many images")
   └ anything else ─▶ model_failure, Retryable = err.Retryable()
```

- **A `Failure` goes in, a `Verdict` comes out.** A Failure is what one attempt showed, and a Verdict is what it means: may a retry pass, and was the request longer than the window. Every error path of the bridge goes through the Classifier.
- **`DefaultClassifier` reads a short list of phrases for "too long".** Providers publish no stable code for it. An Overflow verdict is never Retryable, and a request whose `max_tokens` alone is too large is not an overflow, since compaction cannot shorten it. A refusal for more images than one request takes is on the list, since a compaction leaves a line of text in an image's place.
- **A team adds to it by wrapping it.** Its Classifier calls the default and then changes the Verdict.
- **What the core sees.** The Message of the error is the provider's own reply or a fixed text of the bridge. The transport error, which may name a host, stays on the Cause.

## See also
[../../runtime/specs/ARCHITECTURE.md](../../runtime/specs/ARCHITECTURE.md), the guidelines [a failure stays local](../../runtime/DESIGNS.md#4-a-failure-stays-local), [stay inside the boundary](../../runtime/DESIGNS.md#6-stay-inside-the-boundary) and [each layer does one job, and each default can be replaced](../../runtime/DESIGNS.md#10-each-layer-does-one-job-and-each-default-can-be-replaced), [F7: Model](../FEATURES.md#f7-model), and decisions [001: One implementation per wire API](../../runtime/plan/decisions/001-one-implementation-per-wire-api.md), [025: Callers, credentials, quotas](../../runtime/plan/decisions/025-callers-credentials-and-quotas-belong-to-the-service.md), [029: Reasoning for the current Round](../../runtime/plan/decisions/029-reasoning-goes-back-for-the-current-round.md), [035: Ran, and retry](../../runtime/plan/decisions/035-the-runtime-says-whether-an-error-ran-and-whether-to-retry.md) and [045: A model bridge in layers](../../runtime/plan/decisions/045-the-gateway-is-layered-and-each-layer-can-be-replaced.md).
