# Tools

An agent acts through tools, and a service may have hundreds of them: your own functions, and every tool of every MCP server it connects. Each tool definition is read on every request, and each can do harm. Gotato decides which tools the model sees, loads them one by one so the request stays small and the cache stays warm, and runs each call so that its result is written whole or not at all. This spec follows one thread through the layers of the [map](ARCHITECTURE.md): the core holds the registry, the search and the calls, and `record` holds the read-back tools. The MCP adapter has a spec of its own, `mcp.md`. A size or a count named here without its number is a constant of `core` or `record`, and its doc comment is its home.

## TL;DR
- A Tool declares an Effect, and the Agent's cap hides every Tool above it, so the model never plans around a tool it may not use.
- A ToolSet is a source; a Tool is the unit of loading. The model finds tools in a catalog and loads only what it uses, and every load is a fact of the Record.
- A call is checked, run and committed in a fixed order. A big result is spilled to the Record and read back in pages.

## What the model is shown

Every tool passes the same gates before it reaches a request; a tool that fails one is simply absent.

```text
 WithTools, ToolSource ───────────────────────────┐
 ToolSet, installed active ──┐                    ├─▶ Effect cap ─▶ visible tools ─▶ request
 ToolSet, listed or folded ──┴─▶ Effect cap ─▶ filter ─▶ index of search_tools
                                                         (loaded ones join the visible tools)

 Effect:  read  <  write_local  <  write_external  <  destructive      (no Effect counts as destructive)
```

Only the Agent sets the cap. A Session can lower what it offers with a filter or switch a tool off, and a TaskSpec may set a lower cap, but nothing can raise it. A tool above the cap is in no request, no inspected Context and no search index, and a model that calls its name anyway gets a failed result and the Run goes on. `search_tools` and `read_result` declare `read`, so every cap keeps them. With no cap, every tool runs.

## The catalog and the three installs

A ToolSet is installed in one of three ways, and the mode sets how much of it the model reads.

```text
 install            description of search_tools shows              tools in the request
 active             (nothing)                                       all of them, always
 listed (default)   crm — Customer records                          only the loaded ones
                      crm.find, crm.update, crm.export
 folded             crm — Customer records (214 tools; pass         only the loaded ones
                      toolset="crm" to list them)
```

The catalog is the description of the one discovery tool, `search_tools`, and its bytes do not change while tools load. ToolSets resolve at the start of every Run, never inside one, so the catalog is the same on every request of a Run. A ToolSet that fails, or returns one bad tool, is shown as unavailable and skipped whole, and the Run goes on. A ToolSet's tools are named `<set>.<tool>`, and the namespace is the ToolSet's, so every name the model calls means one tool.

## A load

A tool becomes visible once the Tool Result that loads it commits, and the Record says so in the same write.

```text
 Model                    Loop                         Record
   │ search_tools(names|queries|toolset)                    │
   │ ───────────────────▶ │ pick the tools (the top of a query load,
   │                      │   the next ones are listed only; a name loads exactly)
   │                      │ result: "Loaded: crm.find ..."  │
   │                      │ ── Tool Result + tool_loaded ─▶ │  one write
   │                      │ committed: the tool is visible  │
   │ next Turn sees crm.find in its tools                   │
   │ crm.export called while not loaded: the call does NOT run,
   │   it is loaded now, the result says "call it again"    │
```

Only two results load a tool: a `search_tools` result, and the refusal of a call to a tool that was not loaded. A load is a fact (`tool_loaded`), so any Instance that loads the Record offers the same tools, and a Fork carries them. A loaded tool stays until a compaction, which keeps the tools called in the Segment it closes or in the kept tail and unloads the rest. A team can plug in its own `ToolSearcher`.

## Loading and the cache

The tool list comes before the Transcript, so a change to it makes the provider read everything after it again.

```text
 list form (chat completions)          native form (Responses, Anthropic)
 ┌ base tools ──────────┐              ┌ base tools ──────────┐   same bytes
 │ search_tools         │              │ search_tools         │   on every
 │ crm.find   (loaded)  │ ◀ grows      │ crm.export  deferred │   request
 └──────────────────────┘ at a load    │ crm.find    deferred │
                                       │ crm.update  deferred │
                                       └──────────────────────┘
                                       a load = a reference in the Tool Result
```

