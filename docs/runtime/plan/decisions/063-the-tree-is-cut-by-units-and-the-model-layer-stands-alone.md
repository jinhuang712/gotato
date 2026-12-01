# 063. The tree is cut by units, and the model layer stands alone

Decided: 2026-12-01    Status: current

## The problem
[061](061-gotato-is-cut-by-who-deploys-it.md) cut Gotato into five layers by who deploys it, and left three things that did not follow from its own rules. The values of a model call sat in a package `core` of the root module, so the model layer imported the runtime's module, and a program that wanted only a gateway to models could not take the model layer by itself. The package `core` held values and the package `gotato` held the agent, two packages for what a trial had shown to be one thing. And a path did not say which layer a package belonged to: `record`, `store`, `profile` and `host` lay at the root beside `model`, `ref` and `testkit`, and the harness lay inside the desktop app.

## The choice
Six units. A unit is a directory, a directory is named as its package, and a path says which unit a package belongs to.

| Unit | What it is | Where | Of this repository it imports |
|---|---|---|---|
| Model layer | a gateway to models: the vocabulary of a call (the Message, the Model and Tool interfaces, an error and its code, the reading of one reply), the wire APIs, the providers and their catalog | the module `models`: `models`, `models/wire`, `models/catalog`, `models/provider` | nothing |
| Agent | one agent at its smallest: the Loop and the live Session, in memory | `core`, with `core/ref` | `models` |
| Runtime | what keeps a Session: the Record, the store, the definitions and the host | `runtime/record`, `runtime/store`, `runtime/profile`, `runtime/host` | the agent, `models` |
| Adapters | the HTTP API over the host, and an MCP server's tools as a tool set | the modules `adapters/http` and `adapters/mcp` | the runtime, the agent, `models` |
| Harness | a Session for a person: its tools, its rules, the person's keys and choices, the Daemon and its routes | the module `harness` | the runtime, `adapters/http`, `models` |
| Desktop app | the window | the module `apps/desktop` | the harness |

The rules of [061](061-gotato-is-cut-by-who-deploys-it.md) hold, with three changes:

- **The model layer depends on nothing else here.** `models` is a Go module whose `go.mod` requires no other module of this repository, for its tests as for its code. The vocabulary belongs to it, and the agent imports it, never the reverse.
- **The agent is one package.** The package `gotato` is renamed `core`. It still persists nothing and imports no package that reads or writes.
- **The test kit is not shipped.** It is `internal/testkit`: the tests of every module of this repository import it, and nobody outside can.

A deployment is a set of units: a model call takes `models`; an agent used once adds `core`; an agent embedded in a service adds the runtime; a hosted Session adds the harness; the desktop app adds the window.

## Not chosen
- **The vocabulary in the agent's package, with the model layer importing it**, as [061](061-gotato-is-cut-by-who-deploys-it.md) had it for the reason that the Message is the most stable thing here: the model layer could then not be taken alone, and a gateway to models is the unit most likely to be used by a program that runs no agent.
- **Two packages for the agent**, values in one and the Loop with the Session in the other: the split saved 0.26 MB in a program that only calls a model, and with the vocabulary in `models` it saves nothing.
- **The test kit as a shipped package, or as a module of its own that is not published**: a shipped package is a contract nobody asked for; and the root module's tests would require a module with no tag, which a consumer of the root could not resolve.
- **A copy of nothing**: `models` keeps its own copies of a text helper and of the file-layer check, 5 names and one small tool, because importing them from the root would make it depend on the root.
- **Names kept where the new package makes them stutter**: `wire.WireAPI` and `core.CoreLimits` are `wire.API` and `core.Limits`. The linter refuses the stutter, and no exemption was written.

## Consequences
A program that only calls a model requires one module, `models`, and builds to 9.5 MB. Every import path of the runtime changed, a break with its entry in the CHANGELOG; nobody outside the repository depended on 0.3.0's paths, so no alias was kept. The train of [062](062-the-libraries-release-as-one-train-on-the-newest-go.md) holds five libraries: `models`, the root, the two adapters and `harness`; `models` is tagged first, since the root requires it. [050](050-each-package-is-one-layer-named-for-its-job.md)'s order of layers reads `runtime/host`, `runtime/profile`, `runtime/store`, `runtime/record`, `core`, `models`, with `core/ref` at the bottom. A program outside the repository has no shipped fake model: it writes a Model of a few lines, and the fake provider over HTTP, `models/wiretest`, is shipped. The example application was removed with this change, and with it the scenarios that ran several Instances on a local cluster; the issue list holds the gap.
