# Gotato Desktop — UI/UX Specification

> **Status:** Draft baseline (2026-11-29). The CP1 proof of concept implements a minimal single-session conversation view in [window/chat.go](../window/chat.go). The conversation-only 3-pane workbench, floating Composer with inline model/context controls, live `Progress` inside the main conversation window, tool cards, and `Overview` right sidebar specified here guide `CP2` and `CP4`, with visual proportions and polish evaluated in [prototype/](../prototype/README.md).

Gotato Desktop's interface is native Go UI rendered by MyGo (`github.com/egoist/mygo/ui`) with zero cgo and zero webview ([DESIGNS.md → 8](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)). It is built to stay open all day: airy, text-first, keyboard-friendly, and free of modal interruptions.

## Design stance

- **Airy and text-first:** Generous whitespace, a centered reading column, subtle surfaces (`#f7f7f8` / `#f4f4f5` in light mode), and crisp 1px borders structure the conversation instead of heavy chrome.
- **Conversation-first navigation:** For `CP2`–`CP4`, the left sidebar stays **conversation-only** (`+ New conversation`, active conversation list, and `⚙ Settings` at bottom-left); multi-Workspace sidebar trees and `Done`/`Archived` sidebar groups are deferred until daily use asks for them.
- **Controls stay where you type:** Model & reasoning effort selection, file/image attachment, and live context-window occupancy sit inside the floating Composer footer bar rather than cluttering the top header.
- **Never block the person:** No tool-approval popups ([FEATURES.md → Not planned](../FEATURES.md#not-planned)). The person sees live `Progress` and tool calls inline in the main conversation window as they run and steers or stops the Run directly from the Composer.
- **Respect the system theme:** Colors, surfaces, borders, and muted text come from `x.Theme()` so Light and Dark modes match the OS automatically.
- **Visual design waits for `prototype/`:** Exact dimensions, colors, and component polish stay open in [How the conversation window looks](../plan/TODO.md#p2discussion-how-the-conversation-window-looks) until evaluated in [prototype/](../prototype/README.md).

## Screens inventory

All UI states and views needed from `CP2` through `CP4`. Any session building prototypes or implementing `window/` covers every screen below:

| ID | Screen / view | When shown & what it covers | Checkpoint | Status | Prototype |
|---|---|---|---|---|---|
| `S1` | **Empty session** | Newly opened conversation with zero messages: minimal title bar, centered starter hint, and the floating Composer card ready with `+` attachment, inline model/effort selector, and Send button | `CP2` | 🚧 (blank `ui.List` in PoC) | [01-empty-session.svg](../prototype/01-empty-session.svg) |
| `S2` | **Conversation shell (single pane)** | Primary `CP2` view: centered reading column (`~760pt` max width), virtualized message stream (`F1.4`), streaming Markdown with code highlighting (`F1.1`), cross-paragraph selection/copy (`F1.2`), and floating Composer card with `+`, model/effort selector, context-window ring, and 1–8 line IME-safe input (`F1.3`, `O1`) | `CP2` | 🚧 (`window/chat.go`, offscreen-tested only) | [02-conversation-shell.svg](../prototype/02-conversation-shell.svg) |
| `S3` | **Active Run, progress & tool calls** | In-flight Run view: live `Progress` step checklist & elapsed summary in the main conversation window, inline collapsible `ToolCallCard`s (running, completed, failed; no approval modals), `CompactionDivider`, `InlineBanner`, `SteerQueueBar`, and floating Composer with model/effort selector + Steer / Interrupt / Stop controls (`F1.5`, `F1.6`) | `CP4.3` | ⬜ | [03-tool-calls-and-run-control.svg](../prototype/03-tool-calls-and-run-control.svg) |
| `S4` | **Full 3-pane workbench** | Daily-tool `CP4` shell: collapsible conversation-only left sidebar (`+ New conversation`, flat conversation list, bottom-left `⚙ Settings`; `F2.2`, `F2.6`) + center minimal header (`Conversation title`, `Overview ⌘I`), reading column with live `Progress`, and floating Composer card + collapsible right `Overview` sidebar (`Context`, `Changed files`, `Files`, `Skills`, `MCP servers`, `Sub-agents`, `Background tasks`; `F5`) | `CP4.2`, `CP4.4` | ⬜ | [04-full-workbench-and-inspector.svg](../prototype/04-full-workbench-and-inspector.svg) |
| `S5` | **Quick Session launcher** | Lightweight `⌘K` overlay to start an isolated small-context Session in one step (`F2.7`) with an inline model selector, keeping the left sidebar conversation-only; exact trigger/surface tracked in [TODO.md](../plan/TODO.md#p2discussion-how-a-quick-session-for-a-small-job-starts) | `CP4.2` | ⬜ | [04-full-workbench-and-inspector.svg](../prototype/04-full-workbench-and-inspector.svg) |
| `S6` | **Settings** | Clean panel/popover anchored to bottom-left `⚙ Settings` displaying model/provider defaults, Global/Workspace/Folder disk layers (`F4.2`–`F4.4`), shared MCP server statuses (`F3.5`), and an "Open config folder" action (`F4.5`) | `CP4` | ⬜ | [04-full-workbench-and-inspector.svg](../prototype/04-full-workbench-and-inspector.svg) |

## Component inventory

Every reusable UI unit under `window/`, its states, checkpoint ownership, and MyGo widget notes:

| Component | Area | Role & states | Checkpoint | Status | MyGo primitives / notes | Prototype |
|---|---|---|---|---|---|---|
| `AppShell` | Shell | Top-level 3-pane layout with independent collapse for left sidebar & right `Overview` sidebar (`S2`–`S4`) | `CP2` (`CP4` panes) | 🚧 (single column in PoC) | `ui.Row` / `ui.Column`; responsive collapse under narrow widths | `02`, `04` |
| `SessionHeader` | Shell | Minimal bar (`sidebar toggle`, `Conversation title` on left; `Overview ⌘I` toggle on right) — no `Done` button or model selector here | `CP4.2` | ⬜ | `ui.Row`, `ui.Text`, compact icon/text buttons | `04` |
| `InlineBanner` | Shell | Non-blocking notice bar for stream reconnects, next-Run disk config changes (`F4.5`), or provider/MCP warnings (replaces fatal exit on missing config) | `CP2` / `CP4` | ⬜ | `ui.Row` with `theme.Surface` + dismiss/retry action | `03`, `04` |
| `ConversationList` | Sidebar | **Conversation-only** list (`+ New conversation`, flat conversation list, and bottom-left `⚙ Settings`; `F2.2`, `F2.6`) | `CP4.2` | ⬜ | `ui.List`; multi-Workspace trees and `Done`/`Archived` groups deferred | `04` |
| `SessionRow` | Sidebar | Conversation title, relative time (`now`, `12m`, `2h`), and active-Run indicator `●` (`F2.6`) | `CP4.2` | ⬜ | Click switches center Session; triggers lazy reload from disk if evicted (`F2.5`) | `04` |
| `QuickSessionLauncher` | Overlay | Single-step prompt overlay (`S5`, `⌘K`, `F2.7`) with isolated-context indicator, inline `ModelSelector`, and instant run button | `CP4.2` | ⬜ | Centered floating card (`TODO.md` open) | `04` |
| `SettingsPanel` | Sidebar / Settings | Clean panel (`S6`) opened from bottom-left `⚙ Settings` listing active provider/env, disk config layers (Global/Workspace/Folder), shared MCP servers, and "Open config folder" (`F4.2`–`F4.5`) | `CP4` | ⬜ | Anchored to bottom-left `⚙ Settings`; strictly respects disk-first config | `04` |
| `MessageList` | Conversation | Centered reading column (`~760pt` max width) virtualized via `ui.List` (`F1.4`), with `FollowEnd` auto-scroll that pauses when scrolled up and resumes at bottom | `CP2` | 🚧 (`window/chat.go`) | `ui.List` (`ListState.FollowEnd`); verify scroll-up pause behavior in MyGo | `02`, `03` |
| `UserBubble` | Conversation | Clean surface card (`theme.Surface`, subtle 1px border, selectable prompt text and optional attached file/image chips) | `CP2` | 🚧 (`window/chat.go`) | `ui.Row` + `ui.Spacer` + `ui.Text(...).Selectable()` | `02` |
| `AssistantMarkdown` | Conversation | Full-width assistant prose (`markdown.Stream` while active → `markdown.View` when settled) + syntax-highlighted code blocks + copy code action | `CP2` | 🚧 (`window/chat.go`) | `markdown.Stream`, `markdown.View`; verify cross-paragraph selection & code highlighting in MyGo | `02` |
| `ProgressView` | Conversation | Live step checklist (`✓` done, `●` in progress, `○` pending) + progress bar + elapsed time + tool call count inside the **main conversation window** (`S3`, `S4`) | `CP4.3` | ⬜ | Driven by `gotato.Event` stream and harness progress updates | `03`, `04` |
| `ToolCallCard` | Conversation | Inline collapsible card (`F1.5`): collapsed 1-line summary (status dot, tool name, path/cmd summary, duration) + expanded args & output/error text | `CP4.3` | ⬜ | Custom collapsible block inside `ui.List`; zero approval buttons | `03` |
| `CompactionDivider` | Conversation | Subtle horizontal divider inserted when Gotato closes a Segment (`F5.2`); clicking opens `Context` in the Right Sidebar | `CP4.4` | ⬜ | `ui.Row` divider + clickable muted label | `03`, `04` |
| `RunStatusNotice` | Conversation | Inline muted/error card for `failed`, `canceled`, `deadline_exceeded`, or cut-off replies | `CP2` (`CP4.3` actions) | 🚧 (basic error text in PoC) | `ui.Text(...).Selectable()` with `theme.TextMuted` / error accent | `02`, `03` |
| `ComposerInput` | Composer | Floating rounded card anchored at bottom of centered column: auto-growing 1–8 line input (`F1.3.2`) with IME-safe `Enter` vs `Shift+Enter` (`O1`) and compact footer toolbar | `CP2` | 🚧 (`window/chat.go`) | Rounded `ui.Column` card + `ui.TextArea(...).Lines(1, 8).OnTextKey(...)` | `01`, `02`, `03`, `04` |
| `AttachmentStrip` | Composer | Removable chip strip inside/above `ComposerInput` triggered via `+` button or paste (`F1.3.3`) | `CP2` / `CP4` | ⬜ | Needs clipboard image/file paste & file-picker support check in MyGo | `02` |
| `ModelSelector` | Composer | Compact dropdown inside the Composer footer bar (`claude-sonnet · high ▾`) to pick model & reasoning effort (`F4.1`) — changes apply from the next Run without rewriting an active Run (`F4.5`) | `CP2` / `CP4` | ⬜ | Compact button + menu anchored above Composer footer | `01`, `02`, `03`, `04` |
| `ContextRing` | Composer | Compact circular usage indicator (`◯ 63.8%`) in Composer footer showing current context occupancy vs model ceiling; clicking toggles Right Sidebar (`F5.1`) | `CP4.4` | ⬜ | Custom ring indicator + percentage label | `02`, `03`, `04` |
| `SteerQueueBar` | Composer | Compact pill strip above floating Composer card listing pending Steers (up to Gotato's limit of 8) waiting for the next Turn boundary (`F1.6.1`) | `CP4.3` | ⬜ | `ui.Row` with queued count and message preview | `03` |
| `RunControls` | Composer | Right side of Composer footer: primary circular **Send** (`→`) button when idle, switching to **Queue Steer**, **Interrupt** (`F1.6.2`), and **Stop** (`■`, `F1.6.3`) while a Run is active | `CP4.3` | ⬜ | `ui.Row` inside Composer footer | `01`, `02`, `03`, `04` |
| `OverviewSidebar` | Right Sidebar | Collapsible right `Overview` panel (`280–320pt`, `Cmd/Ctrl+I`, closed by default) holding 7 structured sections: `Context`, `Changed files`, `Files`, `Skills`, `MCP servers`, `Sub-agents`, and `Background tasks` (`F5`) | `CP4.4` | ⬜ | Scrollable `ui.Column` with collapsible/expandable sections | `04` |
| `ContextSummaryCard` | Right Sidebar | `Context` section: 5-part stacked bar (instruction, tools, Segments, history, tool results), token estimates, prefix hash, plus expandable `Compactions` (`F5.2`) and `Usage & Cost` (`F5.3`) details | `CP4.4` | ⬜ | Reads Gotato's inspection report & Record directly; monospace tabular numbers | `04` |
| `ChangedFilesSection` | Right Sidebar | `Changed files` section: modified files in the active Session with `+N -M` diff stats and click-to-inspect diff | `CP4.4` | ⬜ | Compact file list derived from file-writing tool calls | `04` |
| `FilesSection` | Right Sidebar | `Files` section: files read, attached, or referenced during the Session | `CP4.4` | ⬜ | Compact list with read/attached badges | `04` |
| `SkillsSection` | Right Sidebar | `Skills` section: active `SKILL.md` skills discovered and loaded by the Session (`F4.2`) | `CP4.4` | ⬜ | Compact list showing skill name & layer | `04` |
| `MCPServersSection` | Right Sidebar | `MCP servers` section: shared MCP servers attached to the harness (`F3.5`, `R4`) with connection status dot and tool count | `CP4.4` | ⬜ | Reads shared MCP registry status | `04` |
| `SubAgentsSection` | Right Sidebar | `Sub-agents` section: helper/child Sessions composed by the application and linked via `Session.Metadata` (keeping Runtime flat; `DESIGNS.md → 1`), showing status (`running`/`done`/`failed`) and click-to-view | `CP4.4` | ⬜ | Application composition over `gotato.Session`; never a Runtime type | `04` |
| `BackgroundTasksSection` | Right Sidebar | `Background tasks` section: long-running shell commands or background harness jobs (`running`/`done`/`failed`) with elapsed time | `CP4.4` | ⬜ | Compact status list with stop/inspect action | `04` |

## Window shell and layout

The window uses a **3-pane shell** whose outer panes collapse independently. This lets `CP2` ship and harden the center conversation pane first, and lets `CP4` attach the conversation-only left sidebar and `Overview` right sidebar around it without rewriting the conversation view.

```text
┌─────────────────────┬──────────────────────────────────────────┬─────────────────────────────┐
│  Sidebar (CP4.2)    │  Header                                  │  Right Sidebar: Overview    │
│  [collapsible]      │  Session title              [Overview ⌘I]│  [collapsible, off def.]    │
├─────────────────────┼──────────────────────────────────────────┼─────────────────────────────┤
│                     │                                          │  ▸ Context (63.8% · 12.5k)  │
│  [+ New conv.]      │  Centered Reading Column (~760pt max)    │    [5-part bar] · $0.041    │
│                     │                                          │  ▾ Changed files (5) +52 -4 │
│  Conversations      │    ┌──────────────────────────────────┐  │    UIUX.md · FEATURES.md    │
│   ● Refactor   now  │    │ User prompt card                 │  │  ▸ Files (8 referenced)     │
│     Fix IME    12m  │    └──────────────────────────────────┘  │  ▸ Skills (2 loaded)        │
│     Bench RSS  2h   │                                          │  ▸ MCP servers (3)          │
│     Quick flag 3h   │    Assistant Markdown stream / view      │  ▸ Sub-agents (2)           │
│                     │    ┌──────────────────────────────────┐  │  ▸ Background tasks (2)     │
│                     │    │ Progress (2/3 · 14s)             │  │                             │
│                     │    │ ✓ Read docs · ● Draw SVGs        │  │                             │
│                     │    └──────────────────────────────────┘  │                             │
│                     │  ┌────────────────────────────────────┐  │                             │
│                     │  │ Composer (1–8 lines, IME-safe)     │  │                             │
│                     │  │ [+] [Model · high ▾] [◯ 63.8%] [→] │  │                             │
│  [⚙ Settings]       │  └────────────────────────────────────┘  │                             │
└─────────────────────┴──────────────────────────────────────────┴─────────────────────────────┘
```

### 1. Left sidebar (`CP4.2` · [F2](../features/F2-sessions-and-workspaces.md))

- **Conversation-only layout (`~236pt`):** Collapsible via header toggle or `Cmd/Ctrl+\`. Keeps navigation strictly focused on conversations for `CP2`–`CP4` (multi-Workspace trees and `Done`/`Archived` groups are left out for now).
- **Top actions:** `+ New conversation` button.
- **Conversation list (`F2.2`, `F2.6`):**
  - Lists conversations directly with title, relative timestamp (`now`, `12m`, `2h`), and running indicator (`●`) when a Run is active.
  - Clicking any conversation switches the center pane immediately; idle Sessions evicted from memory reload transparently from disk (`F2.5`).
- **Bottom-left `⚙ Settings`:** Opens `SettingsPanel` (`S6`) for model/provider info, disk config layers, and shared MCP servers.

### 2. Center conversation pane (`CP1`–`CP2`, `CP4.3` · [F1](../features/F1-conversation.md))

#### Top header (added in `CP4`)

A single minimal strip above the reading column showing:
- Sidebar toggle (when collapsed)
- Current conversation title
- `Overview` toggle (`⌘I`, `F5`)

Model/effort selection and `Done`/`Archived` controls stay out of the header; model selection lives in the floating Composer footer bar.

#### Virtualized message stream (`F1.1`, `F1.2`, `F1.4`)

Centered in a comfortable reading column (`~760pt` max width inside wide viewports) and built on MyGo's `ui.List` so 1,000+ message Sessions only lay out and paint visible items:
- **Scroll behavior:** `FollowEnd` keeps the viewport pinned to the bottom while a reply streams. Scrolling up pauses auto-follow immediately and shows a subtle `↓ Jump to latest` pill; returning to the bottom (or sending a new message) resumes `FollowEnd`.
- **User messages:** Clean surface card (`theme.Surface`, subtle border, `MaxWidth: 520pt` in PoC), selectable text.
- **Assistant replies:** Full-width Markdown using `markdown.Stream` during an active Turn and `markdown.View` once settled, with syntax-highlighted code blocks, block `Copy` button, and full cross-paragraph text selection (`F1.2`).
- **Tool call cards (`F1.5`, `CP4.3`):** Rendered inline inside the Turn in execution order:
  - Collapsed by default (one compact line: status dot, tool name, brief target/argument summary such as file path or command, and elapsed duration or outcome).
  - Expandable on click to inspect full input arguments and output/error text; failed calls use subtle error styling without breaking the stream.
  - No approval buttons anywhere on the card.
- **Compaction dividers (`F5.2`):** Subtle horizontal divider showing when Gotato closed earlier turns into a Segment, with a click target that opens the `Context` section in the Right Sidebar.
- **Live `Progress` (`CP4.3`):** Rendered inside the main conversation window (`ProgressView`, anchored directly above the Composer or inline with the active Turn), showing the step checklist (`✓` done, `●` active, `○` pending), progress bar, elapsed time, and tool-call count.
- **Errors & notices:** Non-intrusive inline notice bar (`InlineBanner` or `RunStatusNotice`) when provider config is missing/invalid, a Run fails, is canceled, or exceeds its deadline.

#### Floating Composer & Run controls (`F1.3`, `F1.6`)

Anchored at the bottom of the centered reading column as a single rounded card:
- **Auto-growing input:** `ui.TextArea` growing from 1 to 8 lines (`F1.3.2`). `Enter` sends; `Shift+Enter` inserts a newline.
- **IME safety (`O1`):** Composing input (such as Chinese pinyin candidate selection) is strictly preserved; `Enter` while composing selects the candidate and never dispatches a message (`TestEnterWhileComposingSendsNothing`).
- **Attachments (`F1.3.3`):** Clicking `+` in the footer or pasting an image/file attaches a removable chip strip inside/above the composer.
- **Composer footer bar:**
  - Left side: `+` (attach file/image), **`ModelSelector`** (`model · effort ▾`, `F4.1`, applied at the next Run), and **`ContextRing`** (`◯ 63.8%` clickable context occupancy indicator, `F5.1`, added in `CP4.4`).
  - Right side: primary circular **Send** (`→`) button when idle; during an active Run (`F1.6`), typing and pressing `Enter` queues a **Steer** (`SteerQueueBar` above the card, up to 8 messages), alongside explicit **Interrupt** (cancel model call, keep partial text, let active tool finish) and **Stop** (`■` / `Esc`, call `Abort`).

### 3. Right Inspector drawer (`CP4.4` · [F5](../features/F5-inspection.md))

Called **`Overview`** in the UI (`~300pt`, closed by default, toggled via header button, clicking `ContextRing` in the Composer footer, or `Cmd/Ctrl+I`). Uses clean stacked/expandable sections so everything attached to or modified by the Session is visible at a glance:

- **Context (`F5.1`–`F5.3`):** Occupancy summary & 5-part stacked bar (instruction, tool definitions, Segments, history, tool results), prefix hash, compaction count/status, and cumulative Turn/Session token usage & cost. Clicking expands full breakdown / Segment Recaps / per-Turn usage.
- **Changed files:** Files modified by the Agent during the Session with `+N -M` line summaries.
- **Files:** Files read, attached, or referenced during the Session.
- **Skills (`F4.2`):** Active `SKILL.md` skills loaded into the Session.
- **MCP servers (`F3.5`, `R4`):** Shared MCP servers with live connection status dots and tool counts.
- **Sub-agents:** Helper/child Sessions composed by the application and linked via `Session.Metadata` (`DESIGNS.md → 7`, keeping Gotato Runtime flat), showing status and allowing navigation into child Sessions.
- **Background tasks:** Running or completed background commands / async harness jobs with elapsed time and stop controls.

## Interaction states

| State | Conversation view | Floating Composer & controls | Header / Sidebars |
|---|---|---|---|
| **Idle** | Settled Markdown, collapsed tool cards, settled `ProgressView` (if present) | Editable draft; `+`, `ModelSelector`, `ContextRing`, circular `→` Send | No active indicator; `Overview` shows settled summary |
| **Streaming** | `markdown.Stream` appends deltas + live `ProgressView`; `FollowEnd` active unless scrolled up | Composer open for Steer; **Interrupt** & **Stop** visible | Running `●` on conversation row; live `Background tasks` / `Sub-agents` in `Overview` |
| **Tool running** | Inline tool card shows active state & tool name; live `ProgressView` ticks | Composer open for Steer; **Stop** cancels cleanly | Running `●` on row; `Changed files` / `Files` update live |
| **Steer queued** | Queued user message shown in `SteerQueueBar` above Composer | Further steers allowed up to queue limit (8) | Running `●` |
| **Settled (`completed` / `canceled` / `deadline_exceeded` / `failed`)** | `FinalMessage` replaces streamed draft; non-completed outcomes show clear status/error line | Ready for next prompt; `ContextRing` updates | `●` clears; `Usage` settles in `Overview` |
| **Config or model changed** | Active Run unaffected (`DESIGNS.md → 2`) | Next Run automatically snapshots updated model/effort & skills/rules/MCP | `InlineBanner` or `Settings` reflects next Run |

## Keyboard shortcuts (baseline draft)

Shortcuts follow platform conventions (`Cmd` on macOS, `Ctrl` on Linux/Windows) and will be finalized during `CP2`–`CP4` prototypes:

| Shortcut | Action | Scope |
|---|---|---|
| `Enter` | Send prompt (when idle) or queue Steer (when running); ignored while IME composing | Composer |
| `Shift+Enter` | Insert newline | Composer |
| `Esc` | Stop (`Abort`) active Run, or close open overlay | Window |
| `Cmd/Ctrl+N` | Start a new conversation | Window |
| `Cmd/Ctrl+K` | Open Quick Session launcher (`S5`, `F2.7`) | Window |
| `Cmd/Ctrl+\` | Toggle left conversation sidebar | Window |
| `Cmd/Ctrl+I` | Toggle right `Overview` sidebar | Window |
| `Cmd/Ctrl+C` | Copy selected text | Conversation / Overview |

## Typography, theme, and performance targets

- **Fonts:** System UI sans-serif for conversation prose and UI controls; system monospace for code blocks, tool arguments/outputs, file paths, and token counts.
- **Theme:** Light and Dark palettes driven by MyGo `ui.Theme` with high foreground contrast, `#ffffff` reading canvas, `#f7f7f8` / `#f4f4f5` chrome surfaces, and crisp 1px borders.
- **Performance (`GOALS.md`):** Streamed replies (`M5`) and scrolling through 1,000-message Sessions (`M6`) must remain smooth without frame drops, tracked by `I3`'s frame-time probe (`MYGO_FRAME_STATS`) against the [CP2.1](../plan/ROADMAP.md#cp21-acceptance-for-the-window) acceptance baseline.

## Prototyping workflow

Before building `CP2` or `CP4` views in `window/`, design variations are placed side by side in [prototype/](../prototype/README.md) for visual comparison and sign-off, after which `UIUX.md` and `window/` are updated to match the chosen design.
