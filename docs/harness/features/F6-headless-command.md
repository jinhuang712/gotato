# F6: Headless command

```
F6: Headless command
└── F6.1: One prompt in and events out
```

The headless command runs the harness with no window, for a developer's script, a server and a measurement alike. The project's own tests check the harness through it, and the evaluation measures it against agent CLIs in their own headless modes. Its flags, fields and exit codes are not yet a contract that a script outside the project can rely on, and the one that is planned is written below.

---

## F6.1: One prompt in and events out

The person or a script gives the command one prompt. The command runs it with the same tools and configuration the window would use, prints each event as a line of JSON and exits when the Run settles. A script may give it several prompts in a file, and it sends them to one conversation in order, each after the Run before it has completed. A Run that does not complete ends the command with an error, and both the event that ends the Run and that error say what the Run's error said, such as a provider's answer to a request it refused.

The command is to work as the harness does everywhere else unless a flag says otherwise, as the maintainer set on 2026-12-07: it is a Client of the Daemon, as the window is ([1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)). None of this is built: today the command has no flags, and it runs the harness in its own process, where its conversation is gone when it exits. The table shows the contract that is planned.

| Part | Planned |
|---|---|
| The prompt | the words of its arguments, or what it reads from standard input |
| `--model`, `--effort` | the model and the effort of the Run, in place of the person's default |
| The output | the final answer as text, and with `--json` each event as a line of JSON |
| The conversation | kept by the Daemon where the window's are, so the window lists it; the command starts a Daemon when none runs |
| `--continue`, `--session` | the newest conversation of the current directory, or the one named, goes on |
| `--temporary` | a conversation that is not kept: it runs in the command's own process and is gone when the command exits, as every run of the command is today |
| Control+C | stops the Run, as Stop does in the window; a command that ends any other way leaves its Run going in the Daemon |
| The exit code | 0 when the Run completed, 1 when it did not, 2 for a wrong use, and 130 after Control+C |

- On 2026-12-07, Claude Code by its help, and pi, opencode and the Codex CLI by their source, each printed the final answer by default, had a flag for the model and one for a line of JSON per event, and continued an earlier conversation.
- The project's tests and its evaluation run the command with `--temporary`, so a trial shares nothing with another and leaves no conversation behind.

- **Stance**: [1. Is a harness an app or a service cluster?](../PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Design**:
  - [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)
- **Why**:
  - [003: A headless command and no terminal UI](../plan/decisions/003-a-headless-command-and-no-terminal-ui.md)

**Stories** (3):

- A developer's script hands a task to the harness on a server and reads its result from the events.
- A test runs a task through the harness, to check a tool with no window on screen.
- A measurement script runs the same task in the harness and in an agent CLI, to compare what each takes.
