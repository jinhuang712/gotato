# TODO

Open design discussions for `apps/desktop`. A task with a check lives in [ISSUES.md](ISSUES.md). An item says what exists today where that matters, what is open, and the next step. The discussions and ideas of the harness are in [docs/harness/plan/TODO.md](../../../docs/harness/plan/TODO.md).

## Design of the window

On 2026-12-02 the maintainer put every item that designs or redesigns a part of the window after the backend logic. Ordered by checkpoint.

### [P2][DISCUSSION] How a quick Session for a small job starts

- **Open**: whether it launches by shortcut or button alone, what snippet it inherits from the current view, and whether it promotes into a normal conversation; [UIUX.md](../specs/UIUX.md) drafts it as a `⌘K` launcher (`S5`).
- **For**: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders); it blocks [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job).

### [P2][DISCUSSION] How the left sidebar shows the folders

- **Today**: a conversation works in the folder picked for it before its first message, which scopes its rules and skills; the left sidebar is a flat list of conversations, newest first, and shows no folder.
- **Decided (2026-12-09, the maintainer)**: a person works in a folder, and a conversation belongs to the folder it works in, with nothing to set up. A Workspace with a name stands beside it, as an entry of the left sidebar, and a click on it opens the view that manages it ([F2.14: Named Workspaces](../../../docs/harness/features/F2-sessions-and-workspaces.md#f214-named-workspaces)).
- **Decided (2026-12-09), the list**: a button beside `New conversation` opens a panel with three choices: group by folder (the default), by date or not at all; sort by last activity, creation or name; show all, those that run, or those of the last 7 or 30 days. A folder's group folds. Without the groups of folders, each row says its folder under its title.
- **Decided (2026-12-09), the menus**: each entry of a menu has a letter that runs it while the menu is open, such as R for Rename and D for Delete.
- **Open**: pinned entries, an order of one's own by drag, and whether the view of a Workspace says what the Agent changed in its settings.
- **Next**: build the list, then the letters, then the Workspaces.
- **For**: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders), [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list).

### [P2][DISCUSSION] What a global search finds

- **Today**: Command+F finds text in the open conversation, counts the matches, moves between them and unfolds the work that holds one; it is tested offscreen only, and nothing searches across conversations.
- **Open, Command+F**: whether the maintainer's "Command+F in a Session" means the find that exists, to be tried on a lit screen and fixed, or a way to find a Session.
- **Open, the search**: what it searches (titles, the text of every conversation, the files a conversation changed, the app's commands and settings), where it runs, since the Daemon holds the Records and an idle Session is not in memory, and how it opens and shows what it found.
- **Next**: settle what it searches first, since that decides whether the Daemon needs an index.
- **For**: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders), [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy), [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list).

### [P2][DISCUSSION] What the right sidebar and a status bar show

- **Decided (2026-12-09, the maintainer)**: the pane is made of cards, which are a selling point of the app. A card has a hairline around it and no line parts the pane from the conversation. It can be dragged, opens its details on a click, and stands in the pane in three sizes, or over the composer as one line or open. The look is simple and professional, never playful. Each card is designed on its own, one after another.
- **Today**: the Context, the progress, the changed files and the background tasks have their cards, dragged with the pointer, resized by their corner, and moved and sized from their menus; no person has dragged one on a lit screen. The files read and the skills are the lists of before in a card's edge, and the window has no status bar.
- **Picked (2026-12-09, the maintainer), in the order they are built**:
  - Cost: the total; the medium card splits it into output, input and cached; the large one adds what it was spent on (the conversation, images, files, commands, the web, compaction), with shares, one to a line in the pane and as a grid over the composer.
  - Cache: the share of the input read from the cache, and in every size how long the cache still lasts; the medium card splits the input into read, written and not cached; the large one adds smooth curves of the three for the latest requests, the misses, why the last one happened and what the cache saved, over the composer as three equal columns with their rows in line.
  - Files (read), Extensions (the skills, and the plugins once there are any) and Sources (the web pages and the searches), each what the conversation used: the medium card counts by kind, and the large one lists them.
- **No status bar (2026-12-09, the maintainer)**: the cards show what one would. The folder of a conversation stands under its title, where it was under the composer.
- **Next**: the cards are built as picked.
- **For**: [CP10: Inspection](ROADMAP.md#cp10-inspection), [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress).

### [P2][DISCUSSION] What references and quotes cover, and how they look

- **Decided (2026-12-08, the maintainer)**: what a reply refers to, a message of the person quoted, a reply quoted and an annotation of the person's are one feature of how the window draws a conversation. It lands as one piece, and the files in the composer do not wait for it.
- **Today**: a web address in a reply opens on a click, and a path is plain text. A file the person handed over stands in a reply as the model writes it, `[Image #1]`, at times with the path a pasted image is kept under, which says nothing to the person. A right click on a reply offers Quote in the composer, which puts the selection, or the whole reply, at the start of the draft as plain text. There are no annotations.
- **Open, what a reply can refer to**: a file the person handed over, a file of the folder and a line in it, a file the Agent made, a web page it read, and an earlier message or Tool Result.
- **Open, who marks a reference**: the model, in a form the instruction gives it, such as a Markdown link, or the window, which recognizes what the model writes by itself.
- **Open, quoting**: whether a tool's output and a selection across messages can be quoted too, whether a key or a button does it, and whether the Agent is told which message was quoted. Two actions [specs/UIUX.md](../specs/UIUX.md) names wait for this: Paste as Quoted Context, and Insert Workspace File by a fuzzy search.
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
