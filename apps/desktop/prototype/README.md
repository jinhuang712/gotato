# Prototypes

This directory holds static wireframes of the window, one subject per file, used to compare and lock native UI layouts before `window/` is built under [UIUX.md](../specs/UIUX.md).

> [!IMPORTANT]
> Nothing in `prototype/` is ever imported, bundled, or loaded in a webview by `cmd/gotato-desktop` ([002: Native UI with no webview](../plan/decisions/002-the-window-is-native-ui-with-no-webview-to-fall-back-on.md)). Prototypes are strictly design references.

## Layout

30 SVG files sit in 5 folders, and `index.html` shows them all side by side when opened in a browser.

```text
prototype/
├── index.html    every page side by side
├── screens/      12 files, one screen per file (S1–S7; S6 has one file per Settings page)
├── parts/        5 files, one component or group of components per file, in every state it has
├── menus/        3 files: the OS menu bar, the popovers, the right-click menus
├── states/       7 files, one state machine per file
└── layout/       3 files: the Light theme, the Dark theme, the 3 widths
```

## Pages

Each table lists the files of one folder. A page is one of two kinds: a `wireframe` is a screen or a part to build, and a `direction` shows where the design is heading and locks nothing, until [Which screens the UI spec locks for the first release](../plan/TODO.md#p2discussion-which-screens-the-ui-spec-locks-for-the-first-release) is settled.

### Screens

| File | Shows | Covers | Checkpoint | Kind |
|---|---|---|---|---|
| [screens/s1-empty-session.svg](screens/s1-empty-session.svg) | S1 Empty session | the zero-message view and the composer | `CP2` | wireframe |
| [screens/s2-conversation.svg](screens/s2-conversation.svg) | S2 Conversation shell | the reading column, Markdown, selection, composer | `CP2` | wireframe |
| [screens/s3-active-run.svg](screens/s3-active-run.svg) | S3 Active Run and queues | the whole conversation pane while a Run is in flight | `CP4.3` | wireframe |
| [screens/s4-workbench.svg](screens/s4-workbench.svg) | S4 Workbench with Overview | the 3 panes and the 7 sections of `OverviewSidebar` | `CP4.2, CP4.4` | wireframe |
| [screens/s5-quick-session.svg](screens/s5-quick-session.svg) | S5 Quick Session launcher | `QuickSessionLauncher` over the conversation | `CP4.2` | wireframe |
| [screens/s6-settings-appearance.svg](screens/s6-settings-appearance.svg) | S6 Settings · Appearance & Shortcuts | theme, sizes and the 17 shortcuts | `CP4.2` | direction |
| [screens/s6-settings-daemon.svg](screens/s6-settings-daemon.svg) | S6 Settings · Daemon & Storage | PID, socket, store, `Set Aside`, the 5 kinds of lease | `CP4.2` | direction |
| [screens/s6-settings-mcp.svg](screens/s6-settings-mcp.svg) | S6 Settings · MCP Servers & Resources | pooled servers, their status and who reads them | `CP4.2` | direction |
| [screens/s6-settings-models.svg](screens/s6-settings-models.svg) | S6 Settings · Models & Providers | default model, endpoint, key source, quick list, price | `CP4.2` | direction |
| [screens/s6-settings-rules.svg](screens/s6-settings-rules.svg) | S6 Settings · Rules & Instructions | the Global, Workspace and Folder cascade | `CP4.2` | direction |
| [screens/s6-settings-skills.svg](screens/s6-settings-skills.svg) | S6 Settings · Skills (SKILL.md) | skills by layer, with summary and body size | `CP4.2` | direction |
| [screens/s7-context-profile.svg](screens/s7-context-profile.svg) | S7 Context Profile | occupancy, prefix hash, the 5 parts, usage and cost, Compactions, wire stack preview | `CP4.4` | direction |

### Parts

| File | Shows | Covers | Checkpoint | Kind |
|---|---|---|---|---|
| [parts/composer.svg](parts/composer.svg) | ComposerInput | its 6 states | `CP2, CP4.3` | wireframe |
| [parts/progress-view.svg](parts/progress-view.svg) | ProgressView | active, blocked, reconciled, settled | `CP4.3` | wireframe |
| [parts/queue-and-send-menu.svg](parts/queue-and-send-menu.svg) | QueueBar, RunControls and SendModeMenu | queued, full, dropped, chip actions, idle and active controls | `CP4.3` | wireframe |
| [parts/stream-notices.svg](parts/stream-notices.svg) | Stream notices | `ThinkingBlock`, `CutOffReplyNotice`, `NoticeCard`, `CompactionDivider`, `RunStatusNotice` | `CP2, CP4` | wireframe |
| [parts/tool-call-card.svg](parts/tool-call-card.svg) | ToolCallCard | collapsed, expanded, failed, spilled, running | `CP4.3` | wireframe |

### Menus

| File | Shows | Covers | Checkpoint | Kind |
|---|---|---|---|---|
| [menus/context-menus.svg](menus/context-menus.svg) | Right-click menus | the 9 surfaces | `CP4` | direction |
| [menus/os-menu-bar.svg](menus/os-menu-bar.svg) | OS menu bar | the 7 menus | `CP4` | direction |
| [menus/popovers.svg](menus/popovers.svg) | Inline popovers | the 6 popovers | `CP2, CP4` | direction |

### State machines

| File | Shows | Covers | Checkpoint | Kind |
|---|---|---|---|---|
| [states/1-client-daemon.svg](states/1-client-daemon.svg) | State machine 1 · Client ↔ Daemon | its transitions and what the person sees | `CP4.2` | direction |
| [states/2-session-lifecycle.svg](states/2-session-lifecycle.svg) | State machine 2 · Session Lifecycle and crash | its transitions and what the person sees | `CP4.2` | direction |
| [states/3-live-activity.svg](states/3-live-activity.svg) | State machine 3 · Live Activity | its transitions and what the person sees | `CP4.3` | direction |
| [states/4-queues.svg](states/4-queues.svg) | State machine 4 · Steer and FollowUp queues | its transitions and what the person sees | `CP4.3` | direction |
| [states/5-progress-reconciliation.svg](states/5-progress-reconciliation.svg) | State machine 5 · Progress reconciliation | its transitions and what the person sees | `CP4.3` | direction |
| [states/6-config-reload.svg](states/6-config-reload.svg) | State machine 6 · Configuration reload | its transitions and what the person sees | `CP3.4` | direction |
| [states/7-composer-and-sub-agent.svg](states/7-composer-and-sub-agent.svg) | State machine 7 · Composer and Sub-agent view | its transitions and what the person sees | `CP2, CP4.2` | direction |

### Layout

| File | Shows | Covers | Checkpoint | Kind |
|---|---|---|---|---|
| [layout/theme-dark.svg](layout/theme-dark.svg) | Theme · Dark | the conversation shell and its 9 colors | `CP2` | direction |
| [layout/theme-light.svg](layout/theme-light.svg) | Theme · Light | the conversation shell and its 9 colors | `CP2` | direction |
| [layout/widths.svg](layout/widths.svg) | Widths | Wide, Standard and Compact | `CP2, CP4` | direction |

Two marks appear on the pages of `menus/`, `parts/` and `screens/`: `◇` is an action that [FEATURES.md](../FEATURES.md) does not list yet, and `†` is one that needs a call Gotato Runtime does not have.

## Rules for a page

- Keep the left sidebar **conversation-only** (`+ New conversation`, flat list, `DaemonStatusBadge` + `⚙ Settings`; no `Done`/`Archived` or workspace trees).
- Keep model/effort switching (`ModelSelector`), `+` attachment, `ContextRing`, and `RunControls` inside the floating Composer footer.
- Keep `ProgressView` inside the **main conversation window**, and distinguish `Steer` (next Turn, max 8) from `FollowUp` (after settlement, max 4) in `QueueBar` and `SendModeMenu`.
- Keep every component implementable natively in MyGo (clean rectangles, `1px` borders, system sans + tabular monospace, no blurred glassmorphism or tool-approval modals).
- Draw one subject per file, and add the file to its folder's table above.

## Workflow

1. Compare the pages side by side in `index.html` to resolve [How the conversation window looks](../plan/TODO.md#p2discussion-how-the-conversation-window-looks).
2. Review and lock final layout proportions and details back into [specs/UIUX.md](../specs/UIUX.md).
3. Implement natively in `window/` with MyGo and verify via offscreen tests (`ui.Tester`), state transition tests, and `MYGO_FRAME_STATS` (`M5`, `M6`).
