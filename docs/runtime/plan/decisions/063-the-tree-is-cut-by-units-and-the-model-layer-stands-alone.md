# 063. The tree is cut by units, and the model layer stands alone

Decided: 2026-12-01

## The problem
Four kinds of program are built from this repository, and each should carry its own units and none above them: a program that only calls a model, a Go service that embeds an agent, a hosted Session for a person, and the desktop app. The values of a model call sat with the live Session, so the model bridge imported the runtime's module; the catalog of providers lived inside the desktop app; and a path did not say which unit a package belonged to.

## The choice
Six units, each usable without the ones above it. A unit is a directory, a directory is named as its package, and a path says which unit a package belongs to.

| Unit | What it is | Where | Of this repository it imports |
|---|---|---|---|
| Model layer | a gateway to models: the vocabulary of a call, the wire APIs, the providers | the module `models` | nothing |
| Agent | one agent at its smallest: the Loop and the live Session, in memory | `core`, with `core/ref` | `models` |
| Runtime | what keeps a Session: the Record, the store, the definitions and the host | `runtime/record`, `runtime/store`, `runtime/profile`, `runtime/host` | the agent, `models` |
| Adapters | the HTTP API over the host, and an MCP server's tools as a tool set | the modules `adapters/http` and `adapters/mcp` | the runtime, the agent, `models` |
| Harness | a Session for a person: its tools, the person's keys, the Daemon and its routes | the module `harness` | the runtime, `adapters/http`, `models` |
| Desktop app | the window | the module `apps/desktop` | the harness |

The vocabulary belongs to the model layer, and the agent imports it, never the reverse. The test kit is not shipped. The rules that hold the cut are in [AGENTS.md → Units by deployment](../../../../AGENTS.md#units-by-deployment).

## Not chosen
- The vocabulary in the agent's package, with the model layer importing it: the model layer could then not be taken alone, and a gateway to models is the unit most likely to be used by a program that runs no agent.
- Two packages for the agent, values in one and the Loop with the Session in the other: with the vocabulary in `models` the split saves nothing.
- The Loop apart from the live Session: a trial drew the seam between them, and it came to 20 methods, since the Loop commits each step, numbers each Event and takes a steer between Turns.
- Aliases of the moved names: every value would have two names, and nobody outside the repository depends on the old ones.
- The test kit as a shipped package, or as an unpublished module of its own: a shipped package is a contract nobody asked for, and the root module's tests would require a module with no tag.
- A helper imported from the root: `models` keeps its own copies of a text helper and of the file-layer check, because importing them would make it depend on the root.
- Names kept where the new package makes them stutter: `wire.WireAPI` and `core.CoreLimits` are `wire.API` and `core.Limits`.

## Consequences
A program that only calls a model requires one module, `models`. Every import path of the runtime changed, with no alias. The train of [062](062-the-libraries-release-as-one-train-on-the-newest-go.md) holds five libraries, and `models` is tagged first, since the root requires it. The order of layers of [050](050-each-package-is-one-layer-named-for-its-job.md) reads `runtime/host`, `runtime/profile`, `runtime/store`, `runtime/record`, `core`, `models`. A program outside the repository has no shipped fake model: it writes a Model of a few lines, or uses the fake provider over HTTP, `models/wiretest`. The example application was removed with this change, and the issue list holds the gap it left.
