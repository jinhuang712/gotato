# 061. Gotato is cut by who deploys it: the values of an agent, a model layer, a runtime, a harness and a UI

Decided: 2026-12-01    Status: superseded by 063

## The problem
Four kinds of program are built from this repository, and each should carry its own layers and none above them: a program that only calls a model, a Go service that embeds an agent, a hosted Session for a person, and the desktop app. Three things stood in the way. The package `gotato` held the values of one agent (a Message, a Model, a Tool) together with the live Session, so the model bridge, which uses about 50 of those names, imported all of it. The catalog of providers and the building of a connection lived inside the desktop app, where no other program could use them, though their upkeep follows the providers and not the app. And the desktop harness opened the store under `host` and served every route of the runtime's HTTP API beside its own.

## The choice
Five layers, each usable without the ones above it.

| Layer | What it is | Where | Of this repository it imports |
|---|---|---|---|
| Values | what an agent and a model exchange: the Message, the Model and Tool interfaces, a Tool from a Go function, an error and its code, and the reading of one reply | `core` | nothing |
| Model | the calls to a real model: the wire APIs, and the providers with their catalog | `model`, and the module `llm` | `core` |
| Runtime | the agent and its Session: the Loop and the live Session, then the Record, the store, the definitions and the host | `gotato`, then `record`, `store`, `profile`, `host`, `adapter/http` | `core` |
| Harness | a Session for a person: its tools, its rules, the person's keys and choices | `apps/desktop/harness`, with the tool adapters | the runtime, the model layer |
| UI | what a person looks at | the rest of `apps/desktop` | the harness's contract |

Six rules hold the cut:

- **The runtime runs under any harness.** It imports no harness, and what a harness needs from it is a public call on `host`.
- **The harness runs under any UI.** A Client reaches it through its own routes alone.
- **The model layer serves any program that calls a model.** It imports `core` and nothing of the runtime.
- **The runtime knows no tool adapter.** An MCP server, a sandbox, a remote environment and a default list of tools belong to the harness, as [026](026-gotato-ships-no-machine-no-client-and-no-tool-catalog.md) set for the first three.
- **Neither `core` nor `gotato` persists anything.** They import no package that reads or writes, and a Session's history reaches a store only through the Transcript.
- **Each deployment is a set of layers.** A model call takes `core` and the model layer; an embedded agent adds the runtime; a hosted Session adds the harness; the desktop app adds the UI.

A name is declared once: what moved to `core` left `gotato`, and a caller writes `core.Message`.

## Not chosen
- **The Loop in `core` too**, so that `core` alone ran one agent: a trial drew the seam the live Session would have to fill, and it came to 20 methods, or to 12 with 13 copies of Events that carry no Session, since the Loop commits each step, numbers each Event and takes a steer between Turns. The Loop stays with the live Session in `gotato`, which runs in memory with options alone; `core` took the one piece that needs no Session, the reading of a reply.
- **Aliases of the moved names in `gotato`**: every value would have two names, and nobody outside the repository depends on the old ones.
- **The wire APIs in `llm` too**: the root module's own tests and test tools use the bridge, so the two modules would require each other; and the wire APIs are generic, where the catalog is knowledge of particular providers.
- **The catalog in the root module**: only some users need it ([AGENTS.md → Keeping it small](../../../../AGENTS.md#keeping-it-small)), and a team that brings its own gateway would carry a list of providers it never reads.
- **`core` as a module of its own**: nothing outside this repository asks for the values apart from the Session, and a second tag to keep in step serves nobody yet.
- **Values in the model layer, with the runtime importing it**: the Message is the most stable thing in the repository and the providers the least, so the stable one goes below.
- **The harness as a module of its own now**: [004 of the desktop app](../../../../apps/desktop/plan/decisions/004-one-go-module-until-someone-outside-imports-the-harness.md) waits for an importer outside `apps/desktop`, and a hosted Session will be the first.

## Consequences
A program that only calls a model imports `core` and `model`, and builds to 9.5 MB with no package of the runtime in it. The repository holds eight Go modules, with `llm`. Every caller's import of the moved names changed, a break with its entry in the CHANGELOG. [050](050-each-package-is-one-layer-named-for-its-job.md) named `gotato` "the agent" and chose no package beside it: `gotato` is still the agent, and the values it shares with a model now sit below it. [048](048-the-runner-and-the-session-are-built-from-parts-and-host-plumbing-is-internal.md) kept the Session in one package because its parts share one goroutine and one lock order, and the trial found the same. A harness that is not ours still cannot reach what `internal/hostlink` carries, and each thing the desktop harness did around `host` for that reason becomes a public call when it is met, as `Runner.SetMetadata` did.
