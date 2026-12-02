# Features

The marks mean: ✅ built · 🚧 partial / built with a gap named beside it · ⬜ planned. A first cut of 41 of the tree's 48 entries is built and checked with fake models and offscreen tests. A live smoke test and a run of the real window, driven by a script while the screen was locked, worked small tasks with one real model on the Anthropic wire. No check covers what a person sees on a lit screen.

---

## Summary

```text
Features
├── 🚧 F1: Conversation — a window to work in all day
│   ├── 🚧 F1.1: Streaming replies — Markdown, code and thinking as they arrive; the real window streamed a real model's replies while a script drove it, and the frame interval on a lit screen is not measured
│   ├── 🚧 F1.2: Selection and copy — any text in the conversation; a right click copies a message, a reply as text or Markdown, a tool call's command, path or output, and quotes into the composer; the conversation copies and exports as Markdown; a selection across messages is not built
│   ├── 🚧 F1.3: Composer — floating card with inline model/effort and context ring; attachments are not built
│   │   ├── 🚧 F1.3.1: Input methods — Chinese and other composed input; simulated input method only
│   │   ├── 🚧 F1.3.2: Several lines — a message longer than one line; offscreen-tested only
│   │   └── ⬜ F1.3.3: Paste an image or a file — sent with the message
│   ├── 🚧 F1.4: Long conversations — only the messages in view are drawn, the view follows the end, and a pill jumps back to it; 1,000 messages not measured
│   ├── 🚧 F1.5: Tool calls — what the Agent did and what came back; a result cut into pages shows its first page only
│   ├── 🚧 F1.6: Control a Run in flight — change its course or end it; offscreen-tested only
│   │   ├── 🚧 F1.6.1: Steer — a message taken at the next Turn
│   │   ├── 🚧 F1.6.2: Interrupt — a message taken at once
│   │   ├── 🚧 F1.6.3: Stop — end the Run
│   │   └── 🚧 F1.6.4: FollowUp (Queue) — wait until the current Run settles; a queued message cannot be edited or taken back
│   └── 🚧 F1.7: Live progress — step checklist and objective activity inside the conversation window; offscreen-tested only
├── 🚧 F2: Sessions, Client–Daemon, and Multi-Agent — conversations kept and memory governed automatically
│   ├── 🚧 F2.1: Workspaces — a conversation works in the folder picked for it; multi-Workspace sidebar trees deferred past v0.1
│   ├── ✅ F2.2: Session list — conversation-only sidebar list with a mark on a running one; rename and delete from a row's menu, and a title the person gave is kept
│   ├── 🚧 F2.3: Session lifecycle, Detach, and zero-downtime upgrade — Detach and Reattach built, and the window brings a Daemon back when its Daemon dies; the upgrade beside a running Daemon is not
│   ├── ✅ F2.4: Local storage and crash recording — every Event is stored as it happens, and a tool call cut by a hard kill is shown as interrupted, which the Agent is told at the next message
│   ├── 🚧 F2.5: Automatic Set Aside — a Session leaves memory after 30 idle minutes and the Daemon ends with its last lease; not measured
│   ├── 🚧 F2.6: Many Sessions at once — concurrent goroutines sharing the Sandbox; no MCP Pool and no Orchestration yet
│   ├── ⬜ F2.7: A quick Session for a small job — started in one step
│   ├── 🚧 F2.8: Self-reporting sessions — Activity by code and Title/Status/Progress by the Agent; Lifecycle shows running or idle only
│   └── ⬜ F2.9: Multi-agent orchestration — flat-Session sub-agents, cross-session messaging, and Notice wakeups
├── 🚧 F3: Tools — minimal reliable capabilities in a shared sandbox
│   ├── 🚧 F3.1: Read a file — text with line windows; an image is refused
│   ├── ✅ F3.2: Write and edit a file
│   ├── 🚧 F3.3: Protocol tools — update_session and load_skill built; spawn_agent, send_message, read_agent are not
│   ├── 🚧 F3.4: Shell and shared sandbox — foreground and background commands; nothing confines a command
│   └── ⬜ F3.5: Shared MCP servers and resources — pooled connections with RCU connection draining
├── 🚧 F4: Configuration — RCU hot-swapped between Runs with zero reload
│   ├── 🚧 F4.1: Model and provider — a built-in catalog of providers and models on three wires, keys in `env`, choices in `models.json`, both also written from Settings; model and effort switch in the composer, and a reply may be as long as its model allows; only the Anthropic wire has run against a real model
│   ├── ✅ F4.2: Skills — instructions loaded on demand via load_skill
│   ├── ✅ F4.3: Rules — instructions every request carries
│   ├── 🚧 F4.4: Layers — Global and Workspace built; a Folder's rules are listed for the model to read, and how layers combine is open
│   ├── 🚧 F4.5: RCU hot reload at the next Run — rules and skills swap by snapshot; no MCP connections to drain yet
│   └── 🚧 F4.6: Settings view — 6 pages: Models connects a provider, picks the models to show and the default, and adds a provider of one's own; the others show what is on disk, with Open and Reveal, and the window's theme, text size and code wrap; no MCP page
├── 🚧 F5: Inspection — see what the model sees and what it costs
│   ├── 🚧 F5.1: What a request holds — the context ring with its panel, the 5 parts in Overview and in the Context view (S7), and a line when the last request could not reuse the cache; no preview of the messages the model sees
│   ├── 🚧 F5.2: Compactions — a line in the conversation and a list in the Context view, each with its tokens before and after; what it kept is not shown
│   ├── 🚧 F5.3: Usage and cost — tokens (incl. cache read and write), time to the first token, the cache rate and, with the catalog's rates and their tiers, money for each request and in total; a compaction's own usage is not counted
│   └── 🚧 F5.4: Session overview and progress — Overview shows context with cache rate and cost, changed files, files, skills and background tasks with Stop; no MCP servers and no sub-agents
├── 🚧 F6: Headless command — the harness with no window
│   └── 🚧 F6.1: One prompt in and events out — with the tools, rules and skills of the current directory; no flags yet
└── ⬜ F7: Remote and extensions — beyond one machine and one codebase
    ├── ⬜ F7.1: Local and remote Sessions in one window — unified HTTP + SSE Client–Daemon transport
    └── ⬜ F7.2: Extensions in Go and UI boundaries — Go extensions plus mid/long-term declarative UI extension boundaries
```

