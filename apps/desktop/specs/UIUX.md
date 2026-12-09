# Gotato Desktop — UI/UX Specification

> **Status:** Complete handoff baseline (2026-11-29). `window/` holds a first cut of `S1` to `S4`, `S6` and `S7`, and the app was opened on screen with a real model on 2026-11-30; `S5` is not built, and `S6` has no page of skills, plugins or MCP servers yet. This spec defines all screens (`S1`–`S7`), components, queues (`Steer` + `FollowUp`), `Context Profile`, the Config pages, OS/popover/right-click menus, and 7 state machines guiding `prototype/` and the window's checkpoints `CP5`–`CP12`. `S1` and `S2` are locked since 2026-12-08, at the [sizes below](#typography-theme-and-performance-targets); the other 5 screens are a direction, and each is settled with its checkpoint.

Gotato Desktop renders pure-Go native UI with MyGo (`github.com/egoist/mygo/ui`) — zero cgo and zero webview ([DESIGNS.md → 8](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)). All agent execution lives in the background Daemon cluster over HTTP/SSE ([../../../docs/harness/specs/ARCHITECTURE.md](../../../docs/harness/specs/ARCHITECTURE.md)).

## Contents

- [Design stance](#design-stance)
- [Screens inventory](#screens-inventory)
- [Component inventory](#component-inventory)
- [Window shell and layout](#window-shell-and-layout)
- [Context Profile (S7)](#context-profile-s7)
- [Settings and Config Pages (S6)](#settings-and-config-pages-s6)
- [Menus and Context Menus](#menus-and-context-menus)
- [State Machines and Transitions](#state-machines-and-transitions)
- [Keyboard shortcuts](#keyboard-shortcuts)
- [Typography, theme, and performance targets](#typography-theme-and-performance-targets)

## Design stance

- **Layout, controls and pictures over words:** The maintainer's rule. The window says a thing by where it stands, by a control or by a picture before it writes it: an icon beside a name, an SVG picture of each choice of a look (a size, the theme), a shape for a state. Words name what a picture cannot, and a page is never words alone. The person's own text, a message or a reply, is what the conversation reads, and is the one place where words lead.
- **Room parts rows:** The maintainer's rule. No line parts two rows of a list: room parts the groups, and a filled block holds what belongs together. The pages of Settings other than `Models` still part their rows by hairlines until each is drawn again.
- **Airy:** Generous whitespace, a centered reading column of `~660pt` (a narrow measure of about 80 characters), filled blocks in place of borders in the conversation, tabular figures.
- **One ground:** The side panes and the conversation share one neutral ground. A hairline alone parts the left sidebar from the conversation, and nothing parts the right one, whose cards have an edge of their own ([decision 009](../plan/decisions/009-the-window-is-one-neutral-ground-and-a-narrow-column.md)). The Composer and the popovers are the only things that float over it, and a card while it is dragged.
- **The person's words:** The window names things as the person does and never as the runtime does. A model shows under its name (`Sonnet 5.5`) and an effort as a word (`High`), a tool call as what was done (`Read`, `Edited`, `Ran`), a queued message by when it is taken (`when the task ends`). A process ID, a model ID, `Steer`, `FollowUp` and an `Activity` code stay out of the conversation; `Settings` may show them.
- **Nothing without a reason:** A ground, a mark, a number or a line of words is drawn only when it tells the person something. What went well says nothing: a finished tool call has no mark, a time under one second is not written, an empty ring has no number, and a control whose feature is not built is not drawn.
- **Soft colors:** No color is vivid or stands out hard from what is around it, since a glaring color frightens and tires the eye. A failure is a muted red and a warning a muted amber, and the mark and the words beside the color say what it is. A color is made as soft as small text in it can still be read.
- **Motion answers an action:** A fold, a panel, the sidebar and the Composer move over `150` to `220 ms`, ease-out, when the person acts. A message that is sent glides to the top of the stream, and the work folds under it when the model speaks. A file handed over, and the message that carries it, fade in over `160` to `200 ms`; with the system's Reduce Motion on they only fade and nothing of them moves. A dragged card goes to its spot, and the others make room for it, over `340 ms`; a card takes another size over `420 ms`, also as the Agent reports more steps. Both are springs with no bounce, and with Reduce Motion on they are done at once. Nothing loops but the live line of a Run and the mark of a running conversation, which pulse by repainting themselves alone. A reply's words show as they arrive, with no fade. Text fades over `16pt` at the upper and lower edge of the stream.
- **Conversations first:** Left sidebar holds `New conversation`, `Search`, the conversations under their Workspaces and folders, and `Settings` at its foot. There are no manual `Done`/`Archived` groups.
- **Controls stay where you type:** `+` attachment, the inline `ModelSelector` and `EffortSelector`, and dynamic Send/Queue/Interrupt/Stop actions live in the floating Composer footer.
- **Never block the person:** Zero tool-approval modals ([FEATURES.md → Not planned](../FEATURES.md#not-planned)). The live `ProgressCard` and inline tool call lines keep supervision immediate. That protects a person who watches and can judge a command; what protects one who cannot is open with the harness's tools.
- **OS theme native:** Palettes derive from `x.Theme()` (Light & Dark); prototypes explore options in [prototype/](../prototype/README.md).

## Screens inventory

| ID | Screen / view | Coverage & trigger | Checkpoint | Status | Prototype |
|---|---|---|---|---|---|
| `S1` | **Empty session** | A new conversation: one line, such as `What needs doing?`, and the floating Composer right under it, a little over the middle of the pane, with the `PlacePicker` under the Composer, which leaves as the first message is sent. The line is one of 100, another for each new conversation, in a random order that shows each once before any comes again. It is typed letter by letter, `40 ms` each, every letter at its place in the whole line, with a caret that fades once the line is whole; with less motion asked for it shows at once. The Composer moves to the foot with the first message | `CP5` | 🚧 | [s1-empty-session.html](../prototype/screens/s1-empty-session.html) |
| `S2` | **Conversation shell** | Centered `ui.List` stream (`F1.4`), Markdown + syntax highlight (`F1.1`), `ThinkingBlock`, selection/copy (`F1.2`), floating Composer (`F1.3`, `O1`) | `CP5`, `CP7` | 🚧 | [s2-conversation.html](../prototype/screens/s2-conversation.html) |
| `S3` | **Active Run & Queues** | `InlineBanner`, `ProgressCard`, `ToolCallLine` (incl. spilled `result:<call_id>`), `NoticeCard`, `CutOffReplyNotice`, `CompactionDivider`, `QueueBar` (`Steer` 0–8 & `FollowUp` 0–4), `SendModeMenu` | `CP8` | 🚧 | [s3-active-run.html](../prototype/screens/s3-active-run.html) |
| `S4` | **Full 3-pane workbench** | Conversation-only left sidebar + center pane (`SubAgentBreadcrumb` on child Sessions) + 7-section `OverviewSidebar` | `CP9`, `CP10` | 🚧 | [s4-workbench.html](../prototype/screens/s4-workbench.html) |
| `S5` | **Quick Session launcher** | `⌘K` lightweight overlay starting an isolated small-context Session (`F2.7`) with inline `ModelSelector` | `CP9` | ⬜ | [s5-quick-session.html](../prototype/screens/s5-quick-session.html) |
| `S6` | **Settings / Config Pages** | `⌘,` or `Settings`: the sidebar lists 4 pages (`Models`, `Appearance`, `Keymap`, `About`), each beside its icon, and the page stands in the conversation's place; a page holds its sections, and `Skills` and `Plugins` are not built | `CP11` | 🚧 | [models](../prototype/screens/s6-settings-models.html) · [skills](../prototype/screens/s6-settings-skills.html) · [mcp](../prototype/screens/s6-settings-mcp.html) · [appearance](../prototype/screens/s6-settings-appearance.html) |
| `S7` | **Context Profile** | `⇧⌘I` or `ContextCard` → `Open Context`: 5-part stack bar, 3 cache breakpoints, prefix hash hit/diff, Wire Stack preview, Compactions, per-Turn & Sub-agent cost table. The Wire Stack preview is not built | `CP10` | 🚧 | [s7-context-profile.html](../prototype/screens/s7-context-profile.html) |

## Component inventory

The table lists every component. Their wireframes, in every state, are the pages of [prototype/parts/](../prototype/README.md#parts).

| Component | Area | Role, data source & interactive states | Checkpoint | Status |
|---|---|---|---|---|
| `AppShell` | Shell | 3-pane container that zooms whole, from `80%` to `200%`, and makes room for the conversation as the window narrows or zooms ([Window size and zoom](#4-window-size-and-zoom)) | `CP5` | 🚧 |
| `SessionHeader` | Shell | Left sidebar toggle, title (or `SubAgentBreadcrumb`: `← Parent / Sub-agent`) with the folder of the conversation under it, which a click shows in the Finder, a `…` menu when a conversation is open (`Rename`, `Copy as Markdown`, `Export as Markdown…`, `Open Context`, `Compact now`, `Delete`), `Overview ⌘I`. The breadcrumb is not built | `CP9` | 🚧 |
| `InlineBanner` | Shell | Non-blocking line over the Composer, the one place that says how the Daemon stands when something is wrong: SSE reconnect (`after_seq`), RCU config change, missing API key | `CP9` | 🚧 |
| `ConversationList` | Left | `New conversation`, the `ViewPanel` button beside it, `Search` under them, a `ui.List` of Sessions (`SessionRow`) under the headers of their groups, `Settings` pinned at the foot. A folder's header has its icon and name, with the parent's name after it where two folders share one; a click folds the group, whose header then shows a chevron and its count. Before the count stands the mark of what asks for the person most in it, as the cards have it: a failure not looked at, else a result not looked at, else a Run. With the pointer or the keyboard on it, a plus starts a conversation in the folder. The group of a conversation that is opened unfolds | `CP9` | 🚧 |
| `ViewPanel` | Left | Opens under its button and over the conversation, so the list stays in view, and stays open while the person chooses. `Group by`: Folder, Date, None. `Sort by`: Recent, Created, Name, which orders the groups of folders too. `Show`: All, Running, 7 days, 30 days. `Size`: Full, Compact, Minimal. The first of each is the default, but for `Size`, where it is Compact, and the choices and the folded groups are kept in `~/.gotato/window.json`. While `Show` hides conversations, the button stays filled and the list ends with `12 not shown`, whose click goes back to All; the open conversation and a running one always show | `CP9` | 🚧 |
| `WorkspaceHeader` | Left | The named Workspaces head the list when it is grouped by folder, also one with no conversation yet, each with an icon of two sheets. A click on the name opens the `WorkspaceView`, whose header keeps the ground of a selected row. A chevron after the name folds the group; it shows under the pointer or the keyboard, and always on a folded group. The plus, the count and the mark are those of a folder. Elsewhere a conversation has the Workspace's name on its second line | `CP9` | 🚧 |
| `WorkspaceView` | Center | In the conversation's place, in its column. The name, which a click turns into a field; `New conversation`; `Folders`, each with its path, `Reveal in Finder` and `Remove` under the pointer, or `Not available`, and `Add folder…`; `Rules`, a field that saves by itself `800 ms` after the last key and when it is left; `Skills`, each with the folder it comes from; `Delete Workspace`, with a second step that says the folders and conversations stay. When the Agent changed the rules while the person typed, nothing is overwritten: the person takes the new text or keeps theirs. `Esc` closes it. A new one asks for a name and its folders, and nothing is written before `Create` | `CP9` | 🚧 |
| `SearchView` | Center | In the conversation's place, in its column, opened by `Search` in the sidebar, which is then filled, or `⇧⌘F`, and left with `Esc` or `Close`. A field; under it four buttons, each a `ui.Menu` of letters: `Sort by` (Recent, Most matches, Created), `Updated` (Any time, Past week, Past month), `Said by` (Anyone, You, Agent), which the Daemon filters, and `Where` (All places, then each Workspace and folder found, with how many). Each says its choice, and one set otherwise than at first is filled. Then a quiet line: what a search looks in, how many conversations and matches it shows and how many the filters hide, or why it could not look. Then each conversation shown, in the order chosen, under a hairline: a conversation icon, its title, its age and its Workspace or folder after their icon, then the sentences of its first 3 messages or replies that hold the words, each after the icon of the person or of the Agent, with `+ 2 more` for the rest. The words are marked in the text's color, a little heavier, on the gray of a selected row. It asks the Daemon `200 ms` after the last key. A click on a sentence opens the conversation at that match, with `Find in conversation` holding the words; one on the title opens it at its first match, and `Enter` opens what was found first. The words and what was found stay, and the view looks again each time it opens | `CP9` | 🚧 |
| `PlacePicker` | Composer | The button under the Composer of a new conversation, and its panel: the named Workspaces, the 5 folders worked in last, `Choose folder…` and `New Workspace…`, with a check mark on the one in use | `CP9` | 🚧 |
| `SessionRow` | Left | A card that says what the conversation does, in the color of its state: soft blue with a ring that pulses while it runs, sage with a tick for a result the person has not looked at, muted red with a dot for a failure not looked at. Any other has no ground and no mark. The open one has the gray of a selected row in place of its state's ground, and keeps its mark. The mark stands in the column of the folder's icon, so a title never moves. `Compact`, the default: a running one says what it does and `3/5` of its steps, and a new result is 2 lines of it; the rest is a title and an age. `Full` adds the state or the step in words, and the last text, also for a quiet one. `Minimal` is the title, and the age in the state's color. Grouped by date or not at all, a card names its folder under the title, but for `Minimal`. A result is looked at once its conversation shows in the window the person works in, not behind another app, or after 7 days, which `~/.gotato/window.json` keeps. The window follows every conversation that runs, also one never opened. Right-click menu: `Rename` (the title becomes a field; `Enter` keeps, `Esc` leaves), `Fork`, which copies all of it, `Copy the Session ID`, `Delete`; `Fork` and `Delete` are off while it runs. A title the person gave is kept over the Agent's | `CP9` | 🚧 |
| `QuickSessionLauncher` | Overlay | `⌘K` centered card for 1-step isolated small-context Session (`F2.7`) | `CP9` | ⬜ |
| `SettingsPanel` | Modal/View | `S6`, opened from `Settings` or `⌘,`, left with `Esc` or `‹ Settings`. The sidebar lists the pages in the conversations' place, each beside its icon, under `‹ Settings`, and the page that is open stands in the conversation's place, centered as its column. A page is its title and its sections, each under its icon and name where the page has several, and a section is groups of rows, a row its name on the left and its value or control on the right, with quiet actions at its end (`Open`, `Reveal in Finder`). A choice of the window's look is a segmented control whose ways are each a mark and a name. The 4 pages are built; `Skills` and `Plugins` wait for the harness | `CP11` | 🚧 |
| `ContextProfileView` | Modal/View | `S7` in the conversation's place, titled `Context`, opened by `⇧⌘I`, the menu, or the details of the `ContextCard`, left with `Esc`: tokens of the window, a line when the last request could not reuse the cache, the 5 parts as one bar and one row each, a table of every request (input, cache read, cache write, output, first token, cost) with totals and the cache rate, the compactions, `Copy as JSON` and `Compact now`. The Wire Stack preview is not built | `CP10` | 🚧 |
| `MessageList` | Stream | Virtualized `ui.List` with one row for each message of the person and all that answers it. The newest message stands `20pt` under the top of the stream, and its row is at least as tall as the view, which is the room for what comes; the stream then follows the work (`FollowEnd`), and stands still under a text ([F1.4](../features/F1-conversation.md#f14-long-conversations)). The `↓ Jump to latest` pill shows while the end is out of view. The `Back to current version` pill stands to its left while another version of the conversation shows. The tool calls, the reasoning and what the model said between a message and the final reply are one run of work: while it goes every line shows, the running one pulses and counts its time, and a `Working` line stands in when no tool call runs; once it is over it folds to one line (`Worked for 41s`) that a click unfolds, and a hairline parts it from the reply. What the fold takes in closes over the same `200 ms`. A thought alone shows as its own line | `CP5` | 🚧 |
| `Outline` | Stream | At the left of the pane, in the middle over the Composer at rest, where it stays as the Composer and what stands over it grow. It shows with two messages of the person or more: a line for each, `10pt` long, `1.5pt` thick and `10pt` apart, the one in view `16pt` long in the text's color and the others at `20%` of it. At most 14 lines show, those around the message in view, and 3 fade at an end with more. The pointer at rest on them for `120 ms` opens a list of the messages beside them, at most 10 rows high, which fades over one row toward an end with more. Under them `Previous message` and `Next message`, `22pt` high. The stream takes `260 ms` to a message, and one far away is brought near first. Not shown where the margin beside the column is under `61pt` ([F1.4](../features/F1-conversation.md#f14-long-conversations)) | `CP5` | 🚧 |
| `UserBubble` | Stream | Right-aligned `theme.Surface` card with selectable text, right-click actions and a `MessageBar`. Its files stand over it: an image in its own shape (`200pt` high alone, `132pt` among several), a document as its first page with its name, any other file as one line with its icon, name and size. A mark is a small filled box in the text, as in the Composer, that opens its file, and a message of marks alone shows its files and no card. A message with files fades in where it stands once it is sent | `CP5` | 🚧 |
| `MessageBar` | Stream | One quiet row under a message, which shows only with the pointer on the message or the keyboard in the row, and keeps its room so that nothing moves. Under the person's message: its time, `Copy`, `Edit`, `Rewind to here` and `Fork from here`, the last three only on a message that started a Run; `Edit` and `Rewind to here` are off while one goes. At its end, and always in view, a message that was sent anew has `‹ 2 / 2 ›`: arrows `20pt` wide with an icon of 12, muted where there is no further version, and off while a Run goes. Under a reply: `Copy` and its time | `CP5` | 🚧 |
| `ThinkingBlock` | Stream | One line of text fed by `reasoning_delta`: `Thinking` while it arrives, `Thought for 4s` once the Turn settles; a click unfolds the reasoning in a filled block | `CP5` | 🚧 |
| `AssistantMarkdown` | Stream | Full-width prose (`markdown.Stream` → `markdown.View` on settle), syntax-highlighted code + `Copy` button, and a `MessageBar` | `CP5` | 🚧 |
| `ToolCallLine` | Stream | One line of text with no ground and no mark: what was done (`Read`, `Edited`, `Ran`, `Viewed`, `Searched the web for`; `Reading`, `Running` while it goes), the target in the code font, a file the person handed over by its name in the text (`Image 1`), and one fact only when there is one (`+42 −118`, `exit 1`, `failed`, a time of a second or more). A failed call is red. A click unfolds a filled block with the output/error and the spilled `result:<call_id>` page reader; 0 approval buttons | `CP8` | 🚧 |
| `CutOffReplyNotice` | Stream | Muted line under a reply that was cut off, with what the model is told after it: that the reply stops there, and why (an interrupt, a stream error, a time limit). Built as a line `Interrupted` under the muted reply; what the model is told is not shown | `CP8` | 🚧 |
| `NoticeCard` | Stream | Subtle system pill for `time_away`, Sub-agent completion `Notice`, and `continue` notices. The pill is built, with the text of the notice | `CP8` | 🚧 |
| `CompactionDivider` | Stream | Horizontal Rule showing closed Segment token delta; a click unfolds under it the text the model is sent in place of what was closed | `CP10` | 🚧 |
| `RunStatusNotice` | Stream | Terminal Run notice (`canceled`, `deadline_exceeded`, `failed`, `interrupted_crash` honest `SIGKILL` recovery card) | `CP8` | 🚧 |
| `SizeHint` | Composer | One filled block over the cards, in an open conversation at rest, when another size to compact at would have served the person better: `Compact Opus 5.5 at 300k instead of 400k?`, under it what it changes as three figures (`Cost −6%`, in green, `Time +3%`, `Compactions +32%`), and at its end `Use 300k` and `×`. Either answer ends it for that model | `CP11` | 🚧 |
| `QueueBar` | Composer | One block under the cards: a `Queued` header, then one line per pending message with its text, and when it is taken (`when the task ends`, `interrupts`) if that is not the next step; `Edit` and `Remove` show in place of that note on hover and on keyboard focus, and a right click has them too; queue-full alerts | `CP8` | 🚧 |
| `ComposerInput` | Composer | Floating card: `AttachmentStrip`, 1–8 line IME-safe `ui.TextArea`, `+`, `ModelSelector`, `EffortSelector`, `RunControls`, `SendModeMenu`. While the next message takes the place of an earlier one, a line at its top says so, with `Cancel`, and the part of the stream it leaves behind is faint | `CP7` | 🚧 |
| `AttachmentStrip` | Composer | The files the text names, over it. In the text a mark is a filled box with an icon for an image, a file or a folder and a name (`Image 1`), in the text's color, and no line breaks inside it. Over the text each file is a `64pt` square, with the file's picture or its icon and name, and the number of its mark once there are several. The pointer on a square shows its `×`, and as it moves there the mark in the text fills with the solid color; a square that slides under a pointer at rest lights nothing. While files are dragged over the conversation, a thin ring stands around the card and a small pill, `Drop to attach`, rises onto its upper edge; what the card holds stays in view. The card opens as the first file comes and closes as the last one leaves. A square is laid down from `1.1` of its size, one that is taken out shrinks away, and those beside it close the gap. A square waits `400 ms` for its picture before it shows a name instead | `CP7` | 🚧 |
| `ModelSelector` | Composer | Footer button that names the model after its provider, both muted but the model's name (`Anthropic / Sonnet 5.5`), also when one provider alone is connected, with no chevron: the ground under the pointer says it opens. A provider's name past `120pt` is cut. It applies from the next Run (`DESIGNS.md → 2`). Its panel lists the offered models under their provider when more than one is connected, and nothing else ([decision 020](../plan/decisions/020-the-effort-is-set-apart-from-the-model.md)) | `CP7` | 🚧 |
| `EffortSelector` | Composer | Footer button beside the `ModelSelector` that names the effort as a word (`High`), muted and leaning `4°` to the right so that it reads apart from the model's name, with no chevron. Its menu lists only the efforts the chosen model takes, with a check mark on the one in use, and closes as one is picked. A model that takes one effort shows it as words alone, with no ground and no menu, and one that takes none shows nothing; the button and the words fade in and out over the time of a fade as such a model is picked, and keep to the model's name as it takes another width. A model that does not take the effort chosen gets `High`, else its least. It applies from the next Run | `CP7` | 🚧 |
| `RunControls` & `SendModeMenu` | Composer | Idle: circular Send. Active Run: circular `Stop`; once the person types, circular Send (queues a `Steer`) beside it and `SendModeMenu` (`Steer` / `FollowUp` / `Interrupt`) | `CP8` | 🚧 |
| `OverviewSidebar` | Right | Collapsible `~300pt` panel (`⌘I`, off by default) of cards, `14pt` from its edges and `8pt` apart: `Context`, `Progress` when the person puts it there, `Changed files`, `Background`, `Cost`, `Cache`, `Files`, `Extensions`, `Sources`, the last five small until the person gives them another size; `MCP servers` and `Sub-agents` wait for the harness. A card shows once it has something to say. Each card is designed on its own | `CP10` | 🚧 |
| `Card` | Right, Composer | One subject with a hairline around it, corners of `10pt` and no ground. In the `OverviewSidebar` it has three sizes: small is one figure, medium adds the one thing that matters most, large says all. Over the Composer it has two: one line, which is its small size, and large; a medium card that goes there becomes one line, and while the window is lower than `600pt` every card there stands as one line, with its sizes off in its menu. In the sidebar two small cards fill a row; over the Composer the small cards stand in one line `28pt` high, under the others, and a large one is as wide as the column. The layout is one for all conversations, kept in `~/.gotato/window.json`. A click opens its details beside it, and a right click its sizes and the way to the other place. A drag lifts the card, with a shadow and no tilt and no wider than the sidebar's cards; its spot is filled faintly where it would land, and the others make room. Over the conversation it goes over the Composer, and within `56pt` of the window's right edge it opens a sidebar that does not show, which closes again if the card is not dropped there. Escape, or a drop outside the window, takes it back. Its lower right corner resizes it, the upper right one over the Composer: the card takes the size whose corner is nearest to the pointer. The corner shows a mark under the pointer, except on a small card over the Composer, which has no room for one | `CP10` | 🚧 |
| `ContextCard` | Right, Composer | Small: `12% / 400k`. Medium: the same at the end of its title, and the bar of the 5 parts. Large: under the bar, the parts the request holds in two columns, each with its tokens. The figure turns amber from 75% on and red from 90% on. Its details: the tokens, the bar with one row per part, `Open Context` and `Compact now` | `CP10` | 🚧 |
| `ProgressCard` | Composer, Right | The steps the Agent reported, large and over the Composer until the person moves it. Small: `2 / 5`, and over the Composer the step under way before it, which is cut when the line is full. Medium: the count at the end of its title, and the step under way. Large: one step per line (`✓` struck through, `●` `○` `!`), 6 at once; more scroll, with the one under way in the middle and a fade over one row toward an end with more. No bar, no percentage and no `Activity` code. Its details: every step with its whole text | `CP8` | 🚧 |
| `FilesCard` | Right, Composer | The files the conversation changed, from the first one on. An icon tells what happened to a file, a small square with a plus (new, green), a dot (changed, gray) or a minus (deleted, red), and the pointer on one says it in words. Small: how many files, and how many of each kind; over the Composer the kinds alone, after its name. Medium: the total with the lines added and removed, and a line for each kind with its own. Large: under the total, every file with its name, its folder and its lines, in two columns where there is room, 6 in view; more scroll, with a fade. Only the total is in color. A kind with no file is left out, a file only a command changed has no lines, nor has a deleted one, and those a command counted and did not name are in the total alone. A click on a file opens an image or a document and shows any other in the Finder, and a deleted one takes none. Its details: the kinds in words, and every file | `CP10` | 🚧 |
| `TasksCard` | Right, Composer | The background tasks of the conversation, titled `Background`. Each state has an icon in a ring: running (green), done, stopped (a signal ended it) and failed (red), and one with no task is left out. Small: how many there are, with the states counted. Medium: the states at the end of its title, and the tasks that run, at most 3, each with the time it has run; with none running, the one that ended last. Large: every task, its time under its command, in two columns over the Composer, 6 at once. Those that run come first, then the last to end. `Stop` shows on a running task under the pointer or with the keyboard in its row. A click on a task opens its log. Its details: the states in words and every task | `CP10` | 🚧 |
| `CostCard` | Right, Composer | What the conversation cost, shown once the model's rates are known. Small: the total. Medium: output, input and cached, one to a line, each with a colored square, its share and its money. Large: a bar of the three, the three, then what the money went to, each with an icon: the conversation, images, files, commands, the web, compaction; one column in the sidebar, three over the Composer. Its details: the same, and `Open Context` | `CP10` | 🚧 |
| `CacheCard` | Right, Composer | The share of the input that was read from the prompt cache, and in every size, beside a clock, how long the cache still lasts: gray, amber in its last 10 minutes, `Expired` once it is over, `Compacted` after a compaction, and absent for a model whose provider states no time. Medium: read, written and not cached, each with its share and tokens. Large: smooth curves of the three shares over the latest 24 requests, with no axes, the three, then the misses, why the last one happened and what the cache saved; three columns with their rows in line over the Composer. The pointer on the curves says a request's true shares. Its details: the same, and `Open Context` | `CP10` | 🚧 |
| `UsedCard` | Right, Composer | Three cards of what the conversation used: `Files` it read (documents, spreadsheets, images, code, other), `Extensions` (the skills it loaded) and `Sources` (web pages and searches). Small: how many, and the kinds as icons with counts, the 3 largest where not all fit. Medium: a line for each kind. Large: every one, the last used first, its name over its folder, its host, `Skill` or `Search`, in two columns over the Composer, 6 at once. A click opens a file as the `FilesCard` does and a web page in the browser. Its details: the kinds in words and every one | `CP10` | 🚧 |
| `ContextMenu` | Global | The right-click menus and the header's `More` menu, drawn in the window. The highlight of a row is the gray of a selected row. Each entry ends with a letter in the muted color, and while the menu is open that key runs the entry, whatever the input method; no two entries of a menu share one. A disabled entry's letter and an unknown one do nothing, and a letter held down runs its entry once and types nothing. One action has one letter wherever it can: `R` Rename, `D` Delete, `C` Copy, `M` Copy as Markdown, `F` Reveal in Finder or Fork, which no menu has both of, `O` Open. Built on a conversation's row, a folder's header, a message, a queued message, a reply, a tool call, a card and its rows, and a model in Settings | `CP5` | 🚧 |

## Window shell and layout

```text
┌─────────────────────┬────────────────────────────────────────────────┬─────────────────────────────┐
│  Sidebar (~236pt)   │  SessionHeader                                 │  Overview (~300pt, off def) │
│  [New conversation] │  [◧] Title (or ← Parent / Sub) [⌘I Overview][⋯]│  Context         63% / 200k │
├─────────────────────┼────────────────────────────────────────────────┤  [5-part bar]               │
│  Conversations      │  Centered Reading Column (~660pt max)          │  ▾ Changed files (5) +52 -4 │
│   ● Refactor   now  │    UserBubble                                  │    UIUX.md · FEATURES.md    │
│     Fix IME    12m  │    Thought for 2s    ← ThinkingBlock           │  ▸ Files (8 referenced)     │
│     Bench RSS  2h   │    Read  specs/UIUX.md       ← ToolCallLine    │  ▸ Skills (2 loaded)        │
│   ◌ Old task   3d   │    AssistantMarkdown                           │  ▸ MCP servers (3 connected)│
│                     │    ─── Segment #1 compacted (32k → 4k) ───     │  ▸ Sub-agents (2)           │
│                     │  ┌─ Progress ───────────────────────── 2 / 3 ─┐ │  ▸ Background (1)           │
│                     │  │ ✓ Read docs                               │ │                             │
│                     │  │ ● Draw pages                              │ │                             │
│                     │  │ ○ Check links                             │ │                             │
│                     │  └───────────────────────────────────────────┘ │                             │
│                     │  ┌─ Queued ──────────────────────────────────┐ │                             │
│                     │  │ check mobile                              │ │                             │
│                     │  │ test                   when the task ends │ │                             │
│                     │  └───────────────────────────────────────────┘ │                             │
│                     │  ┌───────────────────────────────────────────┐ │                             │
│                     │  │ Composer (1–8 lines, IME-safe)            │ │                             │
│  [Settings]         │  │ [Anthropic / Sonnet 5.5] [High]   [■ ▾ ↑] │ │                             │
└─────────────────────┴────────────────────────────────────────────────┴─────────────────────────────┘
```

### 1. Left sidebar (`CP9` · [F2](../features/F2-sessions-and-workspaces.md))

- `New conversation`, `Search` (`SearchView`), the conversations, grouped by the folder they work in unless the person chose otherwise, and `Settings` (`S6`) at the foot. While Settings show, the sidebar lists their pages in place of all of these, and folds as it does with the conversations. The sidebar says nothing about the Daemon: `InlineBanner` does when something is wrong.
- Clicking a dimmed `set_aside` row triggers lazy disk reload with a brief inline skeleton while restoring the full `Record`.

### 2. Center conversation pane (`CP5`, `CP7`, `CP8` · [F1](../features/F1-conversation.md))

- **Rich Turn blocks:** User bubble → collapsible `ThinkingBlock` (`reasoning_delta`) → inline `ToolCallLine`s (with spilled `result:<call_id>` paged viewer `"Read next page"`) → `AssistantMarkdown` (`FinalMessage` replaces streamed draft cleanly). Interruptions show `CutOffReplyNotice` under partial output; asynchronous `time_away` / sub-agent / `continue` injections render as `NoticeCard`; crashes show `RunStatusNotice` (`interrupted_crash`).
- **In-flight Run Controls & Queues (`Steer` / `FollowUp` / `Interrupt` / `Stop`):**

| Action | Shortcut | Max Queue | When it takes effect | Model Context effect | Drop / Overflow behavior |
|---|---|---|---|---|---|
| **Prompt** (idle) | `Enter` | — | Starts a new `Run` | Starts Round 1 | — |
| **Queue `Steer`** | `Enter` (while busy) | `8` (`MaxSteerMessages`) | Lands at next **Turn boundary** (after current Turn's tool results) | Appends as new user Round inside same Run | `9th` refused with inline toast `queue_full`; pending queue drops with explicit Event reason (`commit_failed` / `run_ended` / `draining` / `session_closed` / `writer_failed`) |
| **Queue `FollowUp`** | `⌘/Ctrl+Enter` or `SendModeMenu` | `4` (`MaxFollowUpMessages`) | Waits until current Run would **settle** (`no pending Steers`), then runs inside same Run | Appends after settlement Turn without cutting active tools or thinking | `5th` refused (`queue_full`); drops on `Stop` (`run_ended`) or `draining` |
| **Interrupt** | `Alt+.` or button | Immediate | Cuts in-flight **model call** immediately; active **tool finishes first** | Partial reply kept in the Record, and the model reads it with a notice of the interrupt (`CutOffReplyNotice`); queued input enters next Turn | Active tool write never torn in half |
| **Stop (`Abort`)** | `Esc` or `■ Stop` | Immediate | Cancels `ctx` across model, tool, and store | Commits prior Steps + `abort_requested`; Run settles `canceled` | Remaining `Steer`/`FollowUp` items drop with reason `run_ended` |

- **`QueueBar` UI:** One block under the cards and right over the Composer, never joined to another: a `Queued` header, then one line per message, cut to one line of text. A message taken at the next step shows its text alone; one taken later says when at the end of its line, in the muted color (`when the task ends`, `interrupts`). Hovering a line, or moving the keyboard into it, shows `Edit` (takes the text and its files back into the Composer, above what it holds) and `× Remove` in place of that note: 24 points each, an icon of 14 in the muted color, the last one ending where the text does. A message that interrupts has neither.
- **`ProgressCard`:** Stands over `QueueBar` as a checklist until the person gives it another size or place. The person alone does, and it leaves when the Agent reports an empty list. The time a Run has taken shows in the live line of its work.

### 3. Right Inspector drawer (`CP10` · [F5](../features/F5-inspection.md))

Toggleable via `⌘I` or the header button. Shows live ledger for active Session:
- **Context (`F5.1`–`F5.3`):** the `ContextCard`, the `CostCard` and the `CacheCard`, each with `Open Context` (`S7`) in its details.
- **Changed files:** the `FilesCard`. A view of what changed in a file is not built.
- **Files, extensions and sources:** the three `UsedCard`s.
- **MCP servers (`F3.5`):** Pooled server dots (`connected`/`draining`/`error`) + active tool count + RCU ref state.
- **Sub-agents:** Child `core.Session`s linked via `Session.Metadata` (`DESIGNS.md → 7`), showing title, objective activity dot, cost, and click-to-open with `SubAgentBreadcrumb`.
- **Background tasks:** the `TasksCard`.

### 4. Window size and zoom

`⌘=` and `⌘−` zoom the whole window a step (`80%`, `90%`, `100%`, `110%`, `125%`, `150%`, `175%`, `200%`), and `⌘0` brings it back to `100%`; the View menu has the same three, and the zoom is kept in `~/.gotato/window.json`. A zoom lays the window out in fewer points and draws it sharp, so it makes room as a small window does. The table gives what makes room, in points of the zoomed window.

| When | What makes room |
|---|---|
| The conversation beside the sidebar and an open `Overview` would be narrower than `560pt` | The sidebar folds, and comes back with the room; `⌘\` shows it until then |
| The window is lower than `600pt` | The cards over the Composer stand as one line |
| A row of `S6` would be too narrow for its name and its control | The row's name takes two lines before its control is cut |

The sidebar and the `Overview` sliding over the conversation, with a backdrop, in a narrow window are not built.

## Context Profile (`S7`)

Opened via `⇧⌘I`, the `…` menu, or `Open Context` in the details of the `ContextCard`.

```text
┌─ Context Profile · Session: Refactor Daemon (⇧⌘I) ────────────────── [Copy JSON] [Compact Now] [×] ┐
│  12,480 / 200,000 est. tokens (6.2%) · Threshold 75% · Cache Key: gotato-8f2a… · Next Compact: No    │
│  Prefix Hash: 0x91c4e2a0  [✓ Cache Hit vs Turn 11]   Notice: live inspect unavailable mid-Run       │
├──────────────────────────────────────────────┬──────────────────────────────────────────────────────┤
│  5-Part Stack (Breakpoints 1–3)              │  Usage & Cost Ledger (Turn & Sub-agent)              │
│  [Sys 8%] [Tools 24%] [Seg 0%] [Hist 51%] [Res 17%]   #  In / CacheRd / CacheWr / Out   TTFT   Cost │
│  1. System & Rules       1,020 tok  (BP 1)   │  T1  4.2k /   0   /  4.2k  /  380  0.6s $0.008      │
│     Global AGENTS.md + 1 Tag Note (if active)│  T2  4.9k / 4.2k  /  0.7k  /  620  0.3s $0.006      │
│  2. Tool Definitions     2,980 tok  (BP 2)   │  Sub-agent (Research): 8.1k / 6.0k / 0  $0.011      │
│     4 Env · 5 Proto · 12 MCP (3 unloaded)    │  ─────────────────────────────────────────────────   │
│  3. Segments & Recaps        0 tok           │  Compaction History                                  │
│  4. Conversation Hist    6,350 tok  (BP 3)   │  • No closed Segments yet (or Seg #1: 38k→4k, -89%)  │
│  5. Tool Results         2,130 tok           │    [Expand Recap text & excluded message range]       │
│     ↳ spilled result:<call_4> (read via bash)│                                                      │
├──────────────────────────────────────────────┴──────────────────────────────────────────────────────┤
│  Wire Stack Preview ("What the model sees" — Structured / Raw Wire JSON)                            │
│  ▾ [BP1] System  ▾ [BP2] Tools (sorted ID)  ▾ [Messages …]  [BP3] Latest Msg (<tags> escaped)       │
└─────────────────────────────────────────────────────────────────────────────────────────────────────┘
```

- **Data contract:** Reads Runtime's `context_built` (`parts`, each a kind, a name and tokens, summed into the five sections above; `prefix_hash`), live `inspect` when idle (shows subtle non-blocking note when `busy`), Record Segments/Recaps, and Daemon `pricing.yaml` math.

## Settings and Config Pages (`S6`)

Opened via `Settings` or `⌘,`. The sidebar lists the pages, each beside its icon, under `‹ Settings`, which goes back to the conversations, and the page stands in the conversation's place, centered as its column. The 4 pages are grouped by what they change: `Models`, the models and when their conversations compact; `Appearance` and `Keymap`, how the window looks and its keys; and `About`, the version and the folders the app keeps. The rule files (`AGENTS.md`) have no page, and neither has a switch of the Agent's own, such as the web search: the Agent changes them when the person asks. `Skills` and `Plugins` each get a page of their own once the harness can turn a skill on or off and has plugins, and where the MCP servers show is open. A page is its title and its sections, each under its icon and name where the page has several, with no banner over it; `Models` holds two parts of its own, `Providers` over `Models`, and a menu at the end of its title. The table lists the sections in the order of the sidebar.

| Page → section | Displays & edits | Direct actions |
|---|---|---|
| **1. Models → Providers** | A filled block of the providers connected or named in the models file, each a row of its mark (the first letter of its name), its name and how it connects (`API key`, `Signed in`, `No key yet`), or in red what went wrong with it. Then `Popular`, a block of those not connected among the ChatGPT plan, Anthropic, OpenAI, Google and OpenRouter that the catalog has, each with a note where one helps (`No API key needed`, `Every model with one key`) and `Sign in` or `Add key`; the key is typed in a masked field that opens in the provider's row. The block ends with `Find another provider`, a search of the catalog whose providers are connected the same way, and `Something else? Ask the agent`, a new conversation whose Composer asks the Agent for the provider. A sign-in says in the plan's row that it waits for the browser or how it failed; once something connects on a page opened with nothing connected, a line over the providers says so and offers `Start a conversation` | `Add key`, `Sign in`, `Start again` / `Try again`; a connected provider's menu: `Change key`, `Remove key`, or `Sign in again` |
| **Models → Models** | The models of the connected providers in one filled block, each provider's under its mark, its name and how many the Composer offers (`2 of 8`), its columns headed by icons. A row holds the name, the window, the cost as one to four `$` with the rates in its tooltip, where its conversations compact, `Default` or, under the pointer, `Make default`, and the switch that offers it in the Composer. The size is the one the person stated, in the color of text, or the default, muted (`100k`, or `Nearly full`); under the pointer it is a box to type one in (`250k`, `1M`), and an empty box gives the default back; a smaller size that would have served the person better stands beside it in green. A provider of more than 10 models lists those turned on and `Show all 12` | `Make default` (also a right click), the switch, the search of the models, the suggested size; the page's menu: `Suggest sizes` with how many compactions it still needs, `Open models.json`, `Open the key file`, `Refresh the catalog` |
| **2. Appearance** | One row per choice, its ways a segmented control of marks and names: the theme (`System` a half-filled circle, `Light` a sun, `Dark` a moon), the text size of the conversation (`Small`, `Default`, `Large`, each an `A` at its size), and long code lines (`Scroll`, `Wrap`, each a mark of lines). Each applies at once and is kept in `~/.gotato/window.json` | — |
| **3. Keymap** | Complete shortcut cheatsheet in two groups, the composer's keys and the window's, each action with its keys as keycaps | — |
| **4. About** | The version, and the folders where the conversations, the logs and the configuration are kept, each with its path. The Daemon's process ID, its socket and what keeps it alive are a developer's facts and are not shown | `Open` on each folder |

## Menus and Context Menus

### OS Top Menu Bar

The bar below is the one of macOS. On Windows and Linux the menus sit in the window, `Ctrl` takes the place of `⌘`, and a file is shown in its folder rather than in the Finder; the menus there are open.

| Top Menu | Items (with non-obvious semantics explicit) |
|---|---|
| **Gotato** | About Gotato Desktop · Settings… (`⌘,`) · Context Profile (`⇧⌘I`) · Check Updates · **Detach & Quit Window (`⌘Q`)** · **Quit & Drain Daemon (`⌥⌘Q`)** |
| **File** | New Conversation (`⌘N`) · Quick Session (`⌘K`) · Attach Files… (`⌘O`) · Open Config Folder · Export Conversation (Markdown / JSONL) · Close Window (`⌘W`) |
| **Edit** | Undo / Redo · Cut / Copy / Paste · Copy as Markdown · Paste as Quoted Context · Find in Conversation (`⌘F`) |
| **View** | Toggle Left Sidebar (`⌘\`) · Toggle Right Overview (`⌘I`) · Context Profile (`⇧⌘I`) · Search (`⇧⌘F`) · Jump to Bottom (`⌘↓`) · Expand/Collapse All Tool Calls · Actual Size (`⌘0`) · Zoom In (`⌘=`) · Zoom Out (`⌘−`) |
| **Session** | Rename Title · Fork Session · Queue FollowUp (`⌘↩`) · Interrupt Turn (`⌥.`) · Stop Run (`Esc` / `⌘.`) · Compact Context Now (when idle) · Navigate to Parent (`⌘[`) |
| **Window** | Minimize · Zoom · Bring All to Front |
| **Help** | Keyboard Shortcuts (`⌘/`) · Open Daemon Diagnostics / Store Logs · Report Issue |

### Inline Popover & Dropdown Menus (6)

1. **`ModelSelector` popover:** Models by name, grouped by configured providers + `"Applies from next Run"` footer note when mid-Run.
2. **`EffortSelector` menu:** The efforts the chosen model takes, least first (`Low` / `Medium` / `High` / `Extra high` / `Max`), each a row with a check mark on the one in use.
3. **`+` in the Composer:** opens the system's file dialog, with no menu between. A folder is dropped or pasted, and an image pasted with `⌘V`. Insert Workspace File (`@` fuzzy search) is not built.
4. **Details of the Context:** A click on the `ContextCard` opens the tokens of the window, the 5-part bar with one row per part, then `Open Context` and, while no Run goes, `Compact now`.
5. **`SendModeMenu` (active Run split button):** `Send at the next step ↩` (a `Steer`) · `Send when the task ends ⌘↩` (a `FollowUp`) · `Interrupt and send ⌥.`.
6. **`SessionHeader ⋯` menu:** Context Profile (`⇧⌘I`) · Fork Session · Export Transcript · Compact Now · Reveal Session Record File · Copy Session ID.

### Right-Click Context Menus (9 Surfaces)

| Target Surface | Menu Items & Enabled Rules |
|---|---|
| A folder's header (Left) | New conversation here · Reveal in Finder · Copy path |
| A Workspace's header (Left) | New conversation here · Open · Rename · *(separator)* · Delete, which opens the `WorkspaceView` at its second step |
| **1. `SessionRow` (Left)** | Rename · Fork · Copy the Session ID · *(separator)* · Delete the conversation; Fork and Delete are off while it runs |
| **2. `UserBubble`** | Copy · *(separator)* · Edit · Rewind to here · Fork from here, as its `MessageBar` has them |
| **3. `AssistantMarkdown`** | Copy Selection · Copy Message as Markdown · Quote into Composer · Open Usage in Context Profile *(Inside code fence adds: Copy Code Block)* |
| **4. `ToolCallLine`** | Expand / Collapse · Copy Tool Input Args · Copy Output / Error · Open Spilled `result:<call_id>` Viewer (when spilled) · Reveal File in Finder (if file tool) |
| **5. `QueueBar` line** | Edit · Remove (until the Run takes it) |
| **6. `CompactionDivider`** | Open in `Context Profile` · View Covered Message Range · Copy Recap |
| **7. `ProgressCard`** | What every card has (9) · Copy Summary Checklist · Jump to Active Sub-agent |
| **8. `ComposerInput`** | The system's own menu of a text field: Cut · Copy · Paste, which takes files and images too (`F1.3.3`) |
| **9. `OverviewSidebar`** | **A card:** Small, Medium (in the sidebar), Large · Move over the composer / Move to the sidebar · **Files / Changed:** Copy Path, View Diff, Reveal in Finder, Quote into Composer · **Extensions:** Copy name · **Sources:** Open in the browser, Copy address; for a search, Copy · **MCP:** View Tools/Resources, Reconnect · **Sub-agents:** Open Session, Interrupt, Stop · **Background tasks:** Open the log, Copy command, Stop, then what the card has |

## State Machines and Transitions

Every UI state derives strictly from Daemon HTTP + SSE telemetry (`Lifecycle`, `Activity`, `Record`, `CatalogSnapshot`), never guessing or hiding failures:

| State Machine | States & Key Transitions | Visible UI Representation |
|---|---|---|
| **1. Client ↔ Daemon** | `Booting` (self-spawn) → `Connected` → `Reconnecting` (SSE drop; retries w/ `after_seq`) → `Connected`; `Unreachable`. An update has no state of its own: the new Daemon shows the Runs the old one finishes as its own | Non-blocking `InlineBanner` with Retry & Diagnostics, and nothing while the Daemon answers; **window never closes active Runs** |
| **2. Session Lifecycle & Crash** | `created` → `idle` ↔ `running` → `idle` → (idle ≥ 30m) → `set_aside` (0 RAM, on disk) → (open/prompt) → `idle` / `deleted`. `last_run_outcome`: `completed` / `canceled` / `deadline_exceeded` / `failed` / **`interrupted_crash`** | `SessionRow` active `●` vs dimmed `◌` (`set_aside`, click shows brief load skeleton). `interrupted_crash` shows honest `RunStatusNotice` on dangling tool calls + single-click `Resume & Inspect` |
| **3. Live Activity** | `idle` → `compacting` → `waiting_model` → `streaming_reply` ↔ `running_tool` ↔ `waiting_subagents` → `idle`. On `Interrupt`: `Cut-off reply` emitted | `ThinkingBlock` line `Thinking` → `Thought`; `ToolCallLine` verb `Running` (pulsing, with its time) → `Ran`; the work folds to `Worked for 41s` when the model speaks |
| **4. Steer & FollowUp Queues** | `Idle (0/8, 0/4)` → `Queued` → `QueueFull` (9th Steer / 5th FollowUp blocked inline) → `Committed` (Turn/Settlement boundary) or `Dropped` (`queue_full`, `commit_failed`, `session_closed`, `run_ended`, `draining`, `writer_failed`) or taken back (`withdrawn`) | `QueueBar` lines update monotonically from `message_queued` / committed / `message_dropped` Events; dropped items notify inline and can restore draft to Composer, and one taken back leaves with no notice |
| **5. Progress** | `Hidden` (trivial prompt) → `Active` (reports `update_session` accepted) → `Hidden` (an empty list reported); the person gives its card another size or place at any point. When a Run settles, stops, or crashes, code changes no step: each keeps the state the Agent last reported | Checklist steps show `✓` done, `●` in progress, `○` pending, `!` blocked. No mark moves, so a step left in progress looks no more alive after its Run than during it |
| **6. RCU Config Reload** | `Synced` → (disk edit diff) → `New Snapshot Published` (`InlineBanner`: *"Config updated for next Run"*) + optional `Draining Old MCP (refCount > 0)` → `Synced` | In-flight Run shows unchanged prefix badge; the MCP servers show their live `draining` count until active Runs finish |
| **7. Composer & Sub-agent View** | `Empty` ↔ `Drafting` ↔ `IMEComposing` (strict `Enter` swallow) / `WithAttachments` / `ActiveRunMode` (`Steer` default) / `Offline` (draft preserved, Send shows Reconnecting). Child view adds `SubAgentBreadcrumb` | Preserves unsent text across Session switches, SSE reconnects, and Daemon upgrades; `← Parent` (`⌘[`) jumps cleanly back from Sub-agent |

## Keyboard shortcuts

| Shortcut | Action | Scope |
|---|---|---|
| `Enter` | Send (idle) or Queue `Steer` (running); **ignored during IME composition** | Composer |
| `Shift+Enter` | Insert newline | Composer |
| `Cmd/Ctrl+Enter` | Queue `FollowUp` (while Run is active) | Composer |
| `Alt+.` | `Interrupt` current model call cleanly (active tool finishes) | Window |
| `Esc` / `Cmd/Ctrl+.` | Close open popover/modal first, then take back the pick of an earlier message; otherwise `Stop` (`Abort`) active Run | Window |
| `Cmd/Ctrl+N` | New conversation | Window |
| `Cmd/Ctrl+O` | Attach files | Window |
| `Cmd/Ctrl+K` | Open Quick Session launcher (`S5`) | Window |
| `Cmd/Ctrl+\` | Toggle Left sidebar | Window |
| `Cmd/Ctrl+I` | Toggle Right `Overview` sidebar | Window |
| `Cmd/Ctrl+Shift+I` | Open **`Context Profile` (`S7`)** | Window |
| `Cmd/Ctrl+,` | Open **`Settings / Config Pages` (`S6`)** | Window |
| `Cmd/Ctrl+F` | Find in conversation | Window |
| `Cmd/Ctrl+Shift+F` | Search every conversation (`SearchView`) | Window |
| `Cmd/Ctrl+=` / `Cmd/Ctrl+-` | Zoom the whole window in or out a step | Window |
| `Cmd/Ctrl+0` | Zoom the window back to its size | Window |
| `Cmd/Ctrl+Down` | Jump to bottom (`FollowEnd`) | Stream |
| `Cmd/Ctrl+[` | Navigate back from Sub-agent to Parent Session | Window |
| `Cmd/Ctrl+/` | Open Keyboard Shortcuts help | Window |
| `Cmd/Ctrl+Q` | Detach & Quit UI Window (active Daemon Runs continue safely) | Application |
| `Option+Cmd/Ctrl+Q` | Quit Window & Drain Daemon gracefully to Safe Points | Application |

## Typography, theme, and performance targets

- **Fonts:** System UI sans (`15pt` conversation text at a line height of `1.66`, `13pt` UI chrome, `12pt` captions; the line a new conversation opens with is `22pt`, weight `600`, set tight) and system monospace with tabular figures (`12.5pt` code blocks, tool payloads, paths, tokens, `$` costs).
- **Theme (`x.Theme()`):** Respects OS Light (`#ffffff` ground, `#1a1a1b` text) and Dark (`#1e1e1f` ground, `#2a2a2c` floating panels, `#ededed` text). The side panes and the conversation share the ground. Every gray is one neutral ink at an opacity (`#1a1a1b` in Light, white in Dark): `4.5%` fills a block, `8%` fills the person's message and a selected row, and `7%` draws a hairline; secondary and muted text are the text color at `64%` and `42%`. A block is filled and carries no border, a card carries one at `12%` and is not filled, and any other line only parts the left sidebar from the conversation or the rows of a table or a menu. The Composer, the popovers and a dragged card alone float: a hairline ring, a light on the upper edge in Dark, and one long soft shadow. The primary action is drawn in the text color, with no accent hue. Four soft colors mark states in the whole window, each readable as small text on every ground it is drawn on: blue for a conversation that runs (`#4b6889` in Light, `#96b4d9` in Dark), green for what is done, is better or was added (`#4b7041`, `#9cbf93`), amber for what is nearly full or blocked (`#7e6639`, `#c9ac7e`), and red for what failed or was removed (`#a34a4f`, `#dc8d92`). A conversation's card and a problem have a ground in the color of their state, at `10%` in Light and `13%` in Dark. Five soft hues tell the parts of a request apart, and three of them at a time the kinds of tokens in the `CostCard` and the `CacheCard`, since shades of gray were hard to tell apart: the instruction (`#516191` in Light, `#596697` in Dark), the tools (`#c6a972`, `#b49660`), the summaries (`#58a391`, `#297460`), the conversation (`#89b0df`, `#6c93c0`) and the tool results (`#9f657b`, `#b0748a`). Two that stand side by side, in a bar or as curves, stay apart for a color-blind person, and a name stands beside each color in the large card, the details and `S7`.
- **Sizes of `S1` and `S2`:** the sidebar is `236pt` wide, the header `44pt` high, and the reading column at most `660pt`, with `24pt` at least on both sides. In `S1` the opening line stands `22pt` over the Composer, and the free room under them is `1.5` times that over them, so they look centered under the header. In `S2` the person's message stands at the right, at most `510pt` wide with corners of `18pt`, so that what was asked and what was answered are told apart without a name or a picture; a reply takes the whole column with no ground. The Composer's corners are `16pt`, those of a block `14pt`, and those of what opens from a click, a menu, a list to pick from or the details of a card, `7pt`, with `4pt` on a row of it.
- **Performance (`GOALS.md`):** Smooth streaming (`M5`) and 1,000-message virtualized scrolling (`M6`) verified under `MYGO_FRAME_STATS` (`Tier 0`) against [CP3: Checks and measures of the window](../plan/ROADMAP.md#cp3-checks-and-measures-of-the-window).
