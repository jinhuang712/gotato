# TODO

Open design discussions and ideas for `harness`. A task with a check lives in [ISSUES.md](ISSUES.md). An item says what exists today where that matters, what is open, and the next step. The design of the window is discussed in [apps/desktop/plan/TODO.md](../../../apps/desktop/plan/TODO.md).

## Open discussions (near-term)

The backend comes first.

### [P2][DISCUSSION] How the Context grows more slowly

- **Today**: a read returns at most 30 KiB or 2,000 lines, a command 16 KiB or 2,000 lines with the whole of a longer output in a file, the runtime keeps the first 8,000 bytes of a result it spills, and compaction shrinks a Context only after it has grown.
- **First reading (2026-12-02)**: 4 recorded Sessions of short tasks, 23 requests with one model, counted by the provider. A request starts near 2,900 tokens, the instruction and the tool specs. The 3 Sessions that used tools grew by 43,194 tokens, and 39,074 of them (90%) came in the requests that followed a `bash` or `read` result, at about 1 token per 2 bytes of result; one `bash` result of 18 KB added 8,692. That rate is the model's for every kind of text, not the output's: on 414 texts of the recorded runs `claude-haiku-5-5` counted 1 token for 2.25 bytes ([decision 065](../../runtime/plan/decisions/065-the-estimate-sizes-what-the-model-reads-and-the-provider-sizes-the-rest.md)). The reasoning of earlier Rounds added nothing the count shows.
- **Second reading (2026-12-03)**: in 3 runs of a task whose test run prints 3,362 lines, the model never read the saved output, neither with the read the cut names nor whole: each time it ran the command again behind a filter, which returned about 550 bytes.
- **Open**: what slows the growth from tool results, whether the same holds in daily work, where repeated reads and long Sessions appear, and what the model does with a cut output when the command cannot be run again cheaply.
- **Third reading (2026-12-03)**: one run of a task of 8 prompts, 35 requests with `claude-haiku-5-5`, read as a curve. The prompt grew from 2,648 to 31,271 tokens in a straight line, 842 tokens a request; 95% of the prompt tokens were read from the cache, and no request broke the cache; about a third of the growth came with Tool Results, by an estimate. No compaction came.
- **Next**: read the curves part by part, which `/eval/` draws since [F4.7: The Context by part](../../runtime/FEATURES.md#f47-the-context-by-part) was built on 2026-12-03, on a task long enough to compact, and on Sessions of daily work once there are some.
- **For**: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness), the metric `D3.C6` context bloat & redundant reads of [GOALS.md](GOALS.md#complete-40-metric-catalog).

### [P2][DISCUSSION] What the Scratchpad leaves open

- **Today**: a command finds its Session's Scratchpad in `GOTATO_SCRATCHPAD`, and the instruction names that variable, the same for every Session.
- **First reading (2026-12-03)**: in 3 runs of a task that converts 400 records, the model wrote its helper script into the Scratchpad each time, unasked, through a shell command and never through `write`; no file was left in the workspace. In 2 of 3 runs of another task it kept a second copy of a long output there.
- **Open, the list**: a `write` into the Scratchpad reports its path like any other, so a Client shows the file among the changed ones.
- **Open, the life**: a Session nobody deletes keeps its Scratchpad for good.
- **Open, the size**: nothing bounds what a Scratchpad holds, and a command that prints a saved output whole saves it a second time.
- **Next**: read in daily work how large a Scratchpad grows.
- **For**: [CP3.3](ROADMAP.md#cp33-tools--shared-sandbox), [F3.6: Scratchpad](../features/F3-tools.md#f36-scratchpad).

## Deferred discussions

Each waits for a measurement, for daily use, or for a concrete need.

### [P2][DISCUSSION] What bounds the shell tool

- **Today**: no tool is confined. `read`, `write` and `edit` take a path anywhere, and `bash` starts in the Workspace and runs any command, though its service is named Shared Sandbox. On 2026-12-03 the maintainer chose this for now: no sandbox, and as few parts as can be. `write` and `edit` lost their limit to the Workspace and the Scratchpad that day: it stopped nothing a command could not do, and it kept the Agent from configuration outside the Workspace.
- **Open**: what confines the tools, given that no dialog asks for approval and that a detached Run goes on with nobody watching it ([1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)).
- **Tried (2026-12-03)**: on macOS, a command started under `sandbox-exec` with a profile of one rule wrote inside one folder and could neither write nor delete outside it. Not known: the folders a build or a package manager must write to, and what does the same on Linux.
- **Waits for**: daily work on real projects, the first person other than the maintainer, or Runs that go on unwatched as a habit, whichever comes first.
- **For**: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent), [F3.4: Shell](../features/F3-tools.md#f34-shell).

### [P2][DISCUSSION] What shape the extension host takes

- **Open**: whether extensions in Go and declarative UI components compile into the harness, run as external MCP or service endpoints, or run as plugins.
- **Waits for**: daily work to show concrete extension shapes; it blocks [F7.2: Extensions in Go and UI boundaries](../features/F7-remote-and-extensions.md#f72-extensions-in-go-and-ui-boundaries).

### [P2][DISCUSSION] When the file store gives way to SQLite

- **Open**: when the Store Service swaps in a SQLite implementation of Gotato's `store` interfaces ([F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording)).
- **Waits for**: conversation search or listing latency to hurt.

## Ideas

### [P2][IDEA] The harness as a public Go SDK

- The harness is a Go module of its own with no promise about its API ([013](decisions/013-the-harness-is-a-module-of-its-own.md)); once its interfaces settle through daily work and a cloud deployment, give it a versioned contract.

### [P2][IDEA] Tasks that run on a schedule or on an event

- The Daemon's lease model leaves a slot for cron and event listeners, once daily work asks for unattended background agents.

### [P2][IDEA] Move a conversation between the desk and a server

- A desk Daemon and a server Daemon share the Record's format and the HTTP and SSE API, so a Session could move between a laptop and a remote node.

### [P2][IDEA] Agents that watch a conversation in the background

- An idle helper Session costs a goroutine and its metadata, so a watcher Agent could audit the Context's growth, check assumptions or summarize a long background task.
