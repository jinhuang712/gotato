# Prototypes

This directory holds static visual and layout mockups (SVG wireframes, HTML/CSS pages, or images) used to explore, compare, and lock native UI layouts side by side before implementing `window/` under [UIUX.md](../specs/UIUX.md).

> [!IMPORTANT]
> Nothing in `prototype/` is ever imported, bundled, or loaded in a webview by `cmd/gotato-desktop` ([002: Native UI with no webview](../plan/decisions/002-the-window-is-native-ui-with-no-webview-to-fall-back-on.md)). Prototypes are strictly design references.

## Prototype pages

The 8 pages cover every screen (`S1`–`S7`), queue, config page, menu surface and state machine of [specs/UIUX.md](../specs/UIUX.md). They come in two kinds, shown in the table: pages `01`–`04` are wireframes of screens to build, and pages `05`–`08` show a direction and lock nothing, until [Which screens the UI spec locks for the first release](../plan/TODO.md#p2discussion-which-screens-the-ui-spec-locks-for-the-first-release) is settled.

| Page | Shows | Checkpoint | Kind |
|---|---|---|---|
| [01-empty-session.svg](01-empty-session.svg) | `S1` Empty session | [CP2](../plan/ROADMAP.md#cp2-the-native-window-holds-a-conversation) | wireframe |
| [02-conversation-shell.svg](02-conversation-shell.svg) | `S2` Conversation shell | [CP2](../plan/ROADMAP.md#cp2-the-native-window-holds-a-conversation) | wireframe |
| [03-tool-calls-and-run-control.svg](03-tool-calls-and-run-control.svg) | `S3` Active Run and queues | [CP4.3](../plan/ROADMAP.md#cp43-tool-calls-progress-and-control-of-a-run) | wireframe |
| [04-full-workbench-and-inspector.svg](04-full-workbench-and-inspector.svg) | `S4` Workbench and `S5` Quick Session | [CP4.2](../plan/ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent), [CP4.4](../plan/ROADMAP.md#cp44-inspection) | wireframe |
| [05-context-profile.svg](05-context-profile.svg) | `S7` Context Profile | [CP4.4](../plan/ROADMAP.md#cp44-inspection) | direction |
| [06-settings-and-config-pages.svg](06-settings-and-config-pages.svg) | `S6` Settings, 6 pages | [CP4.2](../plan/ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent) | direction |
| [07-menus-and-context-menus.svg](07-menus-and-context-menus.svg) | 22 menu surfaces | [CP4](../plan/ROADMAP.md#cp4-the-daily-tool-01) | direction |
| [08-states-and-responsive.svg](08-states-and-responsive.svg) | 7 state machines, 2 themes, 3 widths | [CP2](../plan/ROADMAP.md#cp2-the-native-window-holds-a-conversation)–[CP4](../plan/ROADMAP.md#cp4-the-daily-tool-01) | direction |

### 01 · Empty session

![Empty session wireframe](01-empty-session.svg)

- **Covers:** `S1` Empty session, `SessionHeader`, floating `ComposerInput`, `+` trigger, inline `ModelSelector`, circular Send (`→`).

### 02 · Conversation shell

![Conversation shell wireframe](02-conversation-shell.svg)

- **Covers:** single-pane `AppShell`, centered reading column, `MessageList` with the `↓ Jump to latest` pill, right-aligned `UserBubble`, collapsed `ThinkingBlock`, `AssistantMarkdown` (streaming and settled, code block with `Copy`, a selection across lines), `ComposerInput` (several lines, composed input), `AttachmentStrip`, `ModelSelector`, `ContextRing`.

### 03 · Active Run and queues

![Active Run, queues, and tool calls wireframe](03-tool-calls-and-run-control.svg)

- **Covers:** `InlineBanner`, `ThinkingBlock`, `ToolCallCard` in 4 states (ok, failed, spilled with `Read next page`, running), `CutOffReplyNotice`, `NoticeCard`, `CompactionDivider`, `ProgressView` anchored above the composer, `QueueBar` with one `Steer` chip and one `FollowUp` chip, the open `SendModeMenu`, and `RunControls`.
- **Elsewhere:** `RunStatusNotice` for `interrupted_crash` is on page 08, since a crashed Run and an active Run never show together.

### 04 · Workbench, Overview and Quick Session

![Full workbench and Quick Session wireframe](04-full-workbench-and-inspector.svg)

- **Covers:** 3-pane `AppShell`, conversation-only left sidebar (`+ New conversation`, flat list, `DaemonStatusBadge` beside `⚙`), `SessionHeader` (`⋯`, `Overview ⌘I`), `ProgressView`, the 7 sections of `OverviewSidebar` with the `Context Profile ↗` link, and `QuickSessionLauncher` (`S5`).
- **Elsewhere:** `SubAgentBreadcrumb` is on page 08, and the small Settings card at the bottom right is drawn in full on page 06.

### 05 · Context Profile

![Context Profile direction](05-context-profile.svg)

- **Covers:** occupancy bar with the compaction threshold, `Prefix Hash` with its cache-hit mark, `Cache Key`, the notice shown while a Run is in flight, the 5 parts with the 3 cache breakpoints, usage and cost by Turn and Sub-agent, Compactions with the recap, and the wire stack preview (`Structured` and `Raw Wire JSON`).

### 06 · Settings and config pages

![Settings direction](06-settings-and-config-pages.svg)

- **Covers:** the 2-column view with its banner, `Daemon & Storage` in full (PID, socket, store, `Set Aside`, the 5 kinds of lease, Graceful Restart), and the other 5 pages as summary cards.

### 07 · Menus and context menus

![Menus direction](07-menus-and-context-menus.svg)

- **Covers:** the OS menu bar (7 menus), the 6 inline popovers and the 9 right-click menus.
- **Marks:** `◇` is an action that [FEATURES.md](../FEATURES.md) does not list yet, and `†` is one that needs a call Gotato Runtime does not have.

### 08 · States, themes and widths

![States, themes, and widths direction](08-states-and-responsive.svg)

- **Covers:** the conversation shell in Light and Dark, the 3 widths (Wide, Standard, Compact), and the 7 state machines as the person sees them: the reconnect and upgrade banners, the `set_aside` skeleton, the `interrupted_crash` notice, a full queue and a dropped message, a reconciled `ProgressView`, the configuration reload, and the composer offline with `SubAgentBreadcrumb`.

## Handoff checklist for generating prototypes

- Keep the left sidebar **conversation-only** (`+ New conversation`, flat list, `DaemonStatusBadge` + `⚙ Settings`; no `Done`/`Archived` or workspace trees).
- Keep model/effort switching (`ModelSelector`), `+` attachment, `ContextRing`, and `RunControls` inside the floating Composer footer.
- Keep `ProgressView` inside the **main conversation window**, and distinguish `Steer` (next Turn, max 8) from `FollowUp` (after settlement, max 4) in `QueueBar` and `SendModeMenu`.
- Cover both **Light** and **Dark** themes matching `x.Theme()`, plus **1280×800**, **960×720**, and **780×720** responsive widths.
- Keep every component implementable natively in MyGo (clean rectangles, `1px` borders, system sans + tabular monospace, no blurred glassmorphism or tool-approval modals).

## Workflow

1. Compare `01`–`08` side by side here to resolve [How the conversation window looks](../plan/TODO.md#p2discussion-how-the-conversation-window-looks).
2. Review and lock final layout proportions and details back into [specs/UIUX.md](../specs/UIUX.md).
3. Implement natively in `window/` with MyGo and verify via offscreen tests (`ui.Tester`), state transition tests, and `MYGO_FRAME_STATS` (`M5`, `M6`).
