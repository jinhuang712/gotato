# Features

The marks mean: ✅ built · 🚧 partial / built with a gap named beside it · ⬜ planned. A proof of concept built the first cut of 6 items, and the rest is planned.

---

## Summary

```text
Features
├── 🚧 F1: Conversation — a window to work in all day
│   ├── 🚧 F1.1: Streaming replies — Markdown and code as they arrive; offscreen-tested only, never run in a real window
│   ├── ⬜ F1.2: Selection and copy — any text in the conversation
│   ├── 🚧 F1.3: Composer — floating card with attachments, inline model/effort, context ring; offscreen-tested only
│   │   ├── 🚧 F1.3.1: Input methods — Chinese and other composed input; simulated input method only
│   │   ├── 🚧 F1.3.2: Several lines — a message longer than one line; offscreen-tested only, never run in a real window
│   │   └── ⬜ F1.3.3: Paste an image or a file — sent with the message
│   ├── ⬜ F1.4: Long conversations — 1,000 messages and more
│   ├── ⬜ F1.5: Tool calls — what the Agent did and what came back
│   ├── ⬜ F1.6: Control a Run in flight — change its course or end it
│   │   ├── ⬜ F1.6.1: Steer — a message taken at the next Turn
│   │   ├── ⬜ F1.6.2: Interrupt — a message taken at once
│   │   ├── ⬜ F1.6.3: Stop — end the Run
│   │   └── ⬜ F1.6.4: FollowUp (Queue) — wait until the current Run settles
│   └── ⬜ F1.7: Live progress — step checklist and objective activity inside the conversation window
├── ⬜ F2: Sessions, Client–Daemon, and Multi-Agent — conversations kept and memory governed automatically
│   ├── ⬜ F2.1: Workspaces — project scope for configuration; multi-Workspace sidebar trees deferred past v0.1
│   ├── ⬜ F2.2: Session list — conversation-only sidebar list with live lifecycle & activity state
│   ├── ⬜ F2.3: Session lifecycle, Detach, and zero-downtime upgrade — SSE after_seq resume and Safe-Point Daemon draining
│   ├── ⬜ F2.4: Local storage and crash recording — durable Record with honest SIGKILL interruption capture
│   ├── ⬜ F2.5: Automatic Set Aside — 30 min / cold prompt cache eviction and lease-based Daemon exit
│   ├── ⬜ F2.6: Many Sessions at once — concurrent goroutines sharing Sandbox, MCP Pool, and Orchestration
│   ├── ⬜ F2.7: A quick Session for a small job — started in one step
│   ├── ⬜ F2.8: Self-reporting sessions — code objective state plus agent semantic Title/Status/Progress
│   └── ⬜ F2.9: Multi-agent orchestration — flat-Session sub-agents, cross-session messaging, and Notice wakeups
├── ⬜ F3: Tools — minimal reliable capabilities in a shared sandbox
│   ├── ⬜ F3.1: Read a file
│   ├── ⬜ F3.2: Write and edit a file
│   ├── ⬜ F3.3: Protocol tools — update_session, load_skill, spawn_agent, send_message, read_agent
│   ├── ⬜ F3.4: Shell and shared sandbox — foreground/background commands (covers file & content search)
│   └── ⬜ F3.5: Shared MCP servers and resources — pooled connections with RCU connection draining
├── ⬜ F4: Configuration — RCU hot-swapped between Runs with zero reload
│   ├── 🚧 F4.1: Model and provider — which model answers; one provider, set by environment variables
│   ├── ⬜ F4.2: Skills — instructions loaded on demand via load_skill
│   ├── ⬜ F4.3: Rules — instructions every request carries
│   ├── ⬜ F4.4: Layers — Global, Workspace and Folder
│   ├── ⬜ F4.5: RCU hot reload at the next Run — atomic snapshot swap with connection draining
│   └── ⬜ F4.6: Settings view — 6 config pages for models, rules, skills, MCP, daemon, and appearance
├── ⬜ F5: Inspection — see what the model sees and what it costs
│   ├── ⬜ F5.1: What a request holds — 5 parts, breakpoints, and full Context Profile (S7)
│   ├── ⬜ F5.2: Compactions — what was taken out and what replaced it
│   ├── ⬜ F5.3: Usage and cost — tokens (incl. cache write) and money for each Turn
│   └── ⬜ F5.4: Session overview and progress — right Overview sidebar (context, files, skills, MCP, sub-agents, background tasks) and conversation-window progress
├── ⬜ F6: Headless command — the harness with no window
│   └── 🚧 F6.1: One prompt in and events out; no tools and no configuration yet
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
