# Gotato Runtime

Gotato Runtime is the minimal Go library (`github.com/jinhuang712/gotato` and its optional `adapter/http` and `adapter/mcp` modules) that runs purpose-built agents inside your Go services, on many instances at once.

Between messages, a Session is its Record in your Store: an append-only log that any instance can load and continue. The core package (`gotato`) depends only on the Go standard library.

## Install

This page describes `v0.3.0`, the latest release. The branch `main` has moved on since, with new import paths and Go 1.27.4, and this page follows it at the 0.4.0 release.

Pin a release tag (`v0.3.0` is the latest; never use `@main` in production). The root module and `adapter/http` require **Go 1.24**; `adapter/mcp` requires **Go 1.25**.

```sh
go get github.com/jinhuang712/gotato@v0.3.0
go get github.com/jinhuang712/gotato/adapter/http@v0.3.0 # optional HTTP + SSE API
go get github.com/jinhuang712/gotato/adapter/mcp@v0.3.0  # optional MCP ToolSet adapter
```

Import the core as `gotato`. `adapter/http`'s package name is `http`, so alias it beside `net/http`: `httpapi "github.com/jinhuang712/gotato/adapter/http"`.

## Minimal usage

1. Build a model with `model.New` (a wire API, a connection with an endpoint and a key, and a `gotato.ModelConfig` naming the model and its window), or use `testkit.EchoModel` with no credentials.
2. Define a tool as a Go function with `gotato.NewFuncTool`.
3. Open a Session with `gotato.NewSession(ctx, gotato.WithModel(...), gotato.WithInstruction(...), gotato.WithTools(...))`.
4. Call `s.Prompt(ctx, gotato.UserMessage("..."))` and read `result.FinalMessage`.

For multi-instance hosting, build a `host.Runner` over a `store.Store`, register `profile.AgentProfile` values, and optionally serve it over `adapter/http`. The tag `v0.3.0` keeps a complete multi-instance service example, `examples/larkbot`.

## Architecture

A request reaches any Instance of your service. Instances never communicate directly: they coordinate through your Store, and each layer imports only the layers below it.

```text
 callers ──▶ your load balancer ──▶ Instance A │ Instance B │ Instance C     no arrows between Instances
                                          │
 inside one Instance (a layer imports only the layers below it)

   adapter/http   routes over the Runner                      ┐ beside the layers, import down:
   host           the Runner: admit, claim, warm, drain       │   model        calls a model over HTTP ──▶ model providers
   profile        AgentProfiles, TaskSpecs, the Registry      │   adapter/mcp  tool servers ──▶ MCP servers
   store          the Store contract, the Writer, two stores  │   testkit      fakes for tests
   record         the Record, compaction, read-back           ┘
   gotato         the Session, the Loop, Model, Tool, Event
   ref            the form of a reference
                                          │ Records, Liveness rows, Definitions
                                          ▼
                 your Store: a database, files, or memory for tests
```

## Docs

Start with [plan/ROADMAP.md](plan/ROADMAP.md) and [plan/ISSUES.md](plan/ISSUES.md) to see current status and open work, [PROPOSAL.md](PROPOSAL.md) for why the runtime exists, and [specs/ARCHITECTURE.md](specs/ARCHITECTURE.md) for how the parts fit together.

| Doc | Answers |
|---|---|
| [PROPOSAL.md](PROPOSAL.md) | why Gotato Runtime exists, and what it refuses to become |
| [PHILOSOPHY.md](PHILOSOPHY.md) | the beliefs behind the runtime |
| [DESIGNS.md](DESIGNS.md) | the 12 design guidelines |
| [GLOSSARY.md](GLOSSARY.md) | one name per thing, and its name in code |
| [FEATURES.md](FEATURES.md) | what the runtime does, and what is not planned |
| [RUNBOOK.md](RUNBOOK.md) | operating a service built on Gotato |
| [CHANGELOG.md](CHANGELOG.md) | what changed in each release |
| [plan/ROADMAP.md](plan/ROADMAP.md) | checkpoints, current status, and next focus |
| [plan/ISSUES.md](plan/ISSUES.md) | concrete open tasks and defects |
| [plan/TODO.md](plan/TODO.md) | open discussions and ideas |
| [plan/GOALS.md](plan/GOALS.md) | objectives, benchmarks, comparisons, and latest scores |
| [plan/decisions/README.md](plan/decisions/README.md) | architecture decisions |
| [specs/ARCHITECTURE.md](specs/ARCHITECTURE.md) | how the runtime layers fit together |
| [specs/session.md](specs/session.md) | the Session, the Run, and its ending |
| [specs/events.md](specs/events.md) | Events: written, numbered, streamed, resumed |
| [specs/context.md](specs/context.md) | what the model sees each Turn |
| [specs/compaction.md](specs/compaction.md) | closing old history into Segments |
| [specs/record.md](specs/record.md) | the Record: facts, log, forks, spilled results |
| [specs/store.md](specs/store.md) | the Store contract, the Writer, the shipped stores |
| [specs/profile.md](specs/profile.md) | AgentProfiles, TaskSpecs, and the Registry |
| [specs/host.md](specs/host.md) | the host: Claims, takeover, warm copies, drain |
| [specs/tools.md](specs/tools.md) | Effects, tool search, calls, MCP, large results |
| [../models/specs/model.md](../models/specs/model.md) | the model bridge, its four layers, and retries |
| [specs/errors.md](specs/errors.md) | what ran, and whether to retry |
| [specs/http.md](specs/http.md) | the HTTP API: routes, statuses, streaming, resuming |
| [specs/mcp.md](specs/mcp.md) | an MCP server's tools as a ToolSet |
| [specs/testing.md](specs/testing.md) | fakes at three levels, reference workload, fault injection |
| [../../README.md](../../README.md) | monorepo overview |
| [../../ROADMAP.md](../../ROADMAP.md) | monorepo-wide dashboard |
| [../../AGENTS.md](../../AGENTS.md) | repository rules and workflow |
| [../../CONTRIBUTING.md](../../CONTRIBUTING.md) | how to contribute and cut releases |
