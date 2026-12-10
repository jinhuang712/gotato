# AGENTS.md: how to work in Gotato

Gotato is a monorepo holding four aligned product lines: **the model layer** (the module `models`, which a program that calls a model takes alone), **Gotato Runtime** (a minimal, synchronous, Go-native agent runtime library: the root module with `core` and `runtime`, and `adapters/*`), **the harness** (the agent harness and its `gotato-run` command under `harness`, which carries no window and runs on a desk or on a server) and **Gotato Desktop** (the native desktop app under `apps/desktop`, a Client of the harness). This file is the single repository-wide rulebook for every coding agent and contributor.

Every runtime change passes the questions in *Keeping it small*; what fails them belongs to an application built on Gotato (the harness, `apps/desktop`) or to the service around it.

## Start here

When a window is new or was compacted, follow this fast path before touching anything:

1. Read this file (`AGENTS.md`).
2. Read [ROADMAP.md](ROADMAP.md) to see the monorepo dashboard, current status, and next priorities.
3. Open the product line you are working in and scan its planning docs:
   - **The model layer** (`docs/models/`): [FEATURES.md](docs/models/FEATURES.md) · [plan/ISSUES.md](docs/models/plan/ISSUES.md) · [specs/model.md](docs/models/specs/model.md)
   - **Gotato Runtime** (`docs/runtime/`): [plan/ROADMAP.md](docs/runtime/plan/ROADMAP.md) · [plan/ISSUES.md](docs/runtime/plan/ISSUES.md) · [plan/TODO.md](docs/runtime/plan/TODO.md)
   - **The harness** (`docs/harness/`): [plan/ROADMAP.md](docs/harness/plan/ROADMAP.md) · [plan/ISSUES.md](docs/harness/plan/ISSUES.md) · [plan/TODO.md](docs/harness/plan/TODO.md)
   - **Gotato Desktop** (`apps/desktop/`): [apps/desktop/AGENTS.md](apps/desktop/AGENTS.md) · [plan/ROADMAP.md](apps/desktop/plan/ROADMAP.md) · [plan/ISSUES.md](apps/desktop/plan/ISSUES.md) · [plan/TODO.md](apps/desktop/plan/TODO.md)
4. Before modifying any behavior, design, or API, read the reference document that owns it (`PROPOSAL.md`, `PHILOSOPHY.md`, `DESIGNS.md`, `GLOSSARY.md`, `FEATURES.md`, `plan/GOALS.md`, `specs/`, `plan/decisions/`) **in full in your own window**. Never hand a project document to a subagent to read or write; subagents may read the code.

## Unified documentation layout

Every product line (`docs/models/`, `docs/runtime/`, `docs/harness/` and `apps/desktop/`) uses the same symmetric structure so any session knows where every fact lives, and a product holds only the documents it has something to say in:

| Doc | Role |
|---|---|
| `PROPOSAL.md` | Why it exists, pains, wants, and what it refuses to become |
| `PHILOSOPHY.md` | The beliefs every change follows |
| `DESIGNS.md` | The guidelines every design must satisfy |
| `GLOSSARY.md` | One name per thing, and its name in code |
| `FEATURES.md` | What it does and plans to do, with status marks and *Not planned* (large groups may split into `features/`) |
| `plan/ROADMAP.md` | Current `Now & Next` focus and ordered checkpoints |
| `plan/ISSUES.md` | Concrete actionable work items: bugs, test gaps, baseline tasks, perf tasks |
| `plan/TODO.md` | Open design discussions (`OPEN` / `HALT`) and speculative `IDEA`s |
| `plan/GOALS.md` | Measurable objectives, benchmarks, comparisons, and constraints |
| `plan/decisions/` | Architecture decisions (`NNN-...md` + `README.md` index) |
| `specs/` | How each part works inside (for Runtime: `ARCHITECTURE.md` + component specs) |
| `CHANGELOG.md` | Release notes and breaking-change before/after entries |

### Status marks

All roadmaps, feature trees, issue lists, and goals use the same five marks:

| Mark | Means | Used in |
|---|---|---|
| `✅` | built, done, or met | `FEATURES`, `ROADMAP`, `ISSUES`, `GOALS` |
| `🚧` | partial / built with a gap named beside it | `FEATURES` |
| `🟨` | in progress | `ROADMAP` |
| `⬜` | planned, open, or not measured yet | `FEATURES`, `ROADMAP`, `ISSUES`, `GOALS` |
| `❌` | measured and not met | `GOALS` |

## Repository layout

The module root holds the monorepo entry docs and Go module files, and no Go code.

