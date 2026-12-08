# F4: Configuration

```text
F4: Configuration
└── F4.6: Settings view — clean panel for provider, config layers, and shared MCP status
```

The configuration is plain files on disk, which the harness reads ([F4: Configuration](../../../docs/harness/features/F4-configuration.md)). The window shows them in one view.

---

## F4.6: Settings view

Anchored to the bottom-left `⚙ Settings` trigger or `⌘,` ([UIUX.md → Settings and Config Pages](../specs/UIUX.md#settings-and-config-pages-s6)), this two-column view renders 7 config pages backed strictly by disk files and live RCU snapshots: `Models & Providers`, `Compaction`, `Rules & Instructions`, `Skills (SKILL.md)`, `MCP Servers & Resources` (with live connection and RCU drain counts), `Daemon & Storage` (PID, Unix socket, leases, `30m` `Set Aside` threshold, graceful restart), and `Appearance & Shortcuts`.

A window that starts with nothing connected opens on Models, once. The page offers **Continue with ChatGPT** beside adding a provider's key, says that a sign-in waits for the browser and how it ended, and leads to a conversation once a model is connected. The harness does the sign-in, and it has no sign-out.

The harness works out which size best balances cost and compactions for the person's conversations with a model ([F4.7: A suggested size to compact at](../../../docs/harness/features/F4-configuration.md#f47-a-suggested-size-to-compact-at)), and the window suggests it in two places:

- **A hint over the composer** asks, in an open conversation at rest, whether to compact at that size, and says in percent what it would have changed in cost, time and compactions. One click takes it. Put away, it does not come back for that model.
- **The Compaction page** shows the size of each model, takes a suggested one or gives the default back, and says how many compactions a suggestion still needs. Its switch turns the suggestions off; they are on by default.

The window asks for a suggestion when a Run ends, at most once an hour, and when the page opens, so it costs nothing at start.

**Stories** (3):

- The person opens the app for the first time, signs in with their ChatGPT plan or adds a key, and gets a first reply with no file to edit.

- The person turns a rule on or writes a new one in the window, without opening a file.
- The person checks which rules and MCP servers are connected and jumps straight to the config folder on disk to edit them.
