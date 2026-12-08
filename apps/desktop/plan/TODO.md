# TODO

Open design discussions for `apps/desktop`. A task with a check lives in [ISSUES.md](ISSUES.md). An item says what exists today where that matters, what is open, and the next step. The discussions and ideas of the harness are in [docs/harness/plan/TODO.md](../../../docs/harness/plan/TODO.md).

## Design of the window

On 2026-12-02 the maintainer put every item that designs or redesigns a part of the window after the backend logic. Ordered by checkpoint.

### [P2][DISCUSSION] How the conversation window looks

- **Open, the look**: the proportions of `S1` and `S2`, the right-aligned `UserBubble`, how tall `ProgressView` grows before it scrolls, the actions on a `QueueBar` line, the colors of the 3 states and of the 5 parts of the Context bar, and whether a tool call stays a card or becomes one line.
- **Open, the scope**: [specs/UIUX.md](../specs/UIUX.md) specifies 7 screens, 22 menu surfaces and 7 state machines, and a proposal is to lock only `S1` and `S2` and keep the other 5 screens as direction.
- **Open, 6 actions**: on 2026-11-30 its menus named 13 actions that [FEATURES.md](../FEATURES.md) did not list. 7 are built and listed since: Rename Title and Delete Session ([F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list)), Export Conversation ([F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy)), Find in Conversation ([F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)), Edit & Branch ([F1.8: Go back and edit](../features/F1-conversation.md#f18-go-back-and-edit)), Fork Session ([F1.9: Fork a conversation](../features/F1-conversation.md#f19-fork-a-conversation)) and Attach Folder Reference, as a folder dropped or pasted ([F1.3.3: Paste an image or a file](../features/F1-conversation.md#f133-paste-an-image-or-a-file)). The other 6 each get a feature or are dropped: Check Updates, Save Snippet, Paste as Quoted Context, Insert Workspace File, Test connection, and enabling or disabling a skill.
- **Open, the queue**: `QueueBar` offers edit, reorder, promote and remove on a queued message, and no public call of Gotato Runtime takes a queued message back.
- **Not yet verified**: that MyGo draws the Composer's soft shadow and half-point hairline.
- **Next**: the maintainer picks the open points one at a time, each on a sheet that varies only that point, and the dimensions of `S1` and `S2` are then locked in the spec.
- **For**: [CP5: Conversation](ROADMAP.md#cp5-conversation).

### [P2][DISCUSSION] How a person moves through a long conversation

- **Today**: a pill, "Jump to latest", goes back to the end, and nothing jumps upward or maps the conversation.
- **Asked for (2026-12-08, the maintainer)**: an outline on the left of the conversation, with two buttons under it, up to the previous message and down to the next. Each press puts the message at the top of the view, and two quick presses of the second go to the newest.
- **Open, the stops**: whether a message means the person's own alone.
- **Open, the double press**: a person who presses quickly to go down two messages would land at the newest. The proposal is one message a press, with the pill for the end.
- **Open, the look**: how faint the outline is, when it shows, and how it sits beside the left sidebar.
- **Next**: the looks come side by side on one sheet.
- **For**: [CP5: Conversation](ROADMAP.md#cp5-conversation), [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations).

### [P2][DISCUSSION] How a quick Session for a small job starts

- **Open**: whether it launches by shortcut or button alone, what snippet it inherits from the current view, and whether it promotes into a normal conversation; [UIUX.md](../specs/UIUX.md) drafts it as a `⌘K` launcher (`S5`).
- **For**: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders); it blocks [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job).

### [P2][DISCUSSION] What a Workspace is, and how the left sidebar shows it

- **Today**: a Workspace is the folder a conversation works in, picked once before the first message, and it scopes the rules, the skills and what the tools may write; the left sidebar is a flat list of conversations, newest first, and shows no Workspace.
- **Open, the Workspace**: whether it is a thing a person names and returns to or only a folder, what belongs to it (conversations, settings, a model of its own), and what it means once a Session runs on a server, where a local path names nothing.
- **Open, the sidebar**: what it takes from the left sidebar of Calm, a terminal app, which by its file names has cards, groups with headers, pinned entries, reordering by drag, ages and a peek; groups would reopen Workspaces as a tree and states a person sets by hand.
- **Next**: settle what a Workspace is first; then study Calm's sidebar (`Calm/Sessions/SidebarView*.swift` and its `specs/UIUX.md`), and the maintainer picks what carries over, one point at a time.
- **For**: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders), [F2.1: Workspaces](../../../docs/harness/features/F2-sessions-and-workspaces.md#f21-workspaces), [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list).

### [P2][DISCUSSION] What a global search finds

- **Today**: Command+F finds text in the open conversation, counts the matches, moves between them and unfolds the work that holds one; it is tested offscreen only, and nothing searches across conversations.
- **Open, Command+F**: whether the maintainer's "Command+F in a Session" means the find that exists, to be tried on a lit screen and fixed, or a way to find a Session.
- **Open, the search**: what it searches (titles, the text of every conversation, the files a conversation changed, the app's commands and settings), where it runs, since the Daemon holds the Records and an idle Session is not in memory, and how it opens and shows what it found.
- **Next**: settle what it searches first, since that decides whether the Daemon needs an index.
- **For**: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders), [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy), [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list).

### [P2][DISCUSSION] What the right sidebar and a status bar show

- **Today**: the right sidebar is the Overview pane (the context with its cache rate and cost, the changed files, the files read, the skills, the background tasks), and the window has no status bar.
- **Open, the pane**: what the rebuilt pane is for, what it holds and how it is laid out.
- **Open, the status bar**: what it shows (candidates are the Daemon's state, the Run in flight, the model and effort, the context and the cost), where it sits, and what it takes over from the composer's foot and the pane.
- **Next**: the maintainer says what the pane is for, since the two share their content; the layouts then come side by side on one sheet.
- **For**: [CP10: Inspection](ROADMAP.md#cp10-inspection), [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress).

### [P2][DISCUSSION] What references and quotes cover, and how they look

- **Decided (2026-12-08, the maintainer)**: what a reply refers to, a message of the person quoted, a reply quoted and an annotation of the person's are one feature of how the window draws a conversation. It lands as one piece, and the files in the composer do not wait for it.
- **Today**: a web address in a reply opens on a click, and a path is plain text. A file the person handed over stands in a reply as the model writes it, `[Image #1]`, at times with the path a pasted image is kept under, which says nothing to the person. A right click on a reply offers Quote in the composer, which puts the selection, or the whole reply, at the start of the draft as plain text. There are no annotations.
- **Open, what a reply can refer to**: a file the person handed over, a file of the folder and a line in it, a file the Agent made, a web page it read, and an earlier message or Tool Result.
- **Open, who marks a reference**: the model, in a form the instruction gives it, such as a Markdown link, or the window, which recognizes what the model writes by itself.
- **Open, quoting**: whether a tool's output and a selection across messages can be quoted too, whether a key or a button does it, and whether the Agent is told which message was quoted.
- **Open, an annotation**: what it is. One reading is a note the person writes on a part of a reply, sent with their next message.
- **Open, the look**: one look for all of them in the sentence, in the composer and once sent, and what a click does, which is also open for a path alone ([I18: A path in the conversation cannot be clicked](ISSUES.md#i18-a-path-in-the-conversation-cannot-be-clicked)).
- **Next**: the maintainer says what an annotation is; the looks then come side by side on one sheet.
- **For**: [CP15: References and quotes](ROADMAP.md#cp15-references-and-quotes), [F1.10: References and quotes](../features/F1-conversation.md#f110-references-and-quotes).

### [P2][DISCUSSION] How the window zooms, and what Appearance holds

- **Today**: Appearance has 3 controls (the theme, the conversation's text size in 3 steps, whether code wraps), no key zooms the window, and the text size changes the conversation alone.
- **Open**: whether a zoom scales the whole window or its text, in how many steps and by which keys, how it relates to the text size, and what else Appearance holds.
- **Not yet verified**: the light theme as a person sees it on a lit screen; a driven window drew the whole of itself light there on 2026-12-08 ([I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model)).
- **Next**: settle whether zoom scales the window or the text; the rest follows.
- **For**: [CP12: The look of the window](ROADMAP.md#cp12-the-look-of-the-window), [F4.6: Settings view](../features/F4-configuration.md#f46-settings-view).

### [P2][DISCUSSION] Which icons the tips and notices get

- **Asked for (2026-12-08, the maintainer)**: an SVG icon on the tips and their like, since words alone look too plain.
- **Today**: the hint that suggests a size to compact at, the banner over the composer, the notice in the conversation and the header of the queue are words alone.
- **Open**: which of them get an icon, what each icon says, and its color. [specs/UIUX.md](../specs/UIUX.md#design-stance) draws a mark only when it tells the person something, so each icon names its kind of notice, or that stance changes.
- **Next**: the hint with its icon comes first, in a few looks side by side on one sheet, and the others follow the pick.
- **For**: [CP12: The look of the window](ROADMAP.md#cp12-the-look-of-the-window).

### [P2][DISCUSSION] What the logo looks like

- **Today**: the repository has one logo, drawn when Gotato was a library alone, and the app's bundle names no icon, so the Dock shows the system's blank one.
- **Open**: a logo that serves the front page and an app icon that reads at 16 pixels.
- **Next**: candidates come side by side on one sheet at both sizes, and the pick goes into the bundle that `scripts/desktop-app.sh` builds.
- **For**: [CP12: The look of the window](ROADMAP.md#cp12-the-look-of-the-window).

### [P2][DISCUSSION] How scrolling and folding move

- **Today**: since 2026-12-08 a sent message glides to the top of the view and the work folds under it when the model speaks ([F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)), seen frame by frame offscreen alone.
- **Open**: what is wrong with the scrolling on a lit screen (its speed, its inertia, a jump when a fold opens above the view), and how each fold should move.
- **Next**: the maintainer names what feels wrong on a lit screen, where none of it has been seen yet ([I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model)), and each motion is then changed one at a time.
- **For**: [CP4: The window on a lit screen](ROADMAP.md#cp4-the-window-on-a-lit-screen), [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations), [F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls).

### [P2][IDEA] A tool that prints a text into the conversation as it is

- **Idea**: a tool an Agent calls to put a text it wants shown into the conversation as it is, such as a part of a file or of a command's output. The person then reads the original, and the model writes none of it again in its reply.
- **Open**: whether the tool belongs to the harness, with the window only drawing it; what it takes (a path with lines, a reference to a Tool Result, or a text); and how the printed text looks beside a reply.
- **For**: [CP8: Tool calls, progress, and control of a Run](ROADMAP.md#cp8-tool-calls-progress-and-control-of-a-run); the maintainer raised it on 2026-12-03.