| Path | Holds |
|---|---|
| `README.md`, `ROADMAP.md`, `AGENTS.md`, `CONTRIBUTING.md` | Monorepo front page, master roadmap dashboard, unified rulebook, and contributing/release guide |
| `docs/runtime/` | Gotato Runtime docs: `README.md`, `PROPOSAL.md`, `PHILOSOPHY.md`, `DESIGNS.md`, `GLOSSARY.md`, `FEATURES.md`, `RUNBOOK.md`, `CHANGELOG.md`, `plan/` (`GOALS`, `ROADMAP`, `ISSUES`, `TODO`, `decisions/`), `specs/` |
| `docs/models/` | The model layer's docs: `FEATURES.md`, `CHANGELOG.md`, `plan/ISSUES.md` and `specs/model.md`; its guidelines, goals and decisions are among the runtime's |
| `docs/harness/` | The harness's docs, in the same layout: what the Daemon, the tools and the configuration do, with no window |
| `scripts/` | `check.sh` runs every check, `check-changed.sh` runs it on the modules a branch touched, `linux-check.sh` runs it in a Linux container, `cli-scenario.sh` smoke-runs the test CLI, `desktop-app.sh` builds Gotato Desktop as a macOS app, `desktop-catalog.sh` rebuilds the built-in catalog of models in `models/catalog`, `desktop-marks.py` builds the small font with the icons that stand in a message's text, `desktop-measure.sh` takes the app's measures, `desktop-frames.sh` reads the time between the frames of its real window on a lit screen, which needs the maintainer's leave, `desktop-compare.sh` reads its memory and time beside other agent tools, and `models-measure.sh` takes the model layer's measures: the size of a program that only calls a model, and the time of one call |
| `models/` | The model layer, a Go module of its own that imports nothing else of this repository: the vocabulary an agent and a model are written in (`models`: the Message, the Model and Tool interfaces, an error and its code, the reading of one reply), the bridge to a model over HTTP (`models/wire`), the catalog of providers (`models/catalog`), the building of a connection to one (`models/provider`), and a fake provider over HTTP for tests (`models/wiretest`) |
| `core/`, `core/ref/` | The agent: the Loop and the live Session, in memory, and the form of a reference |
| `runtime/record/`, `runtime/compaction/`, `runtime/store/`, `runtime/profile/`, `runtime/host/` | The runtime, which keeps a Session: its Record, its compaction and read-back, its saving, the definitions and the host (see *Hard architectural rules*) |
| `runtime/store/storetest/` | The Store contract suite |
| `internal/` | Shared packages (`text`, `hostlink`, `recordlink`), and our own test tools, which nobody outside the repository can import (`testkit`, `wireplay`, `reftasks`, `workload`, `layercheck`, `journaltest`, and `cmd/` with the test CLI `gotato`, `gotato-workload`, `gotato-weight`, and `gatewayconf`) |
| `adapters/http/`, `adapters/mcp/` | Adapters, each a Go module of its own |
| `harness/` | The harness, a Go module of its own that carries no window: the Daemon and the routes it serves (`harness/contract`), the Client of them (`harness/client`), what a Client shows of a Session (`harness/timeline`), a person's providers and keys (`harness/accounts`), the tools of a machine, and the headless command `gotato-run` |
| `bench/refservice/` | The reference service that Runtime `GOALS` measures, a Go module of its own |
| `apps/desktop/` | Gotato Desktop: the native window over the harness (`window`, `cmd/gotato-desktop`), and the product docs of the app, a Go module of its own |
| `eval/` | The evaluation pipeline, a Go module of its own and a test tool with no contract: the tasks, the adapter of the harness's headless command, the trace, the metrics and the command `gotato-eval` (`docs/harness/specs/eval.md`); its first part is built |
| `skills/` | Coding-agent skills shipped in the repo (`skills/gotato/SKILL.md`) |
| `notes/` | Work notes, ignored by Git and never committed |

There are nine Go modules: `models`, the root (`.`), `adapters/http`, `adapters/mcp`, `harness`, `internal/cmd/gotato`, `bench/refservice`, `apps/desktop`, and `eval`. CI checks each of them, and each needs the newest stable Go.

## While you work

- Before you change something, read the document that owns it, in full, in your own window.
- Track where the project stands by scanning [ROADMAP.md](ROADMAP.md) and the active product's `plan/ROADMAP.md`, `plan/ISSUES.md`, `plan/TODO.md`, and `plan/GOALS.md`.
- Never hand a document to a subagent to read or write. A subagent may read the code.
- Write a decision in the active product's `plan/decisions/` at once when a choice had another way open, may be undone later, and has a reason the code does not show.
- Record concrete actionable defects, test gaps, and tasks in `plan/ISSUES.md`, and open design discussions or ideas in `plan/TODO.md`.
- When the documents and the code disagree, tell the maintainer and let them decide.
- When a change is done, update `CHANGELOG.md` and the feature's status in `FEATURES.md` (and `features/` if split) in the same change.
- When an issue or todo is handled, mark it done or remove/update it in `plan/ISSUES.md` / `plan/TODO.md` in the same change.
- After a change, check only what it touched against the rules, with `scripts/check.sh` on the modules it touched.
- Check goals and live benchmarks according to *Evaluation tiers and trigger policy* below (never run expensive live suites for a small change). Before landing, `gotato-eval changed` (in `eval/cmd/gotato-eval`) plays the tasks the change moves, named by `--task` or chosen from the files the branch touched, on its base and on the change, 3 trials a side, and prints the two side by side; commit the two runs it records in `eval/runs/` with the change.
- When the maintainer stops you, stop at once, with every agent you started and every agent those started.

