# 003. A headless command and no terminal UI

Decided: 2026-11-29

---

## The problem

Gotato Desktop is measured against agent CLIs as well as desktop apps, and the harness has to be checked before a window exists. Both need a way to run the harness from a terminal.

---

## The choice

`apps/desktop` has one headless command, `cmd/gotato-run`: one prompt goes in, the events come out as JSON, and the command exits. It is a tool for tests and measurements, and its flags, fields and exit codes promise nothing.

---

## Not chosen

- **An interactive terminal UI**: It is a second interface to render and lay out, and no daily work has asked for it.
- **No command at all**: The harness could then be checked only through the window, so a failure of the toolkit would stop all work on the tools and the configuration.

---

## Consequences

- The harness can be built and checked while the window is still failing its checks.
- The agent CLIs are compared in their own headless modes, like against like.
- A terminal UI stays possible later, since the harness already stands apart from the window.
- A script outside the project may not rely on the command.
