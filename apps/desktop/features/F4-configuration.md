# F4: Configuration

```text
F4: Configuration
└── F4.6: Settings view — the providers and models, the window's look and keys, and the Daemon
```

The configuration is plain files on disk, which the harness reads ([F4: Configuration](../../../docs/harness/features/F4-configuration.md)). The window shows them in one view.

---

## F4.6: Settings view

Anchored to the bottom-left `⚙ Settings` trigger or `⌘,` ([UIUX.md → Settings and Config Pages](../specs/UIUX.md#settings-and-config-pages-s6)), the view takes the sidebar for its pages, each beside its icon under `‹ Settings`, and the conversation's place for the page. It renders 4 pages backed strictly by disk files and live RCU snapshots, grouped by what they change, and a page of several sections shows each under its icon and name: `Models`, the providers over their models; `Appearance`; `Keymap`, which lists every key; and `About`, the version and the folders of the conversations, the logs and the configuration, each of which opens. The Daemon's process ID, its socket and what keeps it alive serve a developer alone and are not shown. On every page a filled block holds the rows that belong together, no line parts two rows, and room parts the blocks.

The rule files (`AGENTS.md`) have no page, and neither has a switch of the Agent's own, such as the web search, since the harness has too few of them to fill one: the Agent changes them when the person asks. `Skills` and `Plugins` each get a page of their own, designed once the harness can turn a skill on or off and has plugins, and where the MCP servers show is open. A named Workspace shows its own rules and skills in its view ([F2.15: Workspaces in the window](F2-sessions-and-workspaces.md#f215-workspaces-in-the-window)).

Models serves four things alone: connecting a common provider by its key in a few steps, signing in to the ChatGPT plan, showing enough of each model, and the simple changes, such as turning a model on or off, making one the default and typing where its conversations compact. Its providers are those connected, each with how it connects or what went wrong, then the popular ones, a search of the catalog, and a way to ask the Agent. A rare provider, or a model with settings of its own, is the Agent's job: the page starts a conversation that asks for it, and a key is typed in the page alone, never in a conversation. Its models are those of the connected providers, under their provider as in the composer's list, each with its window, its cost, where it compacts, Default and its switch.

Appearance draws each choice of the window's look as a segmented control whose ways are a mark and a name: a half-filled circle, a sun and a moon for the theme, an `A` at three sizes for the text, and two marks of lines for long code lines, which scroll or wrap.

A window that starts with nothing connected opens on Models, once. The page offers the ChatGPT plan's **Sign in** in the same kind of row as a provider's **Add key**, says in the plan's row that a sign-in waits for the browser and how it ended, and leads to a conversation once a model is connected. The harness does the sign-in, and it has no sign-out.

The harness works out which size best balances cost and compactions for the person's conversations with a model ([F4.7: A suggested size to compact at](../../../docs/harness/features/F4-configuration.md#f47-a-suggested-size-to-compact-at)), and the window suggests it in two places:

- **A hint over the composer** asks, in an open conversation at rest, whether to compact at that size, and says in percent what it would have changed in cost, time and compactions. One click takes it. Put away, it does not come back for that model.
- **Each model's row on Models** shows the size it compacts at, takes one typed in or a suggested one, and gives the default back when its box is emptied. `Suggest sizes`, in the page's menu, says how many compactions a suggestion still needs and turns the suggestions off; they are on by default.

The window asks for a suggestion when a Run ends, at most once an hour, and when Models opens, so it costs nothing at start.

The window zooms whole, as a page does: `⌘=` and `⌘−` step it from 80% to 200%, `⌘0` brings it back to its size, the View menu has the same three, and the zoom is kept with the Appearance choices. A zoom is not a mere enlargement. It leaves the content fewer points, and the window makes room as it does when it is small:

- **The sidebar folds** while the conversation beside it and the Overview would be narrower than `560pt`, and comes back with the room. While the window is narrow, `⌘\` shows it there until the window has room again.
- **The cards over the composer stand as one line** while the window is lower than `600pt`, whatever size the person gave them, and their sizes are off in their menu until it is higher.
- **A row of Settings gives its name two lines** before its control would be cut, and the pages fold with the sidebar that holds them.

**Stories** (2):

- The person opens the app for the first time, signs in with their ChatGPT plan or adds a key, and gets a first reply with no file to edit.
- The person who reads from afar presses `⌘=` twice, and the whole window grows while the conversation keeps its room.
