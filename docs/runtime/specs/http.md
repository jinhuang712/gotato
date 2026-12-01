# HTTP API

A bot, a job or another service should reach a Session like any other API, with no Go code of its own. The HTTP API is a protocol adapter over the host: every route maps onto one host call, the host's errors become statuses and headers, and Events become server-sent events. It adds no Agent semantics, and it is a Go module of its own, so a service that does not serve HTTP carries none of it. It is the `adapters/http/` part of the [map](ARCHITECTURE.md).

## One handler over one host

The handler is a standard `http.Handler`. A service mounts it on its own mux, behind its own middleware, which owns authentication, rate limits and logging.

```text
 client ─▶ your middleware ─▶ handler ─▶ one host call ─▶ host ─▶ store
                                  │
                                  ├─ body: JSON, unknown fields refused, a size cap
                                  ├─ an error: status + body + Gotato-Not-Run / Gotato-Retryable
                                  └─ a stream: Events as server-sent events
```

A request names its Session in the path. The `session-id` header, when present, must name the same Session, so a load balancer that hashes on the header and a handler that reads the path never disagree. Every host call has a route, listed in [F12.1: Routes](../FEATURES.md#f121-routes). A run request may name an Agent, and who may choose the Agent is the middleware's to decide.

## From an error to a status

The host's error already says what happened, whether it ran and whether a retry may pass (`errors.md`). The handler reads the code to pick the status and copies the two answers into headers, never the other way round: a status alone cannot say whether a request ran.

```text
 host error ── code ─────────────▶ status          one table, StatusFor
            ── not run ──────────▶ Gotato-Not-Run: true
            ── retryable ────────▶ Gotato-Retryable: true
            ── body ─────────────▶ {"code", "message", "not_run", "retryable"}
```

A Run that settles failed, canceled or past its deadline is not a failed request: it answers 200 with the outcome in the body. Only problems with the request itself use other statuses. A client or a load balancer sends a request to another instance only when both headers are set, and `not_writer` goes to the address in `Gotato-Writer` instead.

## A Run lives as long as its request

A client that starts a Run holds the request open until the Run settles, and dropping it ends the Run as `canceled`. A client cannot start a Run and walk away.

```text
 POST …/runs/stream ──────────────────────────────────────────────▶ the Run's lifetime
   200 once the Run is starting
   event: <kind> … event: <kind> … event: result                     one flat JSON object each
                                    or event: error                  a failure after the start
                                    then event: reconnect + retry:   when a drain stopped the Run

 GET …/stream (watch only) ─── may drop and resume at any time, never touches a Run
```

A request refused before the Run holds its Session gets its status and headers, and no stream starts. Once the stream starts, a failure arrives as an error event. The handler reads a subscription to stream, so a slow client never slows the Run.

## Watching a Session, and resuming

The Session's stream sends the stored Events after a number, from the Record, then the live ones across Runs, on any instance. Its first frame carries the Record's epoch, and so does the `Record-Epoch` header.

```text
 GET …/stream?after=40&record_epoch=E1          or   Last-Event-ID: 40
   epoch is E1 and 40 ≤ head  ─▶  stored 41 … head, then live
   epoch is not E1, or 40 > head ─▶ 409 cannot_resume, with the current epoch and head
```

Each stored Event's number is its position in the Record and its SSE `id`, so a browser resumes on its own. Partial text is sent live and never stored, so it has no `id`, and a client replaces its partial text with the stored reply when it arrives. Partial text is sent only on the writer, so a stream on another instance sees stored Events only. A drain ends a stream with a reconnect event and a spread wait, so clients do not return at once.

## Forwarding to the writer

A Steer, Follow up, Interrupt, notice or Stop takes effect in the writer's process. One that reaches another instance is answered 409 `not_writer`, not run, with the writer's address. When the service turns forwarding on, the handler sends it there instead, once.

```text
 client ─▶ B (not the writer) ─ allow(A's address)? ─ no ──▶ 409 not_writer
                                     │ yes
                                     └─▶ A, same request + Gotato-Forwarded: true ─▶ A's answer, relayed
                                          A forwarded request is never forwarded again
```

The address comes from the store, and anyone who can write that row can name it, so a forward goes only to an address the service's rule accepts. The forward carries the caller's headers, so the service's own authentication applies at the writer. The client never follows a redirect. A forward that fails answers 502, since the message may have reached the writer.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guidelines [stay inside the boundary](../DESIGNS.md#6-stay-inside-the-boundary), [no instance is special](../DESIGNS.md#8-no-instance-is-special) and [the contract is versioned, and a break is written down](../DESIGNS.md#12-the-contract-is-versioned-and-a-break-is-written-down), [F12: HTTP API](../FEATURES.md#f12-http-api), and decisions [025: Callers, credentials, quotas](../plan/decisions/025-callers-credentials-and-quotas-belong-to-the-service.md), [030: Every Entry is an Event](../plan/decisions/030-every-entry-is-an-event.md), [035: Ran, and retry](../plan/decisions/035-the-runtime-says-whether-an-error-ran-and-whether-to-retry.md) and [037: The answer names the writer](../plan/decisions/037-when-the-hash-missed-the-answer-names-the-writer.md).
