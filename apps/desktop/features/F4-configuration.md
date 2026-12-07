# F4: Configuration

```text
F4: Configuration
└── F4.6: Settings view — clean panel for provider, config layers, and shared MCP status
```

The configuration is plain files on disk, which the harness reads ([F4: Configuration](../../../docs/harness/features/F4-configuration.md)). The window shows them in one view.

---

## F4.6: Settings view

Anchored to the bottom-left `⚙ Settings` trigger or `⌘,` ([UIUX.md → Settings and Config Pages](../specs/UIUX.md#settings-and-config-pages-s6)), this two-column view renders 6 config pages backed strictly by disk files and live RCU snapshots: `Models & Providers`, `Rules & Instructions`, `Skills (SKILL.md)`, `MCP Servers & Resources` (with live connection and RCU drain counts), `Daemon & Storage` (PID, Unix socket, leases, `30m` `Set Aside` threshold, graceful restart), and `Appearance & Shortcuts`.

A window that starts with nothing connected opens on Models, once. The page offers **Continue with ChatGPT** beside adding a provider's key, says that a sign-in waits for the browser and how it ended, and leads to a conversation once a model is connected. The harness does the sign-in, and it has no sign-out.

**Stories** (3):

- The person opens the app for the first time, signs in with their ChatGPT plan or adds a key, and gets a first reply with no file to edit.

- The person turns a rule on or writes a new one in the window, without opening a file.
- The person checks which rules and MCP servers are connected and jumps straight to the config folder on disk to edit them.
