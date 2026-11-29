# Prototypes

This directory holds static visual and layout mockups (SVG wireframes, HTML/CSS pages, or images) used to explore, compare, and lock native UI layouts side by side before implementing `window/` under [UIUX.md](../specs/UIUX.md).

> [!IMPORTANT]
> Nothing in `prototype/` is ever imported, bundled, or loaded in a webview by `cmd/gotato-desktop` ([002: Native UI with no webview](../plan/decisions/002-the-window-is-native-ui-with-no-webview-to-fall-back-on.md)). Prototypes are strictly design references.

## Prototype pages (`01`–`08` handoff map)

Every screen (`S1`–`S7`), queue, config page, menu surface, and state transition in [specs/UIUX.md](../specs/UIUX.md) maps to one prototype page below (`01`–`04` have drafted v1 SVGs; `05`–`08` are queued for the design handoff).

### Drafted wireframes (`v1`)

1. **[01-empty-session.svg](01-empty-session.svg)** (`S1` — [CP2](../plan/ROADMAP.md#cp2-the-native-window-holds-a-conversation))
   - **Covers:** `S1` Empty session, `SessionHeader`, floating `ComposerInput`, `+` trigger, inline `ModelSelector`, circular Send (`→`).
   - **Refine next:** Align bottom footer height and preview compact viewport (`900×720`).

   ![Empty session wireframe](01-empty-session.svg)

2. **[02-conversation-shell.svg](02-conversation-shell.svg)** (`S2` — [CP2](../plan/ROADMAP.md#cp2-the-native-window-holds-a-conversation))
   - **Covers:** Single-pane `AppShell`, centered reading column (`~760pt`), `MessageList` (`ui.List` + `FollowEnd`), `UserBubble`, `AssistantMarkdown` (`Stream` vs settled `View`, syntax code blocks + `Copy`), `ComposerInput` (`1–8` lines + IME composing state), `AttachmentStrip`, `ModelSelector`, `ContextRing`.
   - **Refine next:** Add collapsible `ThinkingBlock` above assistant prose and `↓ Jump to latest` scroll-pause pill.

   ![Conversation shell wireframe](02-conversation-shell.svg)

3. **[03-tool-calls-and-run-control.svg](03-tool-calls-and-run-control.svg)** (`S3` — [CP4.3](../plan/ROADMAP.md#cp43-tool-calls-progress-and-control-of-a-run))
   - **Covers:** Active Run view with `InlineBanner`, `ProgressView` inside the main conversation window, `CompactionDivider`, `ToolCallCard` (running/completed/failed, 0 approval buttons), `ComposerInput`, `ModelSelector`, `ContextRing`, `RunControls`.
   - **Refine next:** Upgrade `SteerQueueBar` to unified `QueueBar` (`Steer 0–8` + `FollowUp 0–4` chips with edit/promote/remove), add `SendModeMenu` split dropdown (`Queue Steer ▾`), `ThinkingBlock`, `NoticeCard`, `CutOffReplyNotice`, spilled `result:<call_id>` card state, and `RunStatusNotice` (`interrupted_crash`).

   ![Active Run, progress, and tool calls wireframe](03-tool-calls-and-run-control.svg)

4. **[04-full-workbench-and-inspector.svg](04-full-workbench-and-inspector.svg)** (`S4` & `S5` — [CP4.2](../plan/ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent) & [CP4.4](../plan/ROADMAP.md#cp44-inspection))
   - **Covers:** 3-pane `AppShell`, conversation-only left sidebar (`+ New conversation`, flat list, `SessionRow` running dots, bottom-left `⚙ Settings`), `SessionHeader` (`Overview ⌘I`), `ProgressView`, `QuickSessionLauncher` (`S5`), `OverviewSidebar` (`Context`, `Changed files`, `Files`, `Skills`, `MCP servers`, `Sub-agents`, `Background tasks`).
   - **Refine next:** Add `DaemonStatusBadge` beside `⚙ Settings`, `SubAgentBreadcrumb` (`← Parent / Sub-agent`), `⋯` overflow menu in `SessionHeader`, and `Open Context Profile ↗` link inside `Overview → Context`.

   ![Full workbench, quick session, and Settings wireframe](04-full-workbench-and-inspector.svg)

### Planned prototype pages (`05`–`08`)

5. **`05-context-profile.svg`** *(planned · `S7` — [CP4.4](../plan/ROADMAP.md#cp44-inspection))*
   - **Must cover ([Context Profile spec](../specs/UIUX.md#context-profile-s7)):** Occupancy bar + compaction threshold + `Cache Key` + `Prefix Hash` (`Cache Hit` / `Prefix Changed`) + mid-Run `busy` snapshot notice; 5-part stacked composition (`System` BP1, `Tools` BP2 incl. loaded vs unloaded count, `Segments`, `History` BP3, `Tool Results` w/ spilled `result:<call_id>`); `Wire Stack Preview` (`Structured` vs `Raw Wire JSON`, escaped Gotato tags); `Compaction History` with expandable `Recap` text; per-Turn and per-Sub-agent `Usage & Cost Ledger` (`input`, `cache_read`, `cache_write`, `output`, `TTFT`, `$` cost).

6. **`06-settings-and-config-pages.svg`** *(planned · `S6` — [CP4.2](../plan/ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent))*
   - **Must cover ([Settings / Config Pages spec](../specs/UIUX.md#settings-and-config-pages-s6)):** 2-column view with top RCU banner (*"Disk edits apply automatically on next Run"*) across all 6 pages: `Models & Providers`, `Rules & Instructions` (`Global` → `Workspace` → `Folder`), `Skills (SKILL.md)`, `MCP Servers & Resources` (incl. `draining` / RCU refCount), `Daemon & Storage` (PID, socket, lease table, `30m` `Set Aside` threshold, Graceful Restart), `Appearance & Shortcuts`.

7. **`07-menus-and-context-menus.svg`** *(planned · [Menus & Context Menus spec](../specs/UIUX.md#menus-and-context-menus))*
   - **Must cover:** OS top menu bar (`Gotato`, `File`, `Edit`, `View`, `Session`, `Window`, `Help` incl. `⌘Q` Detach vs `⌥⌘Q` Quit & Drain), all 6 inline popovers (`ModelSelector`, `+` Attachment, `ContextRing`, `SendModeMenu`, `SessionHeader ⋯`, `DaemonStatusBadge`), and all 9 right-click `ContextMenu` overlays (`SessionRow`, `UserBubble`, `AssistantMarkdown`/code fence, `ToolCallCard`, `QueueBar`, `CompactionDivider`, `ProgressView`, `ComposerInput`, `OverviewSidebar` rows).

8. **`08-states-and-responsive.svg`** *(planned · [State Machines spec](../specs/UIUX.md#state-machines-and-transitions))*
   - **Must cover:** All 7 state transitions (`Client–Daemon` reconnect & `NotWriter` upgrade drain banners, `set_aside` lazy-load skeleton, `interrupted_crash` honest recovery notice, `Steer`/`FollowUp` queue-full/drop notifications, stale `ProgressView` reconciliation, `ComposerInput` draft preservation offline), Light vs Dark `x.Theme()` pairs, and 3 responsive widths (`≥1280pt`, `960–1279pt`, `<960pt`).

## Handoff checklist for generating prototypes

- Keep the left sidebar **conversation-only** (`+ New conversation`, flat list, `DaemonStatusBadge` + `⚙ Settings`; no `Done`/`Archived` or workspace trees).
- Keep model/effort switching (`ModelSelector`), `+` attachment, `ContextRing`, and `RunControls` inside the floating Composer footer.
- Keep `ProgressView` inside the **main conversation window**, and distinguish `Steer` (next Turn, max 8) from `FollowUp` (after settlement, max 4) in `QueueBar` and `SendModeMenu`.
- Cover both **Light** and **Dark** themes matching `x.Theme()`, plus **1280×800**, **960×720**, and **780×720** responsive widths.
- Keep every component implementable natively in MyGo (clean rectangles, `1px` borders, system sans + tabular monospace, no blurred glassmorphism or tool-approval modals).

## Workflow

1. Design and refine `01`–`08` side by side here to resolve [How the conversation window looks](../plan/TODO.md#p2discussion-how-the-conversation-window-looks).
2. Review and lock final layout proportions and details back into [specs/UIUX.md](../specs/UIUX.md).
3. Implement natively in `window/` with MyGo and verify via offscreen tests (`ui.Tester`), state transition tests, and `MYGO_FRAME_STATS` (`M5`, `M6`).
