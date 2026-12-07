# Prototypes

This directory holds the prototype of the window as static HTML pages, one subject per page, used to compare and lock native UI layouts before `window/` is built under [UIUX.md](../specs/UIUX.md).

> [!IMPORTANT]
> Nothing in `prototype/` is ever imported, bundled, or loaded in a webview by `cmd/gotato-desktop` ([002: Native UI with no webview](../plan/decisions/002-the-window-is-native-ui-with-no-webview-to-fall-back-on.md)). The pages are HTML only so that text lays itself out as it will in the window; they are strictly design references.

The window and [UIUX.md](../specs/UIUX.md) are ahead of these pages since 2026-11-30, and where they differ, the window is right. The pages still draw tool calls as cards with a status dot, a Daemon badge in the sidebar, model IDs in the selector, the `Activity` code in the progress header, and a step that code closes. They are not redrawn; a design that comes up is drawn on a sheet of its own.

## Layout

27 pages sit in 4 folders, and `index.html` is their directory. Open `index.html` in a browser and follow a link.

```text
prototype/
├── index.html    the directory: one link per page
├── assets/       tokens.css (colors and sizes), app.css and views.css (components), proto.css and proto.js (the page around them)
├── screens/      12 pages, one screen per page (S1–S7; S6 has one page per Settings page)
├── parts/        5 pages, one component or group of components per page, in every state it has
├── menus/        3 pages: the OS menu bar, the popovers, the right-click menus
└── states/       7 pages, one state machine per page
```

A page is a desk with one window, or one sheet of samples, on it. The strip above the window belongs to the prototype and holds 4 things:

- **Index, Previous, Next**: move between the pages in order.
- **Size**: a screen's window at 1280, 960, 900 or 780 points wide; 900 is the size the window opens at today.
- **Theme**: System, Light or Dark.
- **Notes**: what the page shows, what to try on it, and what is still open.

Everything inside the window is what the app draws, and nothing else. A color or a size is written once, in `assets/tokens.css`, so a locked value changes in one place.

## Pages