---

## Groups

7 groups:

- [F1: Conversation](features/F1-conversation.md)
- [F2: Sessions and Workspaces](features/F2-sessions-and-workspaces.md)
- [F3: Tools](features/F3-tools.md)
- [F4: Configuration](features/F4-configuration.md)
- [F5: Inspection](features/F5-inspection.md)
- [F6: Headless command](features/F6-headless-command.md)
- [F7: Remote and extensions](features/F7-remote-and-extensions.md)

---

## Not planned

7 things `apps/desktop` will not build in v0.1:

- **Tool approval**: A dialog before each tool call trains the person to click through it, so the person steers or stops a Run instead ([F1.6: Control a Run in flight](features/F1-conversation.md#f16-control-a-run-in-flight)).
- **A dedicated search tool**: File and content search runs through [F3.4: Shell](features/F3-tools.md#f34-shell) (`rg`, `fd`, `find`), keeping the built-in toolset minimal ([F3: Tools](features/F3-tools.md)).
- **Manual Done / Archived states in the sidebar**: Memory leaves automatically once caches cool ([F2.5: Idle Sessions leave memory](features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)); sidebar stays conversation-only.
- **A web page in the window**: Every part is native UI by [8. One zero-cgo binary and a native window](DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window).
- **A terminal UI**: It is a second interface to build and keep ([003: A headless command and no terminal UI](plan/decisions/003-a-headless-command-and-no-terminal-ui.md)).
- **A language server and a debugger**: They are products of their own, and editors already do both.
- **A hosted web evaluation platform**: A lightweight tiered CLI evaluation runner lives at `/eval/` ([GOALS.md](plan/GOALS.md)); no hosted web control plane is built ahead of daily use.
