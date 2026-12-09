<div align="center">

<img src="assets/gotato-logo.webp" alt="Gotato" width="560">

🎯 **Agent-as-a-Service.** Ultimately, any service can easily become an agent. The agent becomes the cloud service itself.

<sub>The desktop app's window is built with [MyGo](https://github.com/egoist/mygo).</sub>

[![CI](https://github.com/jinhuang712/gotato/actions/workflows/ci.yml/badge.svg)](https://github.com/jinhuang712/gotato/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/jinhuang712/gotato.svg)](https://pkg.go.dev/github.com/jinhuang712/gotato)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
![Go](https://img.shields.io/badge/Go-1.27.4%2B-00ADD8?logo=go&logoColor=white)
![Status](https://img.shields.io/badge/status-pre--release-orange)

</div>

What we stand for:

- **Same harness in the cloud and at your desk.** One kernel serves a window, a command and a remote client.
- **One language, one binary, every OS.** Go from the model call to the window.
- **Durable on day 1.** Every step is written to your store before the next begins.
- **Hot reload.** A changed rule, skill or tool counts at the next Run, with no restart.
- **Pluggable extensions.** The model, the store, the tools and the Context are interfaces with defaults you replace.
- **An entirely Go-native desktop app.**
- **Light, and nearly free to run in parallel.** One more Session starts no process.

Gotato is four things in one repository, each usable without the ones above it:

- **A native Go desktop app** that is minimal, light and fast.
- **A harness kernel** that is the same in the cloud and at a desk.
- **An agent runtime** that is stable, efficient and ready to use.
- **A model layer** that is minimal, fast and easy to extend.

This page states what Gotato commits to, and one rough comparison beside it. Not every commitment is met yet: where each one stands, with its measurements, is in [ROADMAP.md](ROADMAP.md) and in the goals of each product line.

## What we commit to

### The desktop app

A native window over the harness, for anyone who hands everyday work to an agent.

- **Minimal.** It is one executable with no cgo, and it shows no web page: every screen is native UI drawn in Go. Its built-in tools are few: read, write and edit a file, run a command, view an image, and search and read the web. It has no approval prompts, and no state for a person to tidy by hand.
- **Light.** One more Session starts no process: a Session is a goroutine while it works and a record on disk while it waits. An idle Session leaves memory and comes back whole, and the Daemon exits when nothing holds it. Its memory and idle CPU are measured beside other desktop agent apps, and the readings are published as they are.
- **Fast.** Typing, a streaming reply and scrolling stay smooth in a long conversation. Starting the app, opening a Session and reattaching to a Run do not wait on a load a person can see.
- **Honest about state.** Closing the window, an upgrade or a crash loses no work: a Run goes on in the Daemon, and the window reattaches to it. A crash is recorded as it happened, and no tool is replayed blindly. What code knows as fact (the Run, the files changed, the tokens and the cost) is shown apart from what the Agent reports as its intent.
- **Changed without a restart.** A changed rule, skill or tool counts at the next Run, and a Run in flight keeps what it started with.
- **Written for Chinese as for English.** The composer takes an input method.

### The harness

What turns a Session into one a person works in: its tools, its rules and skills, the person's providers and keys.

- **The same in the cloud and at a desk.** It is a Go module with no window in it. The same code serves the desktop window, a headless command and a remote client, through one HTTP contract.
- **A client owns no execution.** Everything an Agent needs runs inside the harness: tools, rules, skills, the sandbox, MCP connections and the orchestration of several agents. A client shows a Session and sends input.
- **Shared services.** All Sessions share one sandbox, one pooled connection for each MCP server and one orchestration service.
- **Where tools run can be replaced.** Tools run on this machine, or in an environment in the cloud, with the same harness above them.
- **The runtime through its public API alone.** The harness holds no shortcut into the runtime, and it knows no model provider: what a provider is belongs to the model layer, and a person's keys and choices belong to the harness.

### The agent runtime

A Go library that runs agent Sessions inside your service, on as many copies of it as you run.

- **Stable.** No conversation is lost: every step is written to your store before the next begins, and any instance loads a Session and goes on. A Session has one writer at a time across instances. A failure stays local and leaves the Session usable, and a stream is never cut silently. The Go API, the HTTP contract and the shape of a saved Session change only in a versioned break that is written down.
- **Efficient.** A request only grows at its end, so a provider's prompt cache is reused Turn after Turn. A long Session stays inside its window by compaction, and the originals stay readable. An idle Session is its Record in your store and holds no memory.
- **Ready to use.** A small `main` runs an agent in process, with no server, no daemon and no database. There is one loop and no workflow language, and you see exactly what the model sees. Your storage, your telemetry and your model endpoint are each an interface with a default you can replace. It has a Go API, and an HTTP API and MCP tools as optional adapters.
- **One agent at its smallest.** The agent itself, the loop and its live Session, runs in memory and keeps nothing. Keeping a Session is the runtime's job, above it.

### The model layer

A gateway to models that any program takes by itself, whether or not it runs an agent.

- **Minimal.** It is a Go module that depends on the standard library alone and on nothing else of this repository. Its vocabulary is small: a Message, a Model, a Tool, an error with its code, and the reading of one reply.
- **Fast.** It streams each event as it arrives, and it keeps the bytes of a request stable so that the provider's cache does the saving. What it costs is measured on its own, apart from the agent above it.
- **Easy to extend.** A provider that speaks a supported wire API works through configuration alone. Four layers each have a default you can replace: the wire API, the connection, the retry and the meaning of an error. A new wire API is one type written outside this repository. A catalog of providers and their models ships with it, refreshes on demand, and can be left unused.

### What each part leaves out

A part stays small by leaving work to the part above it, or to you.

| Part | Leaves out |
|---|---|
| Model layer | Agents, Sessions and storage |
| Agent runtime | A machine to run tools on, a tool catalog, a ready-made client, a product UI, agent roles and hierarchies, task graphs, a workflow language, a memory architecture, storage engines and telemetry backends |
| Harness | A window, and any knowledge of a model provider |
| Desktop app | A web page in the window, a terminal UI, tool approval, a dedicated search tool, a language server and a debugger |

## How it compares, roughly

A first reading, taken on one machine on 2026-12-01. It is rough: the task is small, and the apps were not all in the same state. It is here to show the size of the gap, and a fuller comparison will replace it. The tools compared and how each reading was taken are in [the desktop goals](apps/desktop/plan/GOALS.md#comparisons).

| Reading | Gotato | Beside it |
|---|---|---|
| Memory of the desktop app, window and Daemon | 78 MB in 2 processes | 498 MB to 2,010 MB in 4 to 8 processes, for 3 desktop agent apps |
| Peak memory of a headless run of one small task | 24 MB in 1 process | 165 MB to 304 MB in 1 to 7 processes, for 4 agent command-line tools |
| 12 tasks at once | 33 MB in 1 process, done in 3.8 s | 3,289 MB in 17 processes, done in 7.5 s, for one of those tools |
| Prompt tokens for the small task | 7,433 | 60,044, for the same tool |

## Take the part you need

Each deployment is a set of parts, and none carries a part above it.

| You build | You take | Where |
|---|---|---|
| A program that calls a model | the model layer | `models/` |
| One agent, in memory | and the agent | `core/` |
| An agent inside your service, with Sessions that are kept | and the runtime, with the adapters you want | `runtime/`, `adapters/` |
| A Session for a person, hosted | and the harness | `harness/` |
| The desktop app | and the window | `apps/desktop/` |

## Modules

The repository holds nine Go modules, each on the newest stable Go. The first five are the libraries a program imports, and they are versioned together.

| Module | What it is | Entry doc |
|---|---|---|
| `models` | The model layer: the vocabulary, the wire APIs, the providers and their catalog | [docs/models/FEATURES.md](docs/models/FEATURES.md) |
| `.` | The agent (`core`) and the runtime (`runtime/record`, `runtime/compaction`, `runtime/store`, `runtime/profile`, `runtime/host`) | [docs/runtime/README.md](docs/runtime/README.md) |
| `adapters/http` | The HTTP and server-sent-event API over the host | [docs/runtime/specs/http.md](docs/runtime/specs/http.md) |
| `adapters/mcp` | An MCP server's tools as a tool set | [docs/runtime/specs/mcp.md](docs/runtime/specs/mcp.md) |
| `harness` | The harness, its Daemon and the headless command `gotato-run` | [docs/harness/README.md](docs/harness/README.md) |
| `apps/desktop` | The desktop app `gotato-desktop` | [apps/desktop/README.md](apps/desktop/README.md) |
| `bench/refservice` | The reference service the runtime's goals measure | [bench/refservice/README.md](bench/refservice/README.md) |
| `internal/cmd/gotato` | The maintainers' test CLI, with no contract | [internal/cmd/gotato/README.md](internal/cmd/gotato/README.md) |
| `eval` | The evaluation pipeline and its command `gotato-eval`, with no contract | [docs/harness/specs/eval.md](docs/harness/specs/eval.md) |

## Docs

| Doc | Answers |
|---|---|
| [ROADMAP.md](ROADMAP.md) | Where each commitment stands, what is next, and links into every product line |
| [docs/runtime/README.md](docs/runtime/README.md) | Gotato Runtime: install, architecture, specs, features, goals and decisions |
| [docs/harness/README.md](docs/harness/README.md) | The harness: how to run it, architecture, features, goals and decisions |
| [apps/desktop/README.md](apps/desktop/README.md) | Gotato Desktop: how to run it, design, features, goals and decisions |
| [AGENTS.md](AGENTS.md) | The engineering rules of the repository, for people and coding agents |
| [CONTRIBUTING.md](CONTRIBUTING.md) | How to contribute, the checks, and how a release is cut |
| [skills/gotato/SKILL.md](skills/gotato/SKILL.md) | A coding-agent skill for embedding Gotato Runtime in a Go project |

## License

Gotato is licensed under the [Apache License 2.0](LICENSE).
