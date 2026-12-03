# F4: Configuration

```text
F4: Configuration
└── F4.6: Settings view — clean panel for provider, config layers, and shared MCP status
```

The configuration is plain files on disk, which the harness reads ([F4: Configuration](../../../docs/harness/features/F4-configuration.md)). The window shows them in one view.

---

## F4.6: Settings view

Anchored to the bottom-left `⚙ Settings` trigger or `⌘,` ([UIUX.md → Settings and Config Pages](../specs/UIUX.md#settings-and-config-pages-s6)), this two-column view renders 6 config pages backed strictly by disk files and live RCU snapshots: `Models & Providers`, `Rules & Instructions`, `Skills (SKILL.md)`, `MCP Servers & Resources` (with live connection and RCU drain counts), `Daemon & Storage` (PID, Unix socket, leases, `30m` `Set Aside` threshold, graceful restart), and `Appearance & Shortcuts`.

**Stories** (2):

- The person turns a rule on or writes a new one in the window, without opening a file.
- The person checks which rules and MCP servers are connected and jumps straight to the config folder on disk to edit them.
