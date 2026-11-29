# Features

The marks mean: ✅ built · 🚧 built with a gap named beside it · ❔ claimed and not yet run · ⬜ planned. A proof of concept built the first cut of 6 items, and the rest is planned.

---

## Summary

```
Features
├── ⬜ F1: Conversation — a window to work in all day
│   ├── ❔ F1.1: Streaming replies — Markdown and code as they arrive; never run in a real window
│   ├── ⬜ F1.2: Selection and copy — any text in the conversation
│   ├── ❔ F1.3: Composer — where the person writes; never run in a real window
│   │   ├── ❔ F1.3.1: Input methods — Chinese and other composed input; tried with a simulated input method only
│   │   ├── ❔ F1.3.2: Several lines — a message longer than one line; never run in a real window
│   │   └── ⬜ F1.3.3: Paste an image or a file — sent with the message
│   ├── ⬜ F1.4: Long conversations — 1,000 messages and more
│   ├── ⬜ F1.5: Tool calls — what the Agent did and what came back
│   └── ⬜ F1.6: Control a Run in flight — change its course or end it
│       ├── ⬜ F1.6.1: Steer — a message taken at the next Turn
│       ├── ⬜ F1.6.2: Interrupt — a message taken at once
│       └── ⬜ F1.6.3: Stop — end the Run
├── ⬜ F2: Sessions and Workspaces — conversations kept and memory let go
│   ├── ⬜ F2.1: Workspaces — the project directories Gotato Desktop works in
│   ├── ⬜ F2.2: Session list — the conversations of a Workspace
│   ├── ⬜ F2.3: Open, Done and Archived — what a conversation means to the person
│   ├── ⬜ F2.4: Local storage — every step saved on disk
│   ├── ⬜ F2.5: Idle Sessions leave memory — and come back when opened
│   ├── ⬜ F2.6: Many Sessions at once — side by side in one process
│   └── ⬜ F2.7: A quick Session for a small job — started in one step
├── ⬜ F3: Tools — what the Agent can do
│   ├── ⬜ F3.1: Read a file
│   ├── ⬜ F3.2: Write and edit a file
│   ├── ⬜ F3.3: Search — file names and file contents
│   ├── ⬜ F3.4: Shell — run a command
│   └── ⬜ F3.5: MCP servers — tools from outside
├── ⬜ F4: Configuration — changed on disk and picked up by itself
│   ├── 🚧 F4.1: Model and provider — which model answers; one provider, set by environment variables
│   ├── ⬜ F4.2: Skills — instructions the model loads when it needs them
│   ├── ⬜ F4.3: Rules — instructions every request carries
│   ├── ⬜ F4.4: Layers — Global, Workspace and Folder
│   └── ⬜ F4.5: Changes at the next Run — with no reload
├── ⬜ F5: Inspection — see what the model sees
│   ├── ⬜ F5.1: What a request holds — its parts and their size
│   ├── ⬜ F5.2: Compactions — what was taken out and what replaced it
│   └── ⬜ F5.3: Usage and cost — tokens and money for each Turn
├── ⬜ F6: Headless command — the harness with no window
│   └── 🚧 F6.1: One prompt in and events out; no tools and no configuration yet
└── ⬜ F7: Remote and extensions — beyond one machine and one codebase
    ├── ⬜ F7.1: Local and remote Sessions in one window
    └── ⬜ F7.2: Extensions in Go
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

6 things `apps/desktop` will not build:

- **Tool approval**: A dialog before each tool call trains the person to click through it, so the person steers or stops a Run instead ([F1.6: Control a Run in flight](features/F1-conversation.md#f16-control-a-run-in-flight)).
- **A web page in the window**: Every part is native UI by [2. One binary and a native window](DESIGNS.md#2-one-binary-and-a-native-window).
- **A terminal UI**: It is a second interface to build and keep ([003: A headless command and no terminal UI](specs/decisions/003-a-headless-command-and-no-terminal-ui.md)).
- **A language server and a debugger**: They are products of their own, and editors already do both.
- **A change of tools inside a Run**: It breaks [4. Configuration changes between Runs](DESIGNS.md#4-configuration-changes-between-runs).
- **An evaluation platform**: A small set of tasks with checks is enough to judge a checkpoint.