## Hard architectural rules

### Agents and sessions

- **Never introduce `sub-agent`, `ChildAgent`, `SupervisorAgent`, `WorkerAgent` or any role as a Gotato runtime type.** There are only agents, and roles are application composition.
- **Keep Agent identity flat.** Roles, hierarchy and lineage belong to applications and live in `Session.Metadata`.
- **Keep Agent, Session, Transcript and Context separate.** An Agent is a definition, a Session runs it and commits to its Transcript, and the model receives the output of a `ContextBuilder` (the Context), a built value apart from the full history. In code the Agent is `profile.AgentProfile`, the live Session is `core.Session` and its Record is `record.Record`; [docs/runtime/GLOSSARY.md](docs/runtime/GLOSSARY.md) maps every term.
- **Keep Session generic.** Task graphs, project state, worktrees and product workflow live in `Metadata`.
- **Keep Context as model-view construction,** built from the Transcript on every Turn.
- **Preserve `context.Context` cancellation** through every model call, tool call, storage call and stream.

### Units by deployment

- **Six units, each usable without the ones above it** ([decision 063](docs/runtime/plan/decisions/063-the-tree-is-cut-by-units-and-the-model-layer-stands-alone.md)): the model layer (`models`), the agent (`core`), the runtime (`runtime/...`), the adapters (`adapters/...`), the harness (`harness`) and the desktop app (`apps/desktop`).
- **The model layer serves any program that calls a model.** `models` is a Go module that imports nothing else of this repository, so a program takes it alone, as a gateway to models.
- **The agent is one agent at its smallest.** `core` runs in memory and keeps nothing: it does no reads and no writes.
- **The runtime keeps a Session, and runs under any harness.** It imports no harness, and what a harness needs from it is a public call on `host.Runner`.
- **The runtime knows no tool adapter.** An MCP server, a sandbox, a remote environment and a default list of tools belong to an adapter or to the harness.
- **The harness runs under any UI.** A Client reaches the Daemon through the Daemon's routes, which `harness/contract` names, and the module carries no window.
- **The test kit is ours.** `internal/testkit` is imported by the tests of this repository and by no shipped package, and nobody outside can import it.
- **Each deployment is a set of units.** A model call takes `models`; an agent used once adds `core`; an agent embedded in a service adds the runtime; a hosted Session adds the harness; the desktop app adds the window. A change that makes a lower one carry a higher one fails a test: `models/boundary_test.go`, `core/layering_test.go`, `harness/boundary_test.go` or `apps/desktop/boundary_test.go`.

### Library first

- **Preserve library-first use.** A small `main` must be able to build an agent with a model of a few lines and run it in-process, with server, daemon and database all optional.
- **Keep the service on top.** `host` and `adapters/http` turn the runtime into a service by composing it, and Agent semantics stay in the runtime.
- **Keep adapters outside the core.** `adapters/http` is the HTTP API over `host`, and `adapters/mcp` supplies an MCP server's tools as a `ToolSet`. Each is a Go module of its own with a `replace` to the root, and no core or runtime package imports one.
- **Keep applications on top.** The harness and `apps/desktop` sit above the runtime, each in a Go module of its own. They import the root module (and any adapters they use) through `replace`, nothing imports the desktop app, and `harness/boundary_test.go` and `apps/desktop/boundary_test.go` keep them from importing `internal/`, apart from the test kit in a test file.
- **UI lives in applications.** The runtime library and the harness have no human-facing surface of their own, so widgets, TUIs and desktop state live in applications such as `apps/desktop`.
- **The CLI is our test tool, not a deliverable.** `internal/cmd/gotato` is a thin client of the packages, and a Go module of its own because `serve` needs `adapters/http`. It carries no runtime logic, so a behavior it needs goes into a package first. It promises no contract: its flags, JSON fields and exit codes are not versioned.
- **Prefer ordinary Go** over framework machinery: option functions, interfaces, channels and `context.Context`.

### Packages and layers

