# 003. A headless command and no terminal UI

Decided: 2026-11-29

---

## The problem

Gotato Desktop is measured against agent CLIs as well as desktop apps, and the harness has to be checked before a window exists. Both need a way to run the harness from a terminal.

---

## The choice

The harness has one headless command, `harness/cmd/gotato-run`: a prompt goes in, the answer or the events come out, and the command exits. It is a supported way to use the harness, for scripts and servers as well as for tests and measurements, as the maintainer set on 2026-12-07, and its flags, its output and its exit codes are a contract ([F6.1: One prompt in and events out](../../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)).

---

## Not chosen

- **An interactive terminal UI**: It is a second interface to render and lay out, and no daily work has asked for it.
- **No command at all**: The harness could then be checked only through the window, so a failure of the toolkit would stop all work on the tools and the configuration.

---

## Consequences

- The harness can be built and checked while the window is still failing its checks.
- The agent CLIs are compared in their own headless modes, like against like.
- A terminal UI stays possible later, since the harness already stands apart from the window.
- A script outside the project may rely on the command, so a change to a flag, to its output or to an exit code is a break and is written down as one.
