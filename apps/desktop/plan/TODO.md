# TODO

Open design discussions for `apps/desktop`. A task with a check lives in [ISSUES.md](ISSUES.md). An item says what exists today where that matters, what is open, and the next step. The discussions and ideas of the harness are in [docs/harness/plan/TODO.md](../../../docs/harness/plan/TODO.md).

## Design of the window

On 2026-12-02 the maintainer put every item that designs or redesigns a part of the window after the backend logic. Ordered by checkpoint.

### [P2][DISCUSSION] How a quick Session for a small job starts

- **Open**: whether it launches by shortcut or button alone, what snippet it inherits from the current view, and whether it promotes into a normal conversation; [UIUX.md](../specs/UIUX.md) drafts it as a `⌘K` launcher (`S5`).
- **For**: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders); it blocks [F2.7: A quick Session for a small job](../features/F2-sessions-and-workspaces.md#f27-a-quick-session-for-a-small-job).

### [P2][DISCUSSION] How the left sidebar shows the folders

- **Today**: a conversation works in the folder picked for it before its first message, which scopes its rules and skills; the left sidebar groups the conversations by that folder or by their named Workspace, which has a view of its own, and a panel groups, sorts and filters them. Each is a card with its state, after those of Calm.
- **Decided (2026-12-09, the maintainer)**: a person works in a folder, and a conversation belongs to the folder it works in, with nothing to set up. A Workspace with a name stands beside it, as an entry of the left sidebar, and a click on it opens the view that manages it ([F2.14: Named Workspaces](../../../docs/harness/features/F2-sessions-and-workspaces.md#f214-named-workspaces)).
- **Decided (2026-12-10, the maintainer)**: the cards are `Full` at first, and the sidebar follows Calm's: a conversation can be pinned to a group at the top, and the cards shrink by themselves when they do not fit, the quiet ones first, as Calm's shrink to fit does. It is built since the same day ([F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list)), with a folded group's line of marks and the days that fold, which Calm has too.
- **Open, shrink to fit at first**: it is on until the person turns it off, where Calm's is off. With it on, a sidebar whose open groups hold more conversations than fit draws every card at `Minimal`, so a person with a long history sees titles alone until they fold groups or turn it off. Leaving it off at first, or keeping the cards that say something at their size when nothing fits, are the other two.
- **Open, where a height comes from**: the window reckons how tall the list is from what each card shows, where Calm measures the list it drew and learns how far its guess was off; a test holds the reckoned height to the drawn one. The heights were not read with the window zoomed.
- **Built (2026-12-10), what a card is quiet for**: an idle card folds first, and a conversation with a background task that runs is not idle: its card says so and keeps the size of the cards that say something.
- **Open**: an order of one's own by drag, a key that pins, and whether the view of a Workspace says what the Agent changed in its settings.
- **For**: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders), [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list).

### [P2][DISCUSSION] What a global search finds

- **Decided (2026-12-09, the maintainer)**: it finds a conversation by its title and by what the person and the Agent said in it, and shows what it found in the conversation's place. It is built: [F2.17: Search in the window](../features/F2-sessions-and-workspaces.md#f217-search-in-the-window).
- **Open, Command+F**: whether the maintainer's "Command+F in a Session" means the find in the open conversation, to be tried on a lit screen and fixed, or the search, which Shift+Command+F opens.
- **Open, the reach**: words apart from each other, such as "refund May", and the files a conversation changed, the settings and the commands, which the maintainer did not choose for the first search.
- **Next**: try the find and the search on a lit screen.
- **For**: [CP9: Sessions and folders](ROADMAP.md#cp9-sessions-and-folders), [F1.2: Selection and copy](../features/F1-conversation.md#f12-selection-and-copy), [F2.2: Session list](../features/F2-sessions-and-workspaces.md#f22-session-list).

### [P2][DISCUSSION] What the right sidebar and a status bar show

- **Decided (2026-12-09, the maintainer)**: the pane is made of cards, which are a selling point of the app. A card has a hairline around it and no line parts the pane from the conversation. It can be dragged, opens its details on a click, and stands in the pane in three sizes, or over the composer as one line or open. The look is simple and professional, never playful. Each card is designed on its own, one after another.
- **Today**: the Context, the progress, the changed files, the background tasks, the cost, the cache, and the files, extensions and sources used have their cards; no person has dragged one on a lit screen.
- **No status bar (2026-12-09, the maintainer)**: the cards show what one would. The folder of a conversation stands under its title, where it was under the composer.
- **Next**: cards for MCP servers and sub-agents once the harness has them, and plugins among the extensions.
- **For**: [CP10: Inspection](ROADMAP.md#cp10-inspection), [F5.4: Session overview and progress](../features/F5-inspection.md#f54-session-overview-and-progress).

### [P2][DISCUSSION] How Settings look

- **Asked for (2026-12-09, the maintainer)**: a new design of the whole Settings view, which starts once the zoom is closed. A choice of how the window looks, such as a size or the theme, shows a small SVG picture of each choice rather than its name in words, by the rule that layout, controls and pictures come before words ([specs/UIUX.md](../specs/UIUX.md#design-stance)).
- **What fails (2026-12-09, the maintainer)**: all of it. The view is words alone, with no picture; a choice of a look is a word; the sidebar, the list of pages and the page stand as three columns; the pages show paths, sizes in bytes and a process ID; a page is mostly empty, with no groups and its actions as gray words at the ends of rows; and each page is built another way.
- **Decided (2026-12-09, the maintainer)**: Settings take the place of the sidebar, so the window holds two columns: the list of pages, each with its icon, under a back arrow to the conversations, and the page. A panel over the conversation and a row of icons over the page were the other two looks.
- **Decided (2026-12-09, the maintainer)**: a choice of the window's look is a row of its page, its name on the left and on the right a segmented control whose ways are each a mark and a name. Large pictures of each way and small ones were the other looks, and marks with no names a third; the large ones spent a block on a simple thing.
- **Decided (2026-12-10, the maintainer)**: 4 pages, grouped by what they change: `Models`, which holds where each model compacts, `Appearance`, `Keymap`, which lists the keys, and `About`, the version and the folders the app keeps, each of which opens. Nothing on that page is advanced, so it is not called `Advanced`, and the Daemon's process ID, its socket and what keeps it alive left it as a developer's facts. The rule files (`AGENTS.md`) need no page. A page of the Agent's own switches has too little to hold, since the web search is the one switch that leaves the Agent its job, so the Agent changes it when asked, as it does any detail. `Skills` and `Plugins` each get a page of their own, designed once the harness can turn a skill on or off and has plugins. The other looks were a page `Agent` with `Rules`, `Skills` and `MCP` (2026-12-09), its rules and skills grouped by kind or by where they come from; 7 pages in three groups parted by room alone, by what they change or by how often they are used; and a `General` page that held Appearance and the keys.
- **Decided (2026-12-10, the maintainer), the page of the MCP servers**: a fifth page, `MCP servers`, after `Models`, that holds switches alone, since the Agent does the configuring: a card for each server with how it stands and what it takes of the context, its switch, and unfolded its tools, each with what it does, what it adds and a check; adding, changing and removing a server is asked of the Agent. The look was picked from three the window drew, the one built around what the servers take of the context, without its bars. A form that adds a server, a menu with `Check now` and `Remove`, and one block for all the servers were built first and left.
- **Decided (2026-12-09, the maintainer), what `Models` serves**: four things alone: connect a common provider in a few steps, sign in to one that offers it, see enough of each model, and do simple things, such as turning a model on or off and typing where it compacts. A rare provider, or a model with settings of its own, is the Agent's job, which the page asks it to do.
- **Decided (2026-12-09, the maintainer), how `Models` looks**: one page, the providers over the models, after how opencode desktop parts them. The providers are those connected, each with how it connects or what went wrong, then the popular ones, each with `Sign in` or `Add key` and its key typed in its own row, then a search of the catalog and `Ask the agent`. The models are those of the connected providers, under their provider as in the composer's list, each with its window, its cost, where it compacts, Default and its switch. A page of the composer's models over cards of the providers, a page of their own for a provider, and two pages, `Providers` and `Models`, were the other looks.
- **Decided (2026-12-09, the maintainer), its rows**: no line parts two rows, and room parts the groups. The size a model compacts at is typed in its row, in a box that shows under the pointer; a default stands gray, and an empty box goes back to it, so the section `Compaction` goes into these rows. A menu of sizes, a box shown at rest, and the provider in a second line or after the name were the other looks.
- **Today**: the frame, the 5 pages, Appearance and, since 2026-12-10, `Models` are built so ([F4.6: Settings view](../features/F4-configuration.md#f46-settings-view)); a provider's mark is the first letter of its name until the logos ship ([I32: A provider's mark is a letter and not its logo](ISSUES.md#i32-a-providers-mark-is-a-letter-and-not-its-logo)), and `Ask the agent` opens a conversation whose Agent is not yet told where the models file is (the harness's I35: The Agent is not told where the models file is or how it is written). Appearance, Keymap and About hold their rows in filled blocks as `Models` does since 2026-12-10, with no line between two rows. Since `Agent` left on 2026-12-10, a rule file cut short in a plain folder shows nowhere ([I34: A rule file cut short shows nowhere for a plain folder](ISSUES.md#i34-a-rule-file-cut-short-shows-nowhere-for-a-plain-folder)). The whole window zooms with its keys and the View menu since 2026-12-09, and Appearance has no control for it.
- **Decided (2026-12-10, the maintainer), two choices of `Models`**: the popular providers are the ChatGPT plan, Anthropic, OpenAI, Google and OpenRouter, each while the catalog has it and it is not connected, of which the catalog lacks Google today; and a provider of more than 10 models lists those turned on and `Show all`, as OpenRouter's 300 would otherwise fill the page. The same list without Anthropic, and every model listed, were the other two.
- **Open**: the other pages, what their sections show and as what, and the names of the pages and sections in the person's words; whether the conversation's text size stays beside the zoom or the two become one, and what else Appearance holds.
- **Not yet verified**: the light theme and the zoom as a person sees them on a lit screen; a driven window drew the whole of itself light there on 2026-12-08 ([I11: A first run on screen with a real model](ISSUES.md#i11-a-first-run-on-screen-with-a-real-model)).
- **Next**: the maintainer reads the 5 pages together; the points still open above then come one at a time, each on a sheet of a few looks drawn by the window itself.
- **For**: [CP11: Settings](ROADMAP.md#cp11-settings), [F4.6: Settings view](../features/F4-configuration.md#f46-settings-view).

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

### [P2][DISCUSSION] Which icons the tips and notices get

- **Asked for (2026-12-08, the maintainer)**: an SVG icon on the tips and their like, since words alone look too plain.
- **Today**: the hint that suggests a size to compact at, the banner over the composer, the notice in the conversation and the header of the queue are words alone.
- **Open**: which of them get an icon, what each icon says, and its color. [specs/UIUX.md](../specs/UIUX.md#design-stance) draws a mark only when it tells the person something, so each icon names its kind of notice, or that stance changes.
- **Next**: the hint with its icon comes first, in a few looks side by side on one sheet, and the others follow the pick.
- **For**: [CP12: The look of the window](ROADMAP.md#cp12-the-look-of-the-window).

### [P2][DISCUSSION] Which icons stand for the tool calls in a conversation

- **Asked for (2026-12-09, the maintainer)**: SVG icons in place of how the conversation shows a command run, a read, a web search and the other tool calls.
- **Before**: a tool call's line started with a word for what was done, in the person's words: `Ran`, `Read`, `Wrote`, `Edited`, `Viewed`, `Searched the web for` and `Loaded skill`, with `Read` also for a page fetched, and the tool's ID for a tool with no word.
- **Decided (2026-12-09, the maintainer)**: a read of a file and a fetch of a page get two icons, since they are two actions; the word `Read` names both today.
- **Built (2026-12-10), on the maintainer's word to go on by judgement**: the icon replaces the word, the line keeps its path, command or query after it, and the word is the tip on hover and the label a screen reader reads ([F1.5: Tool calls](../features/F1-conversation.md#f15-tool-calls)). A tool with no icon shows a plug and its ID; a call that runs pulses its icon, and one that failed has it in red. The maintainer has not picked this look on a sheet: an icon before the word was the other one.
- **Open, the look**: the maintainer reads the 9 icons and says which to draw again.
- **Open, the family**: whether these icons and those of the tips and notices ([Which icons the tips and notices get](#p2discussion-which-icons-the-tips-and-notices-get)) are drawn as one set.
- **Next**: the maintainer reads the line of each tool on a lit screen.
- **For**: [CP8: Tool calls, progress, and control of a Run](ROADMAP.md#cp8-tool-calls-progress-and-control-of-a-run), [CP12: The look of the window](ROADMAP.md#cp12-the-look-of-the-window).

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

### [P2][DISCUSSION] How a reply shows an image, a chart or a file in its place

- **Asked for (2026-12-09, the maintainer)**: a dynamic UI, in which a reply puts an image, a chart or the original text of a file into the conversation by a marker of a fixed form, and the window draws that object where the marker stands.
- **Today**: a reply streams as Markdown with its code highlighted ([F1: Conversation](../features/F1-conversation.md)). An image stands only over a message of the person, and a reply that names a file by its mark shows `[Image #1]` as the model wrote it.
- **Open, the form**: a marker in the reply's text, such as a fenced block or a tag with a kind and a source, or a tool call that the window draws.
- **Open, the kinds**: which come first among an image, a chart, the lines of a file, a diff and a table, and what each takes: a path with lines, a reference to a Tool Result, or the data itself.
- **Open, who teaches the model**: the harness, whose instruction the model reads, with a Client that says what it can draw, so `gotato-run` and a server still read plain text ([Three layers from the top down](../../../docs/runtime/plan/TODO.md#p2discussion-three-layers-from-the-top-down-a-session-many-sessions-and-the-window)).
- **Open, the rest**: what a Client that cannot draw a kind shows, what the Record keeps (the marker, not the drawn object), and a marker that names a file outside the Workspace.
- **Overlaps**: the idea [A tool that prints a text into the conversation as it is](#p2idea-a-tool-that-prints-a-text-into-the-conversation-as-it-is), which this discussion may absorb, and "who marks a reference" in [What references and quotes cover, and how they look](#p2discussion-what-references-and-quotes-cover-and-how-they-look).
- **Next**: settle the form of the marker and the first kinds; the looks then come side by side on one sheet.
- **For**: no checkpoint yet; the nearest is [CP15: References and quotes](ROADMAP.md#cp15-references-and-quotes).

### [P2][IDEA] A tool that prints a text into the conversation as it is

- **Idea**: a tool an Agent calls to put a text it wants shown into the conversation as it is, such as a part of a file or of a command's output. The person then reads the original, and the model writes none of it again in its reply.
- **Open**: whether the tool belongs to the harness, with the window only drawing it; what it takes (a path with lines, a reference to a Tool Result, or a text); and how the printed text looks beside a reply.
- **For**: [CP8: Tool calls, progress, and control of a Run](ROADMAP.md#cp8-tool-calls-progress-and-control-of-a-run); the maintainer raised it on 2026-12-03.