- **Keep the package layout.** The module root holds no Go code, and `core/layering_test.go` fails when a `.go` file appears there.
- **Name a directory as its package,** and let its path say which unit it belongs to. No import then needs an alias, except `adapters/http`, whose package is named `http` like `net/http`: a program that imports both imports it as `httpapi "github.com/jinhuang712/gotato/adapters/http"`.
- **Put a test-helper package next to what it tests,** like `net/http/httptest`: `runtime/store/storetest` beside `store`, `models/wiretest` beside `models/wire`.
- **Keep dependencies layered** ([decision 010](docs/runtime/plan/decisions/010-gotato-is-a-light-library-with-a-versioned-contract.md), [decision 050](docs/runtime/plan/decisions/050-each-package-is-one-layer-named-for-its-job.md)). Each package is one layer named for its job and imports only the layers below it, in the order [docs/runtime/specs/ARCHITECTURE.md](docs/runtime/specs/ARCHITECTURE.md#the-layers) gives.
- **Keep the core small.** `models` imports only the standard library. `core` imports only the standard library, `models`, `core/ref` and the shared packages of `internal/`, so code reads `core.NewSession` and `models.Message`. Neither imports a package that reads or writes.
- **Keep `store` and `record` one way.** `store` imports `record`, never the reverse, because the Record does not know how it is saved.
- **Keep `compaction` and `record` one way.** `compaction` imports `record`, never the reverse, because the Record stores a Segment and does not know how one is decided, built or read back.
- **Keep `profile` between `host` and `store`.** It holds the AgentProfiles and TaskSpecs a host registers, and imports no `host`.
- **Keep the model bridge and the adapters beside the layers.** `models/wire`, `models/catalog`, `models/provider` and the adapters import down, and no layer imports them.
- **Keep the layering test passing.** `core/layering_test.go` enforces all of this and holds the allowed imports.
- **`internal/` holds two kinds of package.** The shared ones (`internal/text`, `internal/hostlink`, `internal/recordlink`) import the standard library only, and any shipped package may import them. Our test tools (`internal/testkit`, `internal/wireplay`, `internal/reftasks`, `internal/workload`, `internal/layercheck`, `internal/journaltest` and `internal/cmd/...`) are imported by no shipped package.
- **Prefer the standard library.** Add a dependency only after checking that the standard library or a smaller solution falls short. The module `models` depends on nothing. The root module depends only on `models` and on `gopkg.in/yaml.v3`, which `internal/cmd/gatewayconf` (the test tools' gateway file) uses and no shipped package imports.

## Keeping it small

[Guideline 5: Keep subtracting](docs/runtime/DESIGNS.md#5-keep-subtracting) measures weight in what a user learns and depends on: terms, exported names, settings, modules and footprint, not lines. Ask these questions of a feature, an exported name or a setting, when you add it and when you review it. Ask them in order, and the first yes gives the verdict.

| # | Ask | If yes |
|---|---|---|
| 1 | Can a Go service that embeds an agent work without it? | Delete it, or leave it to the application |
| 2 | Does the service around Gotato already do this job? | Leave it to the service, and keep only the Extension |
| 3 | Do only some users need it, and can they build it on the public API? | Move it out of the core, into an adapter, an example, or an application |
| 4 | Does another mechanism already do the same job? | Merge the two |
| 5 | Is it used only by tests or by one caller inside Gotato? | Unexport it |
| 6 | Is it a setting with no stated reason, or one nobody changes? | Remove the setting and fix the default in code |

When no answer is yes, it stays, and the last question is whether it can do its job with fewer terms, names or settings; if it can, shrink it. A verdict is one of keep, shrink, unexport, move out or delete, and one that changes the contract follows *Breaking changes*.

A name that stays exported has one of three reasons ([decision 059](docs/runtime/plan/decisions/059-a-name-is-exported-for-one-of-three-reasons.md)): it is an Extension or a value an Extension is given, a user calls it to run or host an Agent, or it is data a user reads. A name with none of the three is unexported, and one that only another layer of Gotato calls goes through `internal/hostlink`.

## Naming

Exported names follow one set of rules, so a reader can guess a name before looking it up. They follow the standard library where it has a habit, and [docs/runtime/GLOSSARY.md](docs/runtime/GLOSSARY.md) for what a thing is called.

| Rule | Example |
|---|---|
| American spelling, in Go names and in wire strings alike | `canceled`, as in `context.Canceled` |
| One verb per action, the glossary's | a Run is stopped with `Abort` |
| An error code is `Code…` of type `ErrorCode`; a sentinel error is `Err…` and carries a code; a code's name matches its string | `models.CodeBusy` is `"busy"`; `host.ErrBusy` has it |
| A type or method is named as the glossary names the thing | a method that returns a `record.Record` is called `Record` |
| A constant is prefixed with the name of its type | `RunStatusRunning`, `ToolEffectRead` |
| A struct of settings is a `Config` or a `Policy`, never `Options`; a function type that configures is an `Option`, prefixed when a package has two | `CompactPolicy`, `store.WriterOption` |
| `Load` reads from a store or a path, `Parse` from bytes, `From…` builds from a value in memory | `gatewayconf.Load(path)`, `record.FromDocument(doc)` |
| A boolean method is the adjective with no `Is`; a noun keeps `Is`, as the standard library does | `Retryable()`, `IsCheckpoint()` |
| An Event type is a past participle; a stream piece is a `…Delta`, and `ToolProgress` is the one other noun | `RunStarted`, `TextDelta` |
| A package's main type is built by a bare `New` | `host.New`, `wire.New` |
| A package's sentinel errors live in its `errors.go`, in one `var` block, and its error codes there too; `core/errors_test.go` fails when one is declared elsewhere | `host.ErrBusy` and `host.CodeNotWriter` in `runtime/host/errors.go`, `models.CodeBusy` in `models/errors.go` |
| A package's Extensions, the interfaces and function types a team implements to extend Gotato, are declared in its `extensions.go`; `core/extensions_test.go` lists the exported interfaces and function types that are not one, each with a reason | `store.Records` in `runtime/store/extensions.go`, `core.TurnStopper` in `core/extensions.go` |
| A type that Gotato ships as an implementation of an Extension says so in its own file, with a declaration the compiler checks; `gotato-weight` then counts its methods of that Extension as implementations and not as calls | `var _ core.Transcript = (*Record)(nil)` in `runtime/record/record.go` |
| A package's Event types are declared in its `events.go`, and their kinds there or in `eventkinds.go`; `core/events_test.go` fails when one is declared elsewhere | `core.RunStarted` in `core/events.go`, `host.RunRejected` in `runtime/host/events.go` |
| Every exported name has a doc comment that starts with its name, which the linter checks | `// RunStarted is published when a Run starts.` |
| A field that holds a count names its unit: `Tokens`, `Messages` or `Bytes` | `TailTokens`, `KeepMessages`, `TokensBefore` |
| The reason an Event happened is a `…Why` type and the JSON field `why`; the reason a thing stopped or was asked for is a `…Reason` | `ClaimWhy`, `CompactionWhy`; `StopReason`, `CompactReason` |
| `With…` is an Option, or a function that returns a modified copy of its value, as the standard library's `Request.WithContext` does | `WithModel`; `ModelRecap.WithAgentModel` |
| A name read with its package says what it is; a bare noun that does not (`Block`) takes the noun it belongs to | `core.ContextBlock` |

## Development workflow

1. **Inspect before editing.** Read the package, its tests and the relevant `FEATURES.md` row you are about to change.
2. **Run the focused tests first,** such as `go test ./runtime/record/... ./runtime/store/...`.
3. **Run the full checks with `scripts/check.sh`.** It runs gofmt on the tracked `.go` files outside `notes/`, then `go build`, `go vet`, `go test -race` and `golangci-lint` (config in `.golangci.yml`, 0 issues) in each module, and exits 1 if any step fails. Give it module paths, such as `scripts/check.sh adapters/http`, to check only those; the root is `.`.
4. **Choose the modules by what you touched.** `scripts/check-changed.sh` makes this choice from the files a branch changed, and `-n` prints it.

   | You touched | Run |
   |---|---|
   | Anything in the module `models` | `models`, and every other module, since each builds on it |
   | Anything in the root module (`core`, `runtime`, `internal`) | `.` |
   | `host`, or a type the HTTP API uses (`host.Runner`, `record.Info`) | `adapters/http` too |
   | `ToolSet`, `Tool` or `ToolResult` | `adapters/mcp` too |
   | `adapters/mcp` | `harness` and `apps/desktop` too, since the harness gives its Sessions the tools of MCP servers through it |
   | The CLI, or a package it drives | `internal/cmd/gotato` too |
   | The reference service, or a package it embeds | `bench/refservice` too |
   | `core`, `runtime` or `adapters/http` changes, or the harness itself | `harness` too |
   | The harness, or `apps/desktop` itself | `apps/desktop` too |
   | `models`, `core`, or `eval` itself | `eval` too |

   The script skips lint, with a note, when `golangci-lint` is missing or was built with an older Go than the module targets. CI runs the same script on each module, and there a skipped lint fails the run.
5. **Add regression tests for behavior changes.** A bug fix ships with a test that fails before the fix.
6. **Use fake and replay models** (`testkit.FakeModel`, `testkit.ReplayModel` in `internal/testkit`) for deterministic tests. Never make a unit test depend on a network provider or a credential. Use a fake only where a real model cannot run: a unit test, CI, or a failure a real model cannot be made to produce. A claim that something works rests on a run with a real model, and no fake-model test is added where such a run shows the same.
7. **Use CLI integration tests** (`internal/cmd/gotato/cli_test.go`) as one way to test runtime behavior end to end, and assert on JSON, not on prose.
8. **Update the documents when public behavior changes:** package doc comments, the product line's `FEATURES.md` status mark, `README.md` examples, and `CHANGELOG.md` (*Unreleased*, with a before and after note for breaks).
9. **Keep the CLI honest.** Update its tests and `internal/cmd/gotato/README.md` with it, and add no `CHANGELOG.md` entry for it, since it promises no contract.
10. **Tag every guard.** A guard is code that exists only for a failure: a check, a recover, a fence, a retry or a fixed public text. Put a tag and its reason in the comment above it, in one line and with no history ("fixed in", "bug 12"): `// [SECURITY] a client cannot make the handler read a body past the cap.` The tag says what the guard protects, from this closed list:

    | Tag | Protects |
    |---|---|
    | `[SECURITY]` | A secret, a credential, an authorization decision or a public text |
    | `[DATA-LOSS]` | A Record, a Message or a result that would be lost or read wrong; the order of a durable write |
    | `[OWNERSHIP]` | One writer per Session across Instances (Claim, epoch, release) |
    | `[LIVENESS]` | A hang, a leak, unbounded growth or a stuck state (goroutine, lock, queue, Claim) |
    | `[CONCURRENCY]` | A lock order, a "caller holds X", or a check and its change in one step |
    | `[FAILURE-CLASS]` | Why an error is, or is not, NotRun or Retryable |
    | `[CONTRACT]` | Behavior that a document, the Store suite or a serialized name requires |
    | `[EXTENSION]` | Code that looks unused but is an intended Extension, event, metric or introspection |
    | `[WORKAROUND]` | A deliberate duplicate or detour; the comment says when it can go |
    | `[LIMITATION]` | A known gap left on purpose; the comment says why |
    | `[IMPORTANT]` | Only when no other tag fits; the comment says what breaks if it changes |

    A guard with no tag is a candidate for deletion in review, and a tag whose reason no longer holds is stale. A change adds a guard only with a failing test that a supported use can trigger, and it reuses or replaces an existing mechanism before it adds a second one.

### Evaluation tiers and trigger policy

Evaluations across Runtime, Desktop/Harness, and baseline CLIs follow the 4-tier authorization table in [docs/harness/plan/GOALS.md](docs/harness/plan/GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers):

| Tier | Scope & cost | Who triggers & when |
|---|---|---|
| **Tier 0** | `$0` deterministic checks (`scripts/check.sh`, fake-model SSE reattach, RCU, an upgrade in the middle of a Run, `SIGKILL` recovery, IME & frame probes) | **Mandatory** in CI and on every change |
| **Tier 1** | A change against its base (`gotato-eval changed`, the tasks it moves × 3 trials a side, a few cents), capped by `--max-cost` | **Agent-autonomous** after prompt, tool, context, or compaction edits, and reported |
| **Tier 2** | Runs beyond one change: a new baseline, a suite against a baseline, `--variant` ablations | **Agent proposes** with cost/time estimate; **maintainer approves** (or checkpoint gate) |
| **Tier 3** | Full task set × `pass^3` × multiple models × baseline CLIs × real-model crash recovery | **Maintainer-initiated only** / milestone release gate |

## Deterministic testing toolkit

The package `testkit` is `internal/testkit`: every module of this repository imports it in its tests, and nobody outside can.

| Need | Use |
|---|---|
| a model that answers a scripted sequence | `testkit.FakeModel` |
| a model that replays recorded `ModelEvent`s and fails when exhausted | `testkit.ReplayModel` |
| a model that answers from the request (shared by agents, racy input order) | `testkit.FuncModel` with `testkit.ToolResults` / `testkit.UserText` |
| a tool that returns a fixed result and records calls | `testkit.FakeTool` |
| prove a `store.Records`, `store.Liveness`, `store.Lister` or `store.Definitions` adapter keeps its contract | `storetest.RunRecords`, `RunLiveness`, `RunLister`, `RunDefinitions` in `runtime/store/storetest` |
| capture every Event of a live Session or a Subscription in order | `testkit.RecordEvents(session)` right after `core.NewSession`, or `testkit.RecordSubscription(sub)`; read `Events()`, `Kinds()`, `OfKind(kind)` |
| a pre-populated Session Record | `testkit.NewRecord("q", "a", ...)` |
| a provider's wire API and its quirks over HTTP: a refusal as too long (before output and mid-stream), a cut stream, cached tokens, a reasoning replay, a mid-conversation `system` or `developer` message, a slow reply | `wiretest.New()` in `models/wiretest` behind `httptest.NewServer`; quirks by `[quirk:name]` in the last user text; `g.Requests()` records every request; in the module `models`, `go run ./wiretest/cmd/fakemodel` serves it on a port |
| the echo and demo models used by the CLI and the reference service | `testkit.EchoModel`, `testkit.DemoModel`, `testkit.DemoEchoTool()` |
| the reference workload's tasks, with their fake models and checks | `reftasks.ReferenceTasks()` in `internal/reftasks`; `reftasks.ToolSearchTask()` is the one whose tools load, with `Task.Options` for its ToolSets and `reftasks.WithLoadedToolsOf` to copy a history with its loads; `reftasks.LongSession(reftasks.LongSessionConfig{Turns, PerRun, ResultBytes, Window, Recap})` builds a Session that compacts and merges, and `LongSessionTask()` is the 2,000-Turn task of [O4: A long Session stays within its window](docs/runtime/plan/GOALS.md#o4-a-long-session-stays-within-its-window-), played only when named |
| play tasks through a Runner and measure them ([docs/runtime/plan/GOALS.md](docs/runtime/plan/GOALS.md)) | `workload.Run` in `internal/workload`; `go run ./internal/cmd/gotato-workload` prints the report |

## CLI scenario loop

`scripts/cli-scenario.sh` is a smoke run of the test tool, to see the packages work end to end. It builds the CLI into `bin/`, creates a Session, runs a prompt with the demo model, reads the Events, inspects the Context and compacts it, and needs `jq`. Every step must exit 0, and each JSON step must print valid JSON. The exit codes of the tool are in `internal/cmd/gotato/README.md`.

## Definition of done

A change is not complete until:

- `scripts/check.sh` passes for every module the change touched;
- the affected behavior has actually been exercised, by a test or by a CLI scenario whose JSON you inspected;
- the documents reflect the new state: the product line's `FEATURES.md` mark, `CHANGELOG.md`, package docs, and `README.md` when it is user-visible;
- the commit follows *Git flow* below.

Do not report work as complete when a test fails or a step was skipped. Say so explicitly.

## Editing the project documents

When the maintainer points out a change to a document, re-read the whole document before editing, and do so before any edit, even of one word. A wrong word or row usually comes from an idea that appears in other places too. Find every place the idea appears and rewrite them together, so the document stays consistent. Do not patch only the spot the maintainer pointed at.

When writing or rewriting a project document:

- **Give every fact one home.** Put it in the document that owns it, and let another document say less about it. When a fact changes, update its summaries in the same change.
- **Use the product line's `GLOSSARY.md` terms.** One name per thing, and explain a term the first time a reader meets it.
- **Keep the tone calm, pragmatic and narrative.** State Gotato's own stance ("we consider …"), and never claim what other people or teams want or do.
- **Name no organization.** Say "you", "your", "the team" or "the service". Examples stay generic, with no real organization's names or internal details.
- **Use plain words, not slogans.** Bold a stance line only when the maintainer said it.
- **Put the answer first.** Open a long document so a reader sees the whole of it at a glance, with a TL;DR outline or the few points the document is built around, and then write freely. `FEATURES.md` opens with its Summary tree of every group and feature, and each new feature takes the next number in its group.
- **Explain in a short paragraph,** written as one block. Put separate points in a list, one sentence to a bullet, and never stack sentences line by line.
- **Use tables and diagrams** where they read better than prose, and introduce each with a sentence that says what it shows.
- **Hold no code chunk.** A command longer than two lines belongs in a script in `scripts/`, and the document names the script. A formula, a tree or a short command is fine.
- **Write an ID with its name,** such as "T4: A short skill". Make every reference to a document, a goal, a feature or a guideline a Markdown link wherever the table in *Where a document may link* allows it.
- **List the items instead of giving a range,** and prefer a number to an adjective, with its source or left open.
- **Write dates as `YYYY-MM-DD`.** Keep status marks out of headings, so the links to them stay stable.
- **Check a claim before you write it.** Check a behavior claim by running it or mark it "not yet verified", and treat a goal as met only with a measurement or the maintainer's own report.
- **Quote only where the quote does real work,** and check every quote word for word against the original.
- **Never describe Gotato by another project's name** ("X-like", "the Go version of X").
- **In `PROPOSAL.md`,** the pain points come before the shift, and *What we want* describes needs without answering the pains one by one. The proposal is a pitch.
- **Link other documents as Markdown links:** [PHILOSOPHY.md](docs/runtime/PHILOSOPHY.md).
- **Send concrete bugs/tasks to `plan/ISSUES.md` and open discussions/ideas to `plan/TODO.md`**, so the work can stop at any time.

### Where a document may link

A link points to what the document rests on, and a reference that the table allows is a link.

| Document | May link to |
|---|---|
| `PHILOSOPHY.md` and `CHANGELOG.md` | nothing |
| `PROPOSAL.md` | rarely anything |
| `DESIGNS.md` | a few to `PHILOSOPHY.md`, and down to its decisions and specs |
| `FEATURES.md` (and `features/*.md`) | the guidelines it rests on, a stance of `PHILOSOPHY.md` only where it forces a feature, and down to its specs and decisions |
| `plan/GOALS.md`, `plan/ROADMAP.md`, `plan/ISSUES.md`, `plan/TODO.md` | each other, `FEATURES.md` and `DESIGNS.md`; a goal up to the wants of `PROPOSAL.md` it serves; a checkpoint down to the features/issues it delivers |
| `specs/` | up to the document they serve, and down to their decisions |
| `plan/decisions/` | up to the document they serve, never beside them |
| Root `README.md` / `ROADMAP.md` | top-level docs and product-line entry points (`docs/models/`, `docs/runtime/`, `docs/harness/`, `apps/desktop/`, `examples/`, `bench/`, `internal/cmd/gotato/`, `skills/`) |
| Product `README.md` | every document of that product once in *Docs* |
| `AGENTS.md` | `ROADMAP.md`, product `AGENTS.md`, and the docs in its fast-path read order |

## Git flow

A lightweight Git policy for human contributors and coding agents. It is deliberately not an enterprise process.

### Guidelines

1. **Preserve history.** Never reinitialize the repository, rewrite shared history or force-push `main`.
2. **Never destroy user work.** No `git reset --hard`, `git checkout -- .`, `git clean -f` or stash drop on a working tree you did not create. If the tree holds changes you did not make, leave them alone and mention the collision in your report.
3. **Keep branches small and focused.** One concern per branch, and land often.
4. **Make one conceptual change per commit** when practical. A commit should build and pass tests on its own.
5. **Test before commit and before merge,** with `scripts/check.sh` on every module you touched.
6. **Let the documents travel with public changes.** A commit that changes an exported API, an event kind or a JSON field updates the relevant documents and the `FEATURES.md` mark in the same commit or the same branch.
7. **Put no AI, model or tool attribution in commit authorship.** No `Co-Authored-By` for a model or tool unless the maintainer asks for it.

### Branches

`main` is the integration branch and must always build and pass tests. A branch name is `<type>/<short-topic>`, where the type is one of `feat`, `fix`, `refactor`, `docs`, `test` or `chore`, as in `feat/session-file-store` or `fix/event-subscription-leak`.

### Commits

A subject is conventional, in the imperative mood and under about 72 characters, as `<type>: <what changed>` with the same types as a branch.

| Type | Example |
|---|---|
| `feat` | `feat: add file-backed session store` |
| `fix` | `fix: stop leaking a goroutine per event subscription` |
| `refactor` | `refactor: route agent commits through Transcript` |
| `docs` | `docs: mark the file store as done in FEATURES.md` |
| `test` | `test: cover context window strategy boundaries` |
| `chore` | `chore: add CI workflow` |

A body is optional but welcome when the why is not obvious from the diff. Name the goal or feature (`O6`, `F4.6`) when a commit exists to satisfy one.

### Landing a branch

- Land a branch by rebasing it on `main` and fast-forwarding `main` to it, so `main` stays a straight line with no merge commits.
- Rebase only a branch of your own that nobody else has pulled, and never rewrite shared history.
- Resolve conflicts locally and run `scripts/check.sh` again after the resolution.
- Landing runs `scripts/check-changed.sh` through `.claude/wt.json`: `scripts/check.sh` on the modules the branch touched and on every module built on them, so a red check lands nothing. A change of documents alone touches no module, unless a test names the document.
- Squash only your own noise commits ("wip", "fix typo") before opening a PR, and keep the meaningful history.

### Breaking changes

A breaking change to the public Go API, the HTTP contract or the event kinds must:

1. be called out in the commit subject with a `!` or in a `BREAKING CHANGE:` body line;
2. add or update an entry under *Unreleased* in [docs/runtime/CHANGELOG.md](docs/runtime/CHANGELOG.md), or in [docs/models/CHANGELOG.md](docs/models/CHANGELOG.md) for the module `models`, with a before and after note;
3. prefer a deprecation period: keep the old symbol with a `// Deprecated:` comment for at least one release when the cost is low, and say in the entry when it goes.

### Generated files and notes

- Do not commit build output, coverage files, `go.work` or local credentials (see `.gitignore`; `gateway.yaml` is ignored on purpose).
- Work notes (inventories, decision logs, research, drafts) go in `notes/` at the repository root, which `.gitignore` ignores. They are never committed and no project document links to them, so a document records only the result.

### Before committing

1. Run `git status --short` and check that only your intended files are staged.
2. Run `scripts/check.sh` on the modules you touched, and see it pass.
3. Check that the documents are updated: the active product's `FEATURES.md` mark, `CHANGELOG.md`, `plan/ROADMAP.md`, `plan/ISSUES.md`, `plan/TODO.md`, package docs, and `README.md`.
