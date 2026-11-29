# Prototypes

This directory holds static visual and layout mockups (SVG wireframes, HTML/CSS pages, or images) used to explore and compare UI options side by side before implementing native Go views in `window/` under [UIUX.md](../specs/UIUX.md).

> [!IMPORTANT]
> Nothing in `prototype/` is ever imported, bundled, or loaded in a webview by `cmd/gotato-desktop` ([002: Native UI with no webview](../plan/decisions/002-the-window-is-native-ui-with-no-webview-to-fall-back-on.md)). Prototypes are strictly design references.

## Prototype pages

Each page maps directly to the Screens (`S1`–`S6`) and Components defined in [specs/UIUX.md](../specs/UIUX.md):

1. **[01-empty-session.svg](01-empty-session.svg)** ([CP2](../plan/ROADMAP.md#cp2-the-native-window-holds-a-conversation))
   - **Screens:** `S1` (Empty session).
   - **Components:** `EmptySessionView`, `ComposerInput` (floating card), `ModelSelector` (inside composer footer), `RunControls`.

   ![Empty session wireframe](01-empty-session.svg)

2. **[02-conversation-shell.svg](02-conversation-shell.svg)** ([CP2](../plan/ROADMAP.md#cp2-the-native-window-holds-a-conversation))
   - **Screens:** `S2` (Conversation shell, single pane).
   - **Components:** `AppShell` (single-pane mode), `MessageList` (centered reading column), `UserBubble`, `AssistantMarkdown` (streaming + settled + code blocks + selection), `ComposerInput` (floating card, 1–8 lines, IME composing state), `AttachmentStrip`, `ModelSelector`, `ContextRing`.

   ![Conversation shell wireframe](02-conversation-shell.svg)

3. **[03-tool-calls-and-run-control.svg](03-tool-calls-and-run-control.svg)** ([CP4.3](../plan/ROADMAP.md#cp43-tool-calls-progress-and-control-of-a-run))
   - **Screens:** `S3` (Active Run, progress & tool calls).
   - **Components:** `InlineBanner`, `ProgressView` (in main conversation window: step checklist + bar + elapsed time), `CompactionDivider`, `ToolCallCard` (running, completed collapsed/expanded, failed without approval buttons), `SteerQueueBar`, `ComposerInput`, `ModelSelector`, `ContextRing`, `RunControls` (Queue Steer / Interrupt / Stop).

   ![Active Run, progress, and tool calls wireframe](03-tool-calls-and-run-control.svg)

4. **[04-full-workbench-and-inspector.svg](04-full-workbench-and-inspector.svg)** ([CP4.2](../plan/ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent) & [CP4.4](../plan/ROADMAP.md#cp44-inspection))
   - **Screens:** `S4` (Full 3-pane workbench), `S5` (Quick Session launcher), `S6` (Settings).
   - **Components:** `AppShell` (3-pane), `SessionHeader` (title + `Overview ⌘I`), `ConversationList` (conversation-only sidebar: `+ New conversation`, flat list, bottom-left `⚙ Settings`), `SessionRow`, `ProgressView` (inside main conversation window), `QuickSessionLauncher`, `SettingsPanel`, `ComposerInput` (`ModelSelector` + `ContextRing`), `OverviewSidebar` (`ContextSummaryCard`, `ChangedFilesSection`, `FilesSection`, `SkillsSection`, `MCPServersSection`, `SubAgentsSection`, `BackgroundTasksSection`).

   ![Full workbench, quick session, and Settings wireframe](04-full-workbench-and-inspector.svg)

## Handoff checklist for generating prototypes

- Keep the left sidebar **conversation-only** (`+ New conversation`, flat conversation list, and bottom-left `⚙ Settings`; no `Done` / `Archived` sidebar groups or header `Done` button).
- Keep model & reasoning-effort selection inside the floating Composer footer (not the top header).
- Keep `Progress` inside the **main conversation window**, and keep the right **`Overview`** sidebar focused on `Context`, `Changed files`, `Files`, `Skills`, `MCP servers`, `Sub-agents` (via `Session.Metadata`), and `Background tasks`.
- Cover both **Light** and **Dark** themes matching `x.Theme()` contrast.
- Test layouts at both standard desktop (**1280×800**) and compact PoC (**900×720**) viewports.
- Keep components implementable natively in MyGo (clean rectangles, 1px borders, system sans + monospace typography, no heavy blur/shadow glassmorphism or modal tool approvals).

## Workflow

1. Refine candidate HTML/image pages here for `01`–`04` above to resolve [TODO.md](../plan/TODO.md#p2discussion-how-the-conversation-window-looks).
2. Compare options side by side and lock the chosen layout, spacing, and interactions in [specs/UIUX.md](../specs/UIUX.md).
3. Implement the approved design natively with MyGo in `window/` and verify via offscreen tests (`ui.Tester`) and frame-time checks (`M5`, `M6`).