Each table lists the pages of one folder. A page is one of two kinds: a `wireframe` is a screen or a part to build, and a `direction` shows where the design is heading and locks nothing, until [How the conversation window looks](../plan/TODO.md#p2discussion-how-the-conversation-window-looks) is settled.

### Screens

| Page | Title | Shows | Checkpoint | Kind |
|---|---|---|---|---|
| [screens/s1-empty-session.html](screens/s1-empty-session.html) | S1 Empty session | The window before the first message | `CP5` | wireframe |
| [screens/s2-conversation.html](screens/s2-conversation.html) | S2 Conversation shell | Messages, Markdown, selection and the composer | `CP5, CP7` | wireframe |
| [screens/s3-active-run.html](screens/s3-active-run.html) | S3 Active Run and queues | The conversation while a Run is in flight | `CP8` | wireframe |
| [screens/s4-workbench.html](screens/s4-workbench.html) | S4 Workbench with Overview | Sidebar, conversation and the Overview pane | `CP9, CP10` | wireframe |
| [screens/s5-quick-session.html](screens/s5-quick-session.html) | S5 Quick Session launcher | A small isolated Session started in one step | `CP9` | wireframe |
| [screens/s6-settings-models.html](screens/s6-settings-models.html) | S6 Settings: Models & Providers | Default model, endpoint, key source, quick list, price | `CP11` | direction |
| [screens/s6-settings-rules.html](screens/s6-settings-rules.html) | S6 Settings: Rules & Instructions | The Global, Workspace and Folder layers | `CP11` | direction |
| [screens/s6-settings-skills.html](screens/s6-settings-skills.html) | S6 Settings: Skills | Skills by layer, with summary and body size | `CP11` | direction |
| [screens/s6-settings-mcp.html](screens/s6-settings-mcp.html) | S6 Settings: MCP Servers & Resources | Pooled servers, their status and who reads them | `CP11` | direction |
| [screens/s6-settings-daemon.html](screens/s6-settings-daemon.html) | S6 Settings: Daemon & Storage | The Daemon, its store and its leases | `CP11` | direction |
| [screens/s6-settings-appearance.html](screens/s6-settings-appearance.html) | S6 Settings: Appearance & Shortcuts | Theme, sizes and the 17 shortcuts | `CP11, CP12` | direction |
| [screens/s7-context-profile.html](screens/s7-context-profile.html) | S7 Context Profile | What the next request holds and what it costs | `CP10` | direction |

### Parts

| Page | Title | Shows | Checkpoint | Kind |
|---|---|---|---|---|
| [parts/composer.html](parts/composer.html) | ComposerInput | Its 6 states | `CP7, CP8` | wireframe |
| [parts/tool-call-card.html](parts/tool-call-card.html) | ToolCallCard | Collapsed, expanded, failed, spilled, running | `CP8` | wireframe |
| [parts/stream-notices.html](parts/stream-notices.html) | Stream notices | Thinking, a cut-off reply, notices, compaction, how a Run ends | `CP5, CP8` | wireframe |
| [parts/progress-view.html](parts/progress-view.html) | ProgressView | Active, blocked, reconciled, settled | `CP8` | wireframe |
| [parts/queue-and-send-menu.html](parts/queue-and-send-menu.html) | QueueBar, RunControls and SendModeMenu | Queued, full, dropped, and the controls of a Run | `CP8` | wireframe |

### Menus

| Page | Title | Shows | Checkpoint | Kind |
|---|---|---|---|---|
| [menus/os-menu-bar.html](menus/os-menu-bar.html) | OS menu bar | The 7 menus | `CP6` | direction |
| [menus/popovers.html](menus/popovers.html) | Inline popovers | The 6 popovers | `CP7, CP10` | direction |
| [menus/context-menus.html](menus/context-menus.html) | Right-click menus | The 9 surfaces | `CP5` | direction |

### State machines

| Page | Title | Shows | Checkpoint | Kind |
|---|---|---|---|---|
| [states/1-client-daemon.html](states/1-client-daemon.html) | State machine 1: Client and Daemon | Reconnect, upgrade, unreachable | `CP9` | direction |
| [states/2-session-lifecycle.html](states/2-session-lifecycle.html) | State machine 2: Session Lifecycle and crash | Set Aside, reload, and an honest crash notice | `CP9` | direction |
| [states/3-live-activity.html](states/3-live-activity.html) | State machine 3: Live Activity | The 6 states a running Session is in | `CP8` | direction |
| [states/4-queues.html](states/4-queues.html) | State machine 4: Steer and FollowUp queues | Queued, full, committed, dropped | `CP8` | direction |
| [states/5-progress-reconciliation.html](states/5-progress-reconciliation.html) | State machine 5: Progress reconciliation | Code closes a step the Agent left open | `CP8` | direction |
| [states/6-config-reload.html](states/6-config-reload.html) | State machine 6: Configuration reload | A change on disk counts at the next Run | `CP11` | direction |
| [states/7-composer-and-sub-agent.html](states/7-composer-and-sub-agent.html) | State machine 7: Composer and Sub-agent view | Composed input, a kept draft, the way back to the parent | `CP7, CP9` | direction |

Two marks appear on the pages of `menus/`, `parts/` and `screens/`: `◇` is an action that [FEATURES.md](../FEATURES.md) does not list yet, and `†` is one that needs a call Gotato Runtime does not have.

## Rules for a page

- Keep the left sidebar **conversation-only** (`+ New conversation`, flat list, `DaemonStatusBadge` + `⚙ Settings`; no `Done`/`Archived` or workspace trees).
- Keep model/effort switching (`ModelSelector`), `+` attachment, `ContextRing`, and `RunControls` inside the floating Composer footer.
- Keep `ProgressView` above `QueueBar` and `QueueBar` on the Composer, as two separate blocks inside the **main conversation window**, and distinguish `Steer` (next Turn, max 8) from `FollowUp` (after settlement, max 4) in `QueueBar` and `SendModeMenu`.
- Keep every component implementable natively in MyGo (filled rounded rectangles with no border, a `1px` line only between rows, one soft shadow under the Composer and the popovers, system sans + tabular monospace, no blurred glassmorphism or tool-approval modals).
- Draw one subject per page, add the page to `index.html` and to its folder's table above.
- Put a word about the design in the page's Notes, never inside the window.
- Let text lay itself out: no element is placed by a fixed position that its text can outgrow.

## Workflow

1. Open `index.html` and go through the pages to resolve [How the conversation window looks](../plan/TODO.md#p2discussion-how-the-conversation-window-looks).
2. Review and lock final layout proportions and details back into [specs/UIUX.md](../specs/UIUX.md).
3. Implement natively in `window/` with MyGo and verify via offscreen tests (`ui.Tester`), state transition tests, and `MYGO_FRAME_STATS` (`M5`, `M6`).
