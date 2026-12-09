# F4: Configuration

```text
F4: Configuration
└── F4.6: Settings view — clean panel for provider, config layers, and shared MCP status
```

The configuration is plain files on disk, which the harness reads ([F4: Configuration](../../../docs/harness/features/F4-configuration.md)). The window shows them in one view.

---

## F4.6: Settings view

Anchored to the bottom-left `⚙ Settings` trigger or `⌘,` ([UIUX.md → Settings and Config Pages](../specs/UIUX.md#settings-and-config-pages-s6)), the view takes the sidebar for its pages, each beside its icon under `‹ Settings`, and the conversation's place for the page. It renders 5 pages backed strictly by disk files and live RCU snapshots, grouped by what they change, and a page of several sections shows each under its icon and name: `Models`, the providers and their models, with `Compaction`; `Agent`, with `Rules`, `Skills (SKILL.md)` and `MCP` (with live connection and RCU drain counts, not built); `Appearance`; `Keymap`, which lists every key; and `Advanced`, with the Daemon (PID, Unix socket, leases, `30m` `Set Aside` threshold, graceful restart).

Appearance draws each choice of the window's look as a segmented control whose ways are a mark and a name: a half-filled circle, a sun and a moon for the theme, an `A` at three sizes for the text, and two marks of lines for long code lines, which scroll or wrap.

A window that starts with nothing connected opens on Models, once. The page offers **Continue with ChatGPT** beside adding a provider's key, says that a sign-in waits for the browser and how it ended, and leads to a conversation once a model is connected. The harness does the sign-in, and it has no sign-out.

The harness works out which size best balances cost and compactions for the person's conversations with a model ([F4.7: A suggested size to compact at](../../../docs/harness/features/F4-configuration.md#f47-a-suggested-size-to-compact-at)), and the window suggests it in two places:

- **A hint over the composer** asks, in an open conversation at rest, whether to compact at that size, and says in percent what it would have changed in cost, time and compactions. One click takes it. Put away, it does not come back for that model.
- **Compaction, under Models,** shows the size of each model, takes a suggested one or gives the default back, and says how many compactions a suggestion still needs. Its switch turns the suggestions off; they are on by default.

The window asks for a suggestion when a Run ends, at most once an hour, and when Models opens, so it costs nothing at start.

The window zooms whole, as a page does: `⌘=` and `⌘−` step it from 80% to 200%, `⌘0` brings it back to its size, the View menu has the same three, and the zoom is kept with the Appearance choices. A zoom is not a mere enlargement. It leaves the content fewer points, and the window makes room as it does when it is small:

- **The sidebar folds** while the conversation beside it and the Overview would be narrower than `560pt`, and comes back with the room. While the window is narrow, `⌘\` shows it there until the window has room again.
- **The cards over the composer stand as one line** while the window is lower than `600pt`, whatever size the person gave them, and their sizes are off in their menu until it is higher.
- **A row of Settings gives its name two lines** before its control would be cut, and the pages fold with the sidebar that holds them.

**Stories** (4):

- The person opens the app for the first time, signs in with their ChatGPT plan or adds a key, and gets a first reply with no file to edit.
- The person who reads from afar presses `⌘=` twice, and the whole window grows while the conversation keeps its room.
- The person turns a rule on or writes a new one in the window, without opening a file.
- The person checks which rules and MCP servers are connected and jumps straight to the config folder on disk to edit them.
