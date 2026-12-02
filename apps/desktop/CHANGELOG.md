# Changelog

---

## Unreleased

---

### Conversation

A window (`gotato-desktop`) shows the list of conversations and the one that is open. You type a message and press Enter, and the reply streams in as Markdown, with the model's thinking as a line that unfolds. Shift+Enter breaks the line, and Enter sends nothing while an input method is composing.

Each tool call shows where it happened as one line of text, such as `Edited window/chat.go +42 −118`, that unfolds to what came back. The tool calls between two messages are one run of work: while it goes, its running line pulses and counts its time, and once a reply follows it folds to one line, such as `Worked for 41s`, that a click unfolds. While a Run goes, Enter sends a message at the next step, Command+Enter when the task ends, Option+period interrupts, and Escape or the Stop button ends the Run. The Agent's steps show over the composer as a checklist, each as the Agent last reported it and only once its report was accepted, and queued messages in a block of their own.

Motion answers what the person does: a fold opens and closes over a fifth of a second, a panel comes out of its button, the sidebar slides, the composer glides from the middle of a new conversation to the foot, and the view glides to the end of a reply. A reply's words show the moment they arrive. Text fades at the upper and lower edge of the conversation instead of being cut. Every button has a pressed state, the composer keeps the focus after a send, and Command+Down jumps to the end.

Command+F finds text in the conversation: a field at the upper right counts the matches, Enter and Shift+Enter move between them, and work that holds a match unfolds. A right click on a message copies it; on a reply it copies the text or the Markdown, or quotes it into the composer; on a tool call it copies the command, the path or the output. A tool result too long to keep says how much of it is shown. A wide table wraps its cells to fit the column, and scrolls sideways only when it has too many columns to fit.

The window names things as the person does: a model by its name and an effort as a word, never a model ID, a process ID or a code of the runtime. A new conversation opens on one line and the composer under it. The sidebar, the conversation and the Overview share one neutral ground parted by hairlines, and the conversation is a narrow column.

---

### Sessions and the Daemon

The window is a Client. A background process, the Daemon (`gotato-desktop daemon`), owns every conversation, and the window finds it or starts it. Closing the window ends no Run, and a window opened later shows the conversation where it stands. A right click on a conversation in the sidebar renames or deletes it, and a title the person gave is kept over the Agent's later ones, which the Agent is told when it reports one. The header's menu also renames, copies the conversation as Markdown, exports it to a file, opens Context, compacts and deletes. Conversations are kept in `~/.gotato/sessions`. The Daemon ends by itself once no window, Run or background task holds it.

When the Daemon dies without warning, the window finds or starts another within seconds and goes on with it, and what was typed stays in the composer. A tool call the dead Daemon left without a result is shown as interrupted and gets no stored result: nothing runs it again, and at the next message the Agent is told that the call stopped and that its effect is unknown.

`gotato-desktop` with an argument it does not know prints its usage and opens no window.

The Daemon answers its own routes and 6 of the runtime's, the ones a Client calls: the health check, and the stream, the context, compact, abort and delete of one conversation. Any other path answers 404.

A conversation works in the folder picked for it before its first message.

---

### Tools

An Agent has 4 tools for the folder it works in: `read`, `write`, `edit` and `bash`. A command can run in the background. `write` and `edit` change files inside the folder only. `edit` takes one replacement as two strings, or several as a list that applies whole or not at all. No tool asks for approval. The Agent reports its progress beside its other tool calls, so a report costs no request of its own.

---

### Configuration

Rules are read from `AGENTS.md` in `~/.config/gotato` and in the conversation's folder, and skills from `skills/<name>/SKILL.md` in `~/.config/gotato` and `.gotato/skills/<name>/SKILL.md` in the folder. A change on disk counts at the next Run. The Settings view shows what was read, and opens a rule, a skill, the key file or the logs folder, or shows it in the Finder.

Settings has an Appearance page: the theme (the system's, light or dark), the text size of the conversation, and whether long code lines wrap, which they do unless it is turned off. The choices are kept across launches. A Shortcuts page lists every key.

---

### Inspection

A ring in the composer shows how full the model's context is, and a click on it opens a panel with the parts of the last request and the cache rate. The Overview pane shows the same, the cost so far, the files changed with their line counts, the files read, the skills loaded and the background tasks, each running one with Stop.

The Context view (Shift+Command+I) lists every request of the conversation: input, cache read, cache write and output tokens, the time to the first token and the cost, with totals and the share of the input read from the cache. It lists the compactions, copies everything as JSON, and compacts on demand. Cost shows for a model whose rates the catalog or `models.json` gives.

---

### Headless command

`gotato-run "<prompt>"` runs one prompt in the current directory with no window, with the same tools, rules and skills, and prints each event as a line of JSON.

---

### Model

A built-in catalog names the providers and their models: each model's name, context window, efforts and rates. A provider is connected when its key is in `~/.config/gotato/env`, a file of `NAME=value` lines, or in the environment, under the provider's own variable such as `ANTHROPIC_API_KEY` or `DEEPSEEK_API_KEY`. The Daemon reads the file again for each prompt, so a key written while it runs serves the next one.

`~/.config/gotato/models.json` is optional: it names the default model and effort, the models the composer offers, and any provider the catalog lacks, with its endpoint, wire and models. Without it, a connected provider offers its 4 newest models and the cheapest one is the default. A model is named `<provider>/<model>`. The composer lists the models by provider, offers only the efforts a model takes, and switches both for the next Run. Cost follows the catalog's rates, with the higher rate past a model's context tier. A reply may be as long as the catalog says its model allows.

Settings has a Models page in two columns: the providers on the left, and on the right the selected provider's key and its models. A key is pasted into a masked field and saved to `env`; a switch on each model shows it in the composer or hides it, and one model is the default. A provider is added from the catalog by a search, or as one's own with its name, wire, endpoint, key variable and models. The catalog refreshes on demand. Every change is written to the same two plain files.

`gotato-run` takes `GOTATO_MODEL` (`<provider>/<model>`) and `GOTATO_EFFORT`.
