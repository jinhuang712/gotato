# F6: Headless command

```
F6: Headless command
└── F6.1: One prompt in and events out
```

The headless command runs the harness with no window. It exists for tests and measurements: it lets the harness be checked before the window works, and it lets Gotato Desktop be measured against agent CLIs in their own headless modes. Its flags, fields and exit codes promise nothing to a script outside the project.

---

## F6.1: One prompt in and events out

The person or a script gives the command one prompt. The command runs it with the same tools and configuration the window would use, prints each event as a line of JSON and exits when the Run settles.

- **Stance**: [Where does the harness run?](../PHILOSOPHY.md#where-does-the-harness-run)
- **Design**:
  - [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)
- **Why**:
  - [003: A headless command and no terminal UI](../specs/decisions/003-a-headless-command-and-no-terminal-ui.md)

**Stories** (2):

- A test runs a task through the harness, to check a tool with no window on screen.
- A measurement script runs the same task in Gotato Desktop and in an agent CLI, to compare what each takes.
