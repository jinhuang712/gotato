---
name: gotato
description: Add an agent to a Go service with Gotato (github.com/jinhuang712/gotato): a Session with a model and tools, a Runner over a Store for many pods, the HTTP API, and tests with fakes. Use when a Go project needs an embedded LLM agent, a tool-calling loop, or a multi-instance agent service.
---

# Using Gotato from a Go project

Gotato is a pure Go agent stack. Use Models alone to call a provider, or embed Runtime to run an agent behind your service’s API. The Harness adds shared tools, MCP connections and subagent orchestration. Its CLI and native macOS Desktop are optional for a Go service.

An **Agent** defines a model, instructions, tools and limits. A **Session** runs one conversation. With a persistent **Store**, another instance can claim the Session and continue from its saved **Record**. Read the guide for the task before choosing an API.

## Pick the task

| You want | Read |
|---|---|
| add the module & minimal usage | `docs/runtime/README.md` (requires Go 1.27.5+, pin the published version of each module) |
| call a model without an agent | `docs/models/specs/model.md` |
| use the shared Harness or its native Client | `docs/harness/README.md`, `apps/desktop/README.md` |
| one in-process agent, a tool, Events | `docs/runtime/specs/session.md`, `docs/runtime/specs/events.md` |
| many pods, a Store, shutdown | `docs/runtime/specs/host.md`, `bench/refservice/README.md` |
| an HTTP API you can curl | `docs/runtime/specs/http.md` (`adapters/http`, a module of its own) |
| your own Tool, ToolSet or Model | `docs/runtime/specs/tools.md`, `docs/models/specs/model.md` |
| your own database as the Store | `docs/runtime/specs/store.md`, `docs/runtime/specs/record.md` |
| tests with no network | `docs/runtime/specs/testing.md` |
| change what the model sees, or hook a Turn | `docs/runtime/specs/context.md`, `docs/runtime/specs/compaction.md` |
| MCP server tools | `docs/runtime/specs/mcp.md` (`adapters/mcp`, a module of its own) |
| error codes, HTTP status, retries | `docs/runtime/RUNBOOK.md`, `docs/runtime/specs/errors.md` |
| a term you do not know | `docs/runtime/GLOSSARY.md` |

## Rules that save time

- Modules and layers: `models` (`github.com/jinhuang712/gotato/models`) is a standalone module (`models/wire`, `models/catalog`, `models/provider`, `models/wiretest`). Root (`github.com/jinhuang712/gotato`) holds `core`, `core/ref`, and `runtime/...`; `adapters/http` and `adapters/mcp` are separate modules (`Go 1.27.5+`). Layers import down only: `runtime/host` -> `runtime/profile` -> `runtime/store` -> `runtime/compaction` -> `runtime/record` -> `core` -> `models` (with `core/ref` at the bottom).
- Tests with no network: implement a small in-memory `models.Model` (two methods: `Config()` and `Stream(...)`, see `core/example_test.go`), or point `wire.New` at `models/wiretest.New` (the shipped fake HTTP provider across all four wire APIs). `internal/testkit` is unexported for repository tests only. A real model comes from `wire.New(api, connection, config)` or `provider.New(accounts, id, effort)`.
- A Tool is `models.NewFuncTool(name, description, func(ctx, In) (Out, error))`. Declare the effect read-only with `models.ToolWithEffect(tool, models.ToolEffectRead)` when it is; an undeclared Tool counts as destructive.
- Pass `ctx` everywhere; it cancels model, tool, and storage calls.
- A tool's error text reaches the model only if the error implements `core.PublicError` (a `Public() string` method); otherwise the model sees `tool failed`.
- A `ToolSet` goes in `profile.AgentProfile.ToolSets` (with `Mode`: `ToolSetActive` or `ToolSetFolded`), not in `AgentProfile.ToolSources`. An Extension goes in `AgentProfile.Extensions`. There is no `AgentProfile.Options`: the `host.Runner` builds every `core.SessionOption`.
- A Session has no instruction or ceiling of its own. Another instruction is another Agent, named by `host.RunRequest.Agent`. A metadata key that starts with `gotato.` is the Runner's, and `CreateSession`, `RunRequest.Metadata`, `RunRequest.Update`, and `SetMetadata` refuse it with `host.ErrReservedKey`.
- `Runner.CreateSession(ctx, host.CreateSessionRequest{...})`, `Fork(ctx, host.ForkRequest{...})`, and `Record` return values (`record.Info`, `record.Info`, `record.Document`); there is no `Runner.Store()`.
- A wrapper `models.Model` must implement `Unwrap() models.Model`, or the context window, price tier, and cache hints are lost.
- On shutdown: `Drain`, then `Shutdown` the HTTP server, then `Runner.Close`.
- Errors are `*models.RuntimeError` with a `models.ErrorCode`. `models.NotRun(err)` means nothing happened, so resend elsewhere; `models.Retryable(err)` means a later retry may work. Check `NotRun` separately before resending a request with side effects. HTTP carries both as `Gotato-Not-Run` and `Gotato-Retryable`.
- Forwarding between pods is off by default; `httpapi.WithForwarding(client, allow)` (`httpapi` is `github.com/jinhuang712/gotato/adapters/http`) needs an allow function for writer addresses.
- Run `storetest.RunRecords` and `storetest.RunLiveness` (package `runtime/store/storetest`) on any `store.Records` and `store.Liveness` you write (and `storetest.RunLister` on a `store.Lister`). The Entry, Header, Info and Loaded such a store returns are `runtime/record` types.

## Smallest working program

```go
// See core/example_test.go for the complete 2-method echo models.Model definition.
s, err := core.NewSession(ctx,
	core.WithModel(myModel), // implements models.Model (e.g. wire.New(...) or an in-memory stub)
	core.WithInstruction("You are a helpful assistant."),
)
if err != nil {
	return err
}
defer s.Close(ctx)

result, err := s.Prompt(ctx, models.UserMessage("hello"))
if err != nil {
	return err
}
fmt.Println(models.TextOf(*result.FinalMessage))
```

## Do not

- invent sub-agents, roles or hierarchy types: there are only Agents; roles live in `Session.Metadata`.
- put conversation state outside the Store, or call a model without the caller's `ctx`.
