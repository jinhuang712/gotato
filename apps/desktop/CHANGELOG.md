# Changelog

---

## Unreleased

---

### Conversation

A window (`gotato-desktop`) shows one conversation. You type a message and press Enter, and the reply streams in as Markdown. Shift+Enter breaks the line, and Enter sends nothing while an input method is composing.

---

### Headless command

`gotato-run "<prompt>"` runs one prompt with no window and prints each event as a line of JSON.

---

### Model

The model is set by 4 environment variables: `ANTHROPIC_API_KEY` · `GOTATO_MODEL` · `GOTATO_EFFORT` · `GOTATO_ENDPOINT`. A key that is not in the environment is read from `~/.config/gotato/env`.
