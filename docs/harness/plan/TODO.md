# TODO

Open design discussions and ideas for `harness`. A task with a check lives in [ISSUES.md](ISSUES.md). An item says what exists today where that matters, what is open, and the next step. The design of the window is discussed in [apps/desktop/plan/TODO.md](../../../apps/desktop/plan/TODO.md).

## Open discussions (near-term)

The backend comes first.

### [P2][DISCUSSION] How the Context grows more slowly

- **Today**: a read returns at most 30 KiB or 2,000 lines, a command 16 KiB or 2,000 lines with the whole of a longer output in a file, the runtime keeps the first 8,000 bytes of a result it spills, and compaction shrinks a Context only after it has grown.
- **First reading (2026-12-02)**: 4 recorded Sessions of short tasks, 23 requests with one model, counted by the provider. A request starts near 2,900 tokens, the instruction and the tool specs. The 3 Sessions that used tools grew by 43,194 tokens, and 39,074 of them (90%) came in the requests that followed a `bash` or `read` result, at about 1 token per 2 bytes of result; one `bash` result of 18 KB added 8,692. That rate is the model's for every kind of text, not the output's: on 414 texts of the recorded runs `claude-haiku-5-5` counted 1 token for 2.25 bytes ([F4.7: The Context by part](../../runtime/FEATURES.md#f47-the-context-by-part)). The reasoning of earlier Rounds added nothing the count shows.
- **Second reading (2026-12-03)**: in 3 runs of a task whose test run prints 3,362 lines, the model never read the saved output, neither with the read the cut names nor whole: each time it ran the command again behind a filter, which returned about 550 bytes.
- **Open**: what slows the growth from tool results, whether the same holds in real Sessions, where repeated reads and long Sessions appear, and what the model does with a cut output when the command cannot be run again cheaply.
- **Third reading (2026-12-03)**: one run of a task of 8 prompts, 35 requests with `claude-haiku-5-5`, read as a curve. The prompt grew from 2,648 to 31,271 tokens in a straight line, 842 tokens a request; 95% of the prompt tokens were read from the cache, and no request broke the cache; about a third of the growth came with Tool Results, by an estimate. No compaction came.
- **Next**: read the curves part by part, which `/eval/` draws since [F4.7: The Context by part](../../runtime/FEATURES.md#f47-the-context-by-part) was built on 2026-12-03, on a task long enough to compact, and on Sessions of daily work once there are some.
- **For**: the first change of the Context, in the harness or in the runtime's CP10: Compaction and the Context; the metric `D3.C6` context bloat & redundant reads of [GOALS.md](GOALS.md#complete-40-metric-catalog).

### [P2][DISCUSSION] What the Scratchpad leaves open

- **Today**: a command finds its Session's Scratchpad in `GOTATO_SCRATCHPAD`, and the instruction names that variable, the same for every Session.
- **First reading (2026-12-03)**: in 3 runs of a task that converts 400 records, the model wrote its helper script into the Scratchpad each time, unasked, through a shell command and never through `write`; no file was left in the workspace. In 2 of 3 runs of another task it kept a second copy of a long output there.
- **Open, the list**: a `write` into the Scratchpad reports its path like any other, so a Client shows the file among the changed ones.
- **Open, the life**: a Session nobody deletes keeps its Scratchpad for good.
- **Open, the size**: nothing bounds what a Scratchpad holds, and a command that prints a saved output whole saves it a second time.
- **Next**: read in real Sessions how large a Scratchpad grows.
- **For**: [CP5: Tools](ROADMAP.md#cp5-tools), [F3.6: Scratchpad](../features/F3-tools.md#f36-scratchpad).

### [P2][DISCUSSION] Which shell the shell tool runs on Windows

- **Today**: the tool runs `bash -c` when it finds `bash` on the PATH, and `sh -c` otherwise. Windows has neither of its own. Git for Windows brings a `bash.exe`, whose folder its installer does not put on the PATH by default (not yet verified here); and where WSL is installed, the `bash.exe` of the system folder is on the PATH and runs the command in Linux, where the person's folder has another path. The tool is named `bash`, and the instruction names `rg`, `fd` and `find` for a search.
- **Open**: which shell runs a command on Windows (Git Bash where it is installed, PowerShell, or `cmd`), what the tool's name and the instruction tell the model then, and what a person without Git gets.
- **Next**: the maintainer chooses; then the tests of the shell tool run on Windows in CI, and one of them ends a command's process tree there.
- **For**: [CP7: Platforms](ROADMAP.md#cp7-platforms), [F3.4: Shell](../features/F3-tools.md#f34-shell).

### [P2][DISCUSSION] How view is designed

- **Decided (2026-12-04)**: an image is the job of a tool of its own, `view`, so `read` returns text alone, a model that takes no image can be given no `view`, and the tool can do the work on an image that a model would otherwise script. The image goes inside the tool's result and stays in the Context until a compaction turns it into a line, since a placeholder put in its place sooner would break the cache from there on. Every wire carries an image in a tool result, and the estimate counts an image by its pixels.
- **Decided (2026-12-04), what it takes**: a path; a `region` in the image's own pixels, to see one part in full detail; and a `tiles` switch, which sends an overview and the image cut into pieces in full detail, each with its place, for an image whose every part matters. The model chooses: for a phone photo of 4,032 by 3,024 pixels, an overview and one region cost about 3,300 tokens in two calls, and an overview and 6 tiles about 18,700 in one call, with no place to work out.
- **Decided (2026-12-04), the order**: a part is cut first, and what is still over the model's limit is then shrunk to it. The result says the image's size, the part and the scale it was sent at, so the model sees that it was shrunk and where to cut next.
- **Decided (2026-12-04), the limit**: the longest edge a model takes is a fact of the model, as its window is: the catalog gives it where it is known, a team's configuration overrides it, and an unknown model takes 1,568 pixels and 1.15 megapixels. A model shrinks an image over its limit itself, which would make the estimate and the scale the result reports wrong; the Claude models take 2,576 pixels and 3.75 megapixels or 1,568 and 1.15, by model, as counting the tokens of growing images showed on 2026-12-04, and the catalog carries them.
- **Decided (2026-12-04), which model is given `view`**: one that takes images. The catalog keeps whether a model does from its source, which marks it for every model, a third of them taking text alone; a model the catalog does not know takes none until a team's configuration says it does. A model that takes no image fails on every request once an image is in its Context, so a missing tool costs less than a guess.
- **Decided (2026-12-04), a change of model (the maintainer's reasoning)**: a change of model loses the cache whole, so the first request to the new model builds the Context for what that model takes, and every request after it writes the same bytes. A model that takes no image is offered no `view`, and each image in the Context reaches it as one line with the image's path; the Record keeps the image, so a model that takes images sees it again. The same line carries an image the person hands to such a model. Not yet verified: that every wire accepts a call of a tool no longer offered in the history.
- **Decided (2026-12-04), what it does unasked**: it turns a photo upright by its EXIF orientation, which the standard library's decoders ignore; it sends no metadata, so a photo's location stays on the machine, and drops a JPEG's metadata without encoding its pixels anew; and it converts HEIC with the system's own tool, `sips` on macOS, or refuses with how to convert where there is none.
- **Decided (2026-12-04), one image a call**: `view` takes one path; the model views several images by asking for several calls in one reply, which the runtime answers in one Turn ([F6.4: Tools in parallel](../../runtime/FEATURES.md#f64-tools-in-parallel)), each with its own region or tiles, and an image that cannot be read fails alone.
- **Chosen with the design**: neighbouring tiles share a band a tenth of a tile wide, so a line of text an edge cuts is whole in one of them. The result's text gives the path, the image's size and format, the part, and the size and scale it was sent at, and with tiles the place of each tile in the image's own pixels. The task of `/eval/` that measures it is an image whose small print in one corner holds a number the answer must name, which an overview alone cannot read.
- **Tried (2026-12-04)**: an image of 3,000 by 1,000 pixels, shrunk to 2,000 by 666, went to `claude-haiku-5-5` inside a tool result; it named the three colors in order, and the estimate of 1,797 tokens was within 2% of what the provider counted.
- **Open**: what the window shows of a viewed image, which waits for the window's turn.
- **Before `view` lands**: [PHILOSOPHY.md](../PHILOSOPHY.md) names four environment primitives, and [PROPOSAL.md](../PROPOSAL.md) says the four handle the images a person hands over; `view` makes a fifth, and the maintainer rewrites those lines.
- **For**: [CP5: Tools](ROADMAP.md#cp5-tools), [F3.7: View an image](../features/F3-tools.md#f37-view-an-image).

## Deferred discussions

Each waits for a measurement or for the checkpoint that takes it.

### [P2][DISCUSSION] What bounds the shell tool

- **Today**: no tool is confined. `read`, `write` and `edit` take a path anywhere, and `bash` starts in the Workspace and runs any command, though its service is named Shared Sandbox. On 2026-12-03 the maintainer chose this for now: no sandbox, and as few parts as can be. `write` and `edit` lost their limit to the Workspace and the Scratchpad that day: it stopped nothing a command could not do, and it kept the Agent from configuration outside the Workspace.
- **Open**: what confines the tools, or gives a way back after a Run, such as undoing what it changed, given that no dialog asks for approval and that a detached Run goes on with nobody watching it ([1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)).
- **Tried (2026-12-03)**: on macOS, a command started under `sandbox-exec` with a profile of one rule wrote inside one folder and could neither write nor delete outside it. Not known: the folders a build or a package manager must write to, and what does the same on Linux.
- **Read (2026-12-04)**: in the source of four agent tools, two confine what a command writes and undo nothing: the Codex CLI starts read-only, and writes to the project and `/tmp` once a project is trusted, under `sandbox-exec` on macOS and bubblewrap on Linux; Anthropic's sandbox-runtime writes nowhere and reaches no network by default, by the same means. opencode confines nothing and undoes the files of each step from a snapshot in a Git repository of its own, for a project in Git alone. pi does neither. None keeps a list of dangerous commands, and with nobody to ask, a command out of bounds fails.
- **Waits for**: [CP8: Servers and remote Sessions](ROADMAP.md#cp8-servers-and-remote-sessions), since a Run there goes on with nobody watching it; on 2026-12-04 the maintainer judged the harness not yet at the stage of a sandbox.
- **For**: [CP8: Servers and remote Sessions](ROADMAP.md#cp8-servers-and-remote-sessions), [F3.4: Shell](../features/F3-tools.md#f34-shell).

### [P2][DISCUSSION] What shape the extension host takes

- **Today**: the harness's services and tools are compiled into the Daemon, and rules and skills swap by snapshot at the next Run ([F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)). The runtime's MCP adapter can hand a Session an MCP server's tools as a ToolSet, but the harness connects no MCP server yet, and nothing starts or stops an extension on demand.
- **Direction under discussion (2026-12-03)**: an extension, an MCP server among them, is a service of the harness like its six, so hot reload, activation and deactivation on demand come from the mechanisms the Daemon already has, with no new one. The table shows each mechanism and what it gives an extension.

  | Mechanism | Today | For an extension |
  |---|---|---|
  | The registry's snapshot | rules and skills swap at the next Run | an extension declared there reloads at the next Run |
  | A start on first use | a Client starts the Daemon when no socket answers | the first Run that uses an extension starts it |
  | The end with the last lease | the Daemon exits when no lease is left | an extension no Run holds stops after a grace period |
  | The drain | an old Daemon drains its Runs to a Safe Point | an old version serves its Runs to their end, then stops |
  | One contract, any place | the services run in-process on a desk and over the network on a server | an extension of ours compiles in, another's runs as a process of its own, and on a server either is a network service |

- **One process per extension**: every Session shares it, as the MCP Pool shares a server ([F3.5: MCP servers](../features/F3-tools.md#f35-mcp-servers)), so the cost grows with the extensions and not with the Sessions.
- **Why a process for an extension of someone else**: only a process can be stopped with all its memory returned to the system, and fail without the Daemon.
- **Reading (2026-12-03)**: the same small extension loaded 10 times in four ways, on one Mac with Go 1.27.4, one run each. The table shows what each costs.

  | Way | The first | Each more | Once all are stopped |
  |---|---|---|---|
  | A Go process over stdio | 5.3 MB; 2.7 ms to its first reply | 5.3 MB | all returned to the system |
  | WebAssembly under `wazero` v1.12.0, the guest built by Go (1.8 MB) | 34 MB; 299 ms to compile | 2.3 MB | 57 MB still held, against 9.5 MB idle |
  | Go source under the `yaegi` v0.16.3 interpreter | 3.9 MB; 2.8 ms | 1.8 MB | 38.9 MB still held, and a goroutine it started still runs |
  | Go's `plugin` package | not measured: a plugin "is only initialized once, and cannot be closed", and it must be built with the program's exact toolchain and dependencies | | |

- **Beside it**: an idle Node process holds 42 to 44 MB and an idle Bun process 12 MB, the cost of one process per extension in a harness written in TypeScript; the two such harnesses read on 2026-12-03 load their extensions into their own process instead. A WebAssembly guest built by a smaller compiler such as TinyGo may cost much less, not yet measured, and the worth of WebAssembly is its sandbox, an extension reaching only what the host gives it, more than its memory.
- **The hooks of the runtime**: the table shows which of the runtime's Extensions a process could serve, by how the Loop calls them.

  | Extension | Called | From a process |
  |---|---|---|
  | `ToolSource` | per tool call | as MCP already does |
  | an `EventSource` subscriber | per Event, without waiting | as the Events' stream already does |
  | `PreToolUse`, `PostToolUse` | per tool call, waited on | one more round trip per call, its time not yet measured |
  | `ContextBuilder`, `ContextTransformer` | every Turn, waited on | possible, though a change to the prompt's prefix breaks the cache |

- **Open**: the contract of a hook the Loop waits on, since tools have MCP and Events have their stream and nothing yet carries `PreToolUse` between processes; and whether extensions in Go and declarative UI components take this shape.
- **Waits for**: [CP9: MCP servers and hot reload](ROADMAP.md#cp9-mcp-servers-and-hot-reload) for an MCP server, and [CP10: Extensions](ROADMAP.md#cp10-extensions) for an extension; it blocks [F7.2: Extensions in Go and UI boundaries](../features/F7-remote-and-extensions.md#f72-extensions-in-go-and-ui-boundaries), and the MCP Pool of [F3.5: MCP servers](../features/F3-tools.md#f35-mcp-servers) takes the start on first use and the end with the last lease when it is built.

### [P2][DISCUSSION] When the file store gives way to SQLite

- **Open**: when the Store Service swaps in a SQLite implementation of Gotato's `store` interfaces ([F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording)).
- **Waits for**: conversation search or listing latency to hurt.

## Ideas

### [P2][IDEA] The harness as a public Go SDK

- The harness is a Go module of its own with no promise about its API ([013](decisions/013-the-harness-is-a-module-of-its-own.md)); once its interfaces settle through the window, the headless command and a server, give it a versioned contract.

### [P2][IDEA] Tasks that run on a schedule or on an event

- The Daemon's lease model leaves a slot for cron and event listeners, once a person or a team asks for an agent that runs unattended.

### [P2][IDEA] Move a conversation between the desk and a server

- A desk Daemon and a server Daemon share the Record's format and the HTTP and SSE API, so a Session could move between a laptop and a remote node.

### [P2][IDEA] Agents that watch a conversation in the background

- An idle helper Session costs a goroutine and its metadata, so a watcher Agent could audit the Context's growth, check assumptions or summarize a long background task.

### [P2][IDEA] Read a large file or an image in a fork

- **Why (the maintainer, 2026-12-04)**: an image is mostly read for what it tells and used once, and the whole of it carries little the Session needs later. A fork shares the Session's prefix, so it reads the image with the Context from the cache, and hands back a conclusion; the Session keeps a line and goes on, its Context unfilled and its cache whole.
- **Today**: `read` returns an image into the Session itself, and a compaction turns an old image into a line of text ([F3.1: Read a file](../features/F3-tools.md#f31-read-a-file)); `spawn_agent` is not built.
- **Open**: what tells the model that a fork is worth it, since the model chooses; an image that is the work itself, such as a screenshot to compare or a page to rebuild, stays in the Session. A lighter way, a `read` that asks the model a question with the prefix and returns text alone, would make a tool call a model, and is not preferred.
- **For**: [CP11: Many agents](ROADMAP.md#cp11-many-agents), [F3.3: Protocol tools](../features/F3-tools.md#f33-protocol-tools).
