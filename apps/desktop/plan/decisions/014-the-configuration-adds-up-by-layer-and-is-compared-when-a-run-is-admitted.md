# 014. The configuration adds up by layer, lives in two roots, and is compared when a Run is admitted

Decided: 2026-12-02

---

## The problem

The first cut of the configuration made three choices that nobody had confirmed: how a layer combines with the one above it, where the files live, and how a change on disk is noticed.

---

## The choice

- **Layers add up.** Rules add up, Global first and Workspace after; a Workspace skill replaces a Global skill of the same name; a Folder's `AGENTS.md` is listed in the instruction, for the model to read before it works there.
- **Two roots, by who writes.** What the person writes is in `~/.config/gotato`: the key file `env`, the Global `AGENTS.md`, `skills/` and `models.json`. What the Daemon and the window write is in `~/.gotato`: `sessions/`, `run/`, `tasks/`, `logs/`, `catalog.json` and `window.json`.
- **No file watcher.** The registry compares the files when a Run is admitted.

---

## Not chosen

- **A file watcher.** It adds one thing, a banner that says a change is waiting, and costs a dependency or a polling loop, since Go's standard library has none. [O3: A changed configuration counts at the next Run](../GOALS.md#o3-a-changed-configuration-counts-at-the-next-run) is met without it.
- **One root for everything.** The files a person edits and backs up would sit among the files the Daemon writes.

---

## Consequences

A change to a rule or a skill counts at the next Run, and nothing in the window says that one is waiting. A person's own files are in one folder, apart from what the Daemon writes.
