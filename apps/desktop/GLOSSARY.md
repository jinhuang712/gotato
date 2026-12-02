# Glossary

Gotato Desktop uses the runtime's terms as [../../docs/runtime/GLOSSARY.md](../../docs/runtime/GLOSSARY.md) defines them, and the harness's terms as [../../docs/harness/GLOSSARY.md](../../docs/harness/GLOSSARY.md) defines them.

`apps/desktop` has 2 terms of its own:

- **Gotato Desktop**: The agent harness and its native desktop client under `apps/desktop`, built on Gotato's runtime.
- **Window**: The desktop Client's part that renders native UI, subscribes to Daemon HTTP + SSE streams, and sends user input.
  - In code: `window/`.
  - Not: front end · GUI.
