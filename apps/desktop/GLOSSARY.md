# Glossary

Gotato Desktop uses the runtime's terms as [../../docs/runtime/GLOSSARY.md](../../docs/runtime/GLOSSARY.md) defines them, and the harness's terms as [../../docs/harness/GLOSSARY.md](../../docs/harness/GLOSSARY.md) defines them.

`apps/desktop` has 3 terms of its own:

- **Card**: One subject of the open conversation, such as its Context, with a line around it. It stands in the right sidebar, in three sizes, or over the composer, as one line or open.
  - In code: `window/cards.go`.
  - Not: widget · module · panel.
- **Gotato Desktop**: The native desktop app under `apps/desktop`: the window, and the binary that starts the harness's Daemon on a desk.
- **Window**: The desktop Client's part that renders native UI, subscribes to Daemon HTTP + SSE streams, and sends user input.
  - In code: `window/`.
  - Not: front end · GUI.
