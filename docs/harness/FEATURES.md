# Features

The marks mean: ✅ built · 🚧 partial / built with a gap named beside it · ⬜ planned. A first cut of 28 of the tree's 40 entries is built and checked with fake models. A live smoke test worked small tasks with one real model on the Anthropic wire. The features of the window are in [apps/desktop/FEATURES.md](../../apps/desktop/FEATURES.md).

---

## Summary

```text
Features
├── 🚧 F2: Sessions and Workspaces — conversations kept and memory governed automatically
│   ├── 🚧 F2.1: Workspaces — a conversation works in the folder picked for it, a local folder only
│   ├── ✅ F2.3: Session lifecycle, Detach, and zero-downtime upgrade — a Run outlives its window and an upgrade, a Client of one Daemon sees and drives the Runs of another, and a Client brings a Daemon back when its Daemon dies
│   ├── ✅ F2.4: Local storage and crash recording — every Event is stored as it happens, and a tool call cut by a hard kill is shown as interrupted, which the Agent is told at the next message
│   ├── ✅ F2.5: Idle Sessions leave memory — a Session leaves memory when its prompt cache ends and the Daemon ends with its last lease
│   ├── 🚧 F2.6: Many Sessions at once — concurrent goroutines sharing the Sandbox and the MCP servers; no Orchestration yet
│   ├── 🚧 F2.8: Self-reporting sessions — Activity by code and Title/Status/Progress by the Agent; Lifecycle shows running or idle only
│   ├── ⬜ F2.9: Multi-agent orchestration — flat-Session sub-agents, cross-session messaging, and Notice wakeups
│   ├── ✅ F2.10: Go back to an earlier message — the same Session goes on from before it, also past a compaction, and on from the end of a branch that was left
│   ├── ⬜ F2.11: Undo what the Agent changed — the files of a folder as they were before a Run; not designed
│   ├── ✅ F2.12: Fork a conversation — a second Session with a copy of the history, from before a message
│   ├── ✅ F2.13: Files handed over with a message — each named by a mark in the text, such as `[Image #1]`, and opened by the model from its path
│   ├── 🚧 F2.14: Named Workspaces — several folders bound together, with rules and skills that every conversation in it carries, changed by the person or the Agent; no plugins
│   └── 🚧 F2.16: Search the conversations — the titles, and what the person and the Agent said; words apart from each other are not found
├── 🚧 F3: Tools — minimal reliable capabilities in a shared sandbox
│   ├── ✅ F3.1: Read a file — text with line windows; an image, a PDF and an office file each have a feature of their own
│   ├── ✅ F3.2: Write and edit a file
│   ├── 🚧 F3.3: Protocol tools — update_session and load_skill built; spawn_agent, send_message, read_agent are not
│   ├── 🚧 F3.4: Shell — foreground and background commands; nothing confines a command
│   ├── 🚧 F3.5: MCP servers — the servers of `mcp.json`, one shared connection or process each, started on first use, with routes to list, add, turn off, check and remove them, to turn one tool off, and with an estimate of what each takes of the context; no real model has called one yet
│   ├── 🚧 F3.6: Scratchpad — a folder of a Session's own for its tools and for the Agent, gone with the Session; nothing bounds its size
│   ├── ✅ F3.7: View an image — an image to the model, converted, shrunk, cut and enlarged by the tool, with the fine detail a shrinking loses found and sent in the same call; a model that takes no image is told so
│   ├── ⬜ F3.8: Read and change a PDF — text, tables and pages; a form filled, pages merged or split
│   ├── ⬜ F3.9: Read and change a Word document — text with its structure; an edit keeps the formatting
│   ├── ⬜ F3.10: Read and change an Excel workbook — sheets, values and formulas; an edit keeps the formulas working
│   ├── ⬜ F3.11: Read and change a PowerPoint deck — slides and notes; a new slide in the deck's layout
│   └── ✅ F3.12: Search and read the web — `web_search` on two services that need no key or on one's own, and `web_fetch` for a page as Markdown
├── 🚧 F4: Configuration — RCU hot-swapped between Runs with zero reload
│   ├── 🚧 F4.1: Model and provider — a built-in catalog of providers and models on four wires, keys in `env`, choices in `models.json`, a ChatGPT plan signed in as the provider `chatgpt`, and a reply may be as long as its model allows; the chat-completions and Gemini wires have not run against a real model
│   ├── ✅ F4.2: Skills — instructions loaded on demand via load_skill
│   ├── ✅ F4.3: Rules — instructions every request carries
│   ├── ✅ F4.4: Layers — Global and Workspace rules add up, a Workspace skill replaces a Global one of its name, and a Folder's rules are listed for the model to read
│   ├── 🚧 F4.5: RCU hot reload at the next Run — rules and skills swap by snapshot, and a changed MCP server closes once the Runs that hold it end
│   └── 🚧 F4.7: A suggested size to compact at — the best balance of cost and compactions for the person's own work, worked out from their stored conversations; what more compactions cost in quality is not measured
├── ✅ F6: Headless command — the harness with no window
│   └── ✅ F6.1: One prompt in and events out — a Client of the Daemon with a contract: the answer as text or each event as JSON, a conversation kept and gone on with, flags for the model, and exit codes
└── ⬜ F7: Remote and extensions — beyond one machine and the built-in tools
    ├── ⬜ F7.1: Local and remote Sessions in one window — unified HTTP + SSE Client–Daemon transport
    ├── ⬜ F7.2: Extensions in Go and UI boundaries — Go extensions plus mid/long-term declarative UI extension boundaries
    └── ⬜ F7.3: The harness on a server — the same service as on a desk, with no window and no machine of one person assumed
```

---

## Groups

5 groups:

- [F2: Sessions and Workspaces](features/F2-sessions-and-workspaces.md)
- [F3: Tools](features/F3-tools.md)
- [F4: Configuration](features/F4-configuration.md)
- [F6: Headless command](features/F6-headless-command.md)
- [F7: Remote and extensions](features/F7-remote-and-extensions.md)

---

## Not planned

5 things the harness will not build in v0.1:

- **Tool approval**: A dialog before each tool call trains the person to click through it, so the person steers or stops a Run instead ([F1.6: Control a Run in flight](../../apps/desktop/features/F1-conversation.md#f16-control-a-run-in-flight)).
- **A dedicated tool to search files**: File and content search runs through [F3.4: Shell](features/F3-tools.md#f34-shell) with the system's own commands, keeping the built-in toolset minimal ([F3: Tools](features/F3-tools.md)).
- **A terminal UI**: It is a second interface to build and keep ([003: A headless command and no terminal UI](plan/decisions/003-a-headless-command-and-no-terminal-ui.md)).
- **A language server and a debugger**: They are products of their own, and editors already do both.
- **A hosted web evaluation platform**: A lightweight tiered CLI evaluation runner lives at `/eval/` ([GOALS.md](plan/GOALS.md)), and a hosted web control plane is a product of its own.
