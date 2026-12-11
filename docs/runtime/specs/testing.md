# Testing

An agent that calls a paid model over a network is hard to test: the answers change, the calls cost money, and the failures that matter, a cut stream or a dead instance, rarely happen on demand. Gotato's tests run with no network and no provider, on fakes that answer the same way every time and fail on purpose. Two parts ship, the fake provider over HTTP and the conformance suite of the store; the rest are Gotato's own tools under `internal/`, which no program outside this repository can import. It is the testing part of the [map](ARCHITECTURE.md).

## Three levels of fake

Each level fakes one more layer, so a test picks the cheapest one that still exercises what it checks.

```text
 level                     what is fake                      what is real               lives in
 a fake Model              the model, in process             the Loop, tools, Record    internal/testkit/
 a fake provider           the provider, over HTTP           the model bridge too       models/wiretest/  ships
 the reference workload    the model, per task               the host, the store,       internal/reftasks/,
                                                             several instances          internal/workload/
```

## The test kit

The test kit, `internal/testkit`, gives the doubles Gotato's own tests need; a team outside writes a Model of its own for the same purpose, as the example of the package `core` does. A fake Model plays a fixed list of replies and repeats its last one, so a loop always finishes; a replay Model fails instead, so a test catches a model called once too often. A fake Model can stream slowly, block until the test lets it go, or fail, so a test cuts or steers a Run in flight. The doubles are listed in the *Deterministic testing toolkit* of AGENTS.md.

## A fake provider over HTTP

The model bridge must be tested against the wire, not against its own decoder. The fake provider is a test server that speaks the four wire APIs, built from the providers' public formats, and answers from the request.

```text
 POST /v1/messages                              Anthropic Messages      ┐
 POST /v1/responses                             OpenAI Responses        ├ streamed as server-sent events
 POST /v1/chat/completions                      OpenAI Chat Completions │
 POST /v1beta/models/{model}:streamGenerateContent  Google Gemini REST API ┘
```

A quirk plays a provider's failure on demand, switched on by a directive in the last user text, such as `[quirk:overflow]`. An unknown directive is refused, so a typo fails loudly.

| Quirk | What the fake does |
|---|---|
| `overflow` | refuses the request as too long before any output, in the provider's own words and status |
| `overflow-midstream` | streams part of the reply, then says the context window ran out, in each wire's own form |
| `cut-after-text`, `cut-in-args` | closes the connection after some text, or inside a tool call's arguments, then answers normally |
| `cached=N` | reports N cached input tokens in the provider's own usage field |
| `reasoning` | streams reasoning with its signature, and refuses a request that does not send it back as the provider does |
| `delay=D` | waits before the reply, and stops when the client goes away |
| `load=<tool>` | plays the native form of deferred tools: searches, loads, calls and answers |

Without a quirk it still refuses what a provider refuses. Gotato runs no checks against a real provider; a team checks its own endpoint.

## The reference workload

The reference workload is a fixed set of tasks that the goals are measured on, each with a fake Model that plays it the same way every time and a check of its answers. The workload runner plays the tasks through a host, and reports from the host's Events and results alone, so a team can compute the same numbers from its own telemetry:

- every failed Run, tool call and check, with its cause;
- token usage, cache hits, and the cost at a price the caller gives;
- the time Gotato adds per Turn, beside the model's and the store's;
- the time to load a Session;
- whether each Turn's request matches an inspection of the Transcript it was built from.

A live run passes a real model and its price instead of the fakes. Three tasks are made for it alone: a long Session that compacts, and a user who comes back once the provider's cache is gone, with the idle compaction and without. A live run costs money, so it runs on demand, never in CI, and stops at the cost it is given.

## Breaking things on purpose

Three tests break what a deploy breaks, and check that nothing is lost.

```text
 a crash at every write    play a task; for each write it makes, kill the instance right after it;
                           another instance must open exactly what that write left, answer every
                           tool call, match the request's prefix hash, and finish the next Run
 a cut at every Event      cut a Session's stream after each Event and resume it; the result
                           equals a stream that was never cut
 several instances         a hashing proxy in front of several instances: one killed mid-traffic
                           loses only the step in flight, and messages to one Session never interleave
```

The reference service, `bench/refservice`, plays the same losses on separate processes over one file store: a Session that moves, a rolling release, and a process killed in the middle of a Run.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guideline [a Session can be stopped and seen](../DESIGNS.md#9-a-session-can-be-stopped-and-seen), [F14.6: Test kit](../FEATURES.md#f146-test-kit), and decisions [010: A light library](../plan/decisions/010-gotato-is-a-light-library-with-a-versioned-contract.md) and [013: A conformance suite](../plan/decisions/013-a-conformance-suite-ships-with-the-store-contract.md).