In the list form a load adds a tool, so the next request pays one cache read after the tools. In the native form a load only shows up as a reference in the history. The core stays wire-agnostic: it hands the model bridge the visible tools, the loaded IDs and the tools still to load, and the bridge lays them out.

## MCP as a ToolSet

One MCP server is one ToolSet, and its tools are `<server>.<tool>`. To the core it is a ToolSet like any other: resolved at the start of a Run, behind the same cap, catalog and checks. The adapter is in `mcp.md`.

## One call, start to commit

Calls are checked in source order, run in groups, and committed in source order.

```text
 preflight (source order)      run                        commit (source order)
 1 find the tool               5 ToolStarted, flush       8 Post-tool extensions
 2 arguments valid JSON        6 run the group; a            9 spill if the text is over a page
 3 arguments fit the schema      Sequential tool is alone;  10 Tool Result Message
 4 Pre-tool extension may        the rest run in parallel   11 tool_result_committed (+ tool_loaded)
   block                         up to a bound; ToolEnded      in one flush
 a failure at 1-4 = a failed     as each ends               a load becomes visible as its result commits
 result the model can read
```

A call the model got wrong becomes a failed result with the reason, and the next Turn can correct it. A foreign error from a tool becomes "tool failed" with a code, since it may carry a host or a secret. A call that passes its deadline fails with `deadline_exceeded`, says its outcome is unknown, and the Run goes on. On cancel, a call that had started is recorded as canceled with `executed: true`, because it may have done its work, and its result says whether a request, a time limit or the caller ended it. Every call gets a result, even when the Run ends first, because a provider refuses a request that has a call without one.

## A big result

A result over one page is written to the Record as an Entry of its own, and the Context keeps a preview.

```text
 Tool returns 412 KiB ─▶ Record:  tool_result_spilled (full body)   ◀── written first
                      └▶ Message: a preview + [Result cut: 13 pages, read_result(ref="result:call_9a2", page=1)]
 Turn N+1: model ─ read_result(ref, page=2) ─▶ one page of the body, "More: ... page=3"
```

The body is written before the Message that points to it, so a crash between the two leaves an Entry nobody points to and nothing worse. The Message is small and written once, so the bytes already sent do not change. Only text is spilled, and only with a `ReadBack` installed over a Record that keeps Entries, because a ref with no reader would leave the model a result it cannot open.

The `ReadBack` is a `ToolSource` that also says its page size. That one number is the spill threshold, the pages the preview counts and the page of `read_result` and `read_segment`, so they cannot disagree. The tools' IDs, paging, escaping and wording are fixed, since a Segment already written names them; a team replaces where the originals are read from, the page size, or the whole `ReadBack`. The service offers `read_result` by the Agent's configuration, not by the tools left after the Effect cap, so the tool list does not change from Turn to Turn.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guidelines [a request only grows at its end](../DESIGNS.md#2-a-request-only-grows-at-its-end), [stay inside the boundary](../DESIGNS.md#6-stay-inside-the-boundary) and [what an Agent may do is read from its definition](../DESIGNS.md#7-what-an-agent-may-do-is-read-from-its-definition), [F6: Tools](../FEATURES.md#f6-tools), and decisions [005: No approval system](../plan/decisions/005-no-approval-system.md), [014: The cap hides tools](../plan/decisions/014-the-effect-cap-hides-tools-above-it.md), [015: Only the Agent sets the cap](../plan/decisions/015-only-the-agent-sets-the-effect-cap.md), [039: Tools load from a catalog](../plan/decisions/039-tools-load-one-by-one-from-a-catalog.md), [040: Large results are spilled](../plan/decisions/040-a-large-tool-result-is-spilled-and-read-in-pages.md) and [041: A bash is another project](../plan/decisions/041-a-read-only-bash-for-large-results-is-another-project.md).
