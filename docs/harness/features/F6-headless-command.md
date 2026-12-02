# F6: Headless command

```
F6: Headless command
└── F6.1: One prompt in and events out
```

The headless command runs the harness with no window. It exists for tests and measurements: it lets the harness be checked before the window works, and it lets the harness be measured against agent CLIs in their own headless modes. Its flags, fields and exit codes promise nothing to a script outside the project.

---

## F6.1: One prompt in and events out

The person or a script gives the command one prompt. The command runs it with the same tools and configuration the window would use, prints each event as a line of JSON and exits when the Run settles. A script may give it several prompts in a file, and it sends them to one conversation in order, each after the Run before it has completed.

- **Stance**: [1. Is a harness an app or a service cluster?](../PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Design**:
  - [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)
- **Why**:
  - [003: A headless command and no terminal UI](../plan/decisions/003-a-headless-command-and-no-terminal-ui.md)

**Stories** (2):

- A test runs a task through the harness, to check a tool with no window on screen.
- A measurement script runs the same task in the harness and in an agent CLI, to compare what each takes.
