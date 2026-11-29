# Glossary

Gotato Desktop uses the runtime's terms as [../../GLOSSARY.md](../../GLOSSARY.md) defines them, 10 of them: Agent · Session · Run · Turn · Context · Segment · Record · Steer · Interrupt · warm Session.

`apps/desktop` has 11 terms of its own:

- **Gotato Desktop**: The agent harness and its native desktop app under `apps/desktop`, built on Gotato's runtime.
- **Harness**: The part between the ways in and the runtime that holds the tools and the configuration.
  - It has no window.
  - In code: `harness/`.
  - Not: backend · core.
- **Window**: The desktop app's part that the person sees and types into.
  - In code: `window/`.
  - Not: front end · GUI.
- **Headless command**: A command that runs the harness with no window, with one prompt in and events out.
  - It is a tool for tests and measurements.
  - In code: `cmd/gotato-run/`.
  - Not: CLI · TUI.
- **Workspace**: A project directory the person opens in Gotato Desktop, in which its Sessions work.
  - Not: project · repo.
- **Folder**: A directory inside a Workspace that carries configuration of its own.
  - Not: subproject.
- **Open**: The state of a conversation the person is still working on.
  - Not: active.
- **Done**: The state of a conversation the person set aside, which stays whole and can be opened again.
  - Not: closed · finished.
- **Archived**: The state of a conversation the person put away for good.
  - Not: deleted.
- **Stop**: End the whole Run.
  - Gotato's runtime name for it is Abort.
  - Not: cancel · kill.
- **Baseline**: A product Gotato Desktop is measured against, with the number measured on it.
  - Not: competitor.
