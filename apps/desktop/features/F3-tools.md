# F3: Tools

```
F3: Tools
├── F3.1: Read a file
├── F3.2: Write and edit a file
├── F3.3: Search — file names and file contents
├── F3.4: Shell — run a command
└── F3.5: MCP servers — tools from outside
```

The tools are what the Agent can do on the person's machine. They are Go code in the harness, so they work the same with the window and with the headless command. No tool asks before it acts: the person sees each call in the conversation and can stop the Run.

---

## F3.1: Read a file

The Agent reads a file of the Workspace. A large file is read in parts.

- **Design**:
  - [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)

**Stories** (1):

- The person asks about a piece of code, to get an answer drawn from the file itself.

---

## F3.2: Write and edit a file

The Agent creates a file or changes part of one.

- **Design**:
  - [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)

**Stories** (1):

- The person asks for a change, to have it made in their files without copying it by hand.

---

## F3.3: Search

The Agent finds files by name and lines by content across the Workspace.

- **Design**:
  - [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)

**Stories** (1):

- The person asks where something is used, to learn it without knowing the file.

---

## F3.4: Shell

The Agent runs a command in the Workspace and reads what it prints. The command can do whatever the person can do in a terminal, and nothing stands in its way but the person ([F1.6: Control a Run in flight](F1-conversation.md#f16-control-a-run-in-flight)).

- **Stance**: [Who stands between the Agent and a tool?](../PHILOSOPHY.md#who-stands-between-the-agent-and-a-tool)
- **Design**:
  - [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)

**Stories** (1):

- The person asks the Agent to run the tests, to have it read the failures and fix them.

---

## F3.5: MCP servers

The person names MCP servers in the configuration, and their tools join the Agent's own. Gotato Desktop holds one connection to each server and shares it among all Sessions, so a second Session starts no second server.

The servers named in the configuration can change between Runs ([F4.5: Changes at the next Run](F4-configuration.md#f45-changes-at-the-next-run)).

- **Design**:
  - [1. Gotato through its public API only](../DESIGNS.md#1-gotato-through-its-public-api-only)
  - [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)
  - [6. One more Session costs a goroutine](../DESIGNS.md#6-one-more-session-costs-a-goroutine)

**Stories** (1):

- The person adds an MCP server for their tracker, to work on its tickets from a conversation.
