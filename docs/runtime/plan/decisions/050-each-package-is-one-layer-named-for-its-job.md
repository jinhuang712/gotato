# 050. Each package is one layer, named for its job

Decided: 2026-11-02

## The problem
The package names do not say what is inside them: `service` holds definitions, hosting and an HTTP API; `session` holds no Session; `modelctx` is the Context a Record yields, yet sits apart from the Record; `gateway` bridges to a model. A reader cannot tell from the tree where a job lives, which is how layers got mixed ([DESIGNS → 10](../../DESIGNS.md#10-each-layer-does-one-job-and-each-default-can-be-replaced)).

## The choice
One package per layer, each named for its job, each importing only the layers below it:

| Package | Its job | Was |
|---|---|---|
| `gotato` | the agent: Session, Loop, Model, Tool, Event | `gotato` |
| `ref` | the form of a reference | `internal/text` in part |
| `record` | the Record and the Context it yields | `session` in part, and `modelctx` in part |
| `compaction` | compaction and read-back | `modelctx` in part |
| `store` | saving: the contract, the Writer, the stores, the suite | `session` in part |
| `profile` | optional definitions: AgentProfile, TaskSpec, the Catalog | `service` in part |
| `model` | the bridge to a model over HTTP | `gateway` |
| `host` | hosting many Sessions on many instances | `service` |
| `adapter/http` | an optional HTTP API over `host`, its own module | `service/httpapi` |

The order is `host` → `profile` → `store` → `compaction` → `record` → `gotato` → `ref`, with `model` and the adapters beside them, importing down. `store` imports `record`, never the reverse: the Record does not know how it is saved.

## Not chosen
- A package named `context`: it collides with the standard library's in nearly every file.
- AgentProfile and TaskSpec in the core: the core must run without them.
- An `agent` package: the core is the agent.
- A store package per stored thing: the store saves, and has no sub-layer per caller.
- Keeping the HTTP API in the root module: a transport is the service's own ([principle 6](../../DESIGNS.md#6-stay-inside-the-boundary)), so it is an adapter.
- Renames only, packages as they are: the mixed jobs stay mixed.

## Consequences
Every import path changes, and the layering tests learn the new order. The Context lives with the Record it comes from.
