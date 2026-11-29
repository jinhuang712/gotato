# Gotato Desktop

![Gotato Desktop](assets/hero.svg)

> A Go agent harness built as a service: cheap enough to run by the dozen, the same at a desk and in the cloud, with a native desktop app as its first way in.

Gotato Desktop (`apps/desktop`) is the native desktop app and agent harness inside the [Gotato](../../README.md) monorepo. An agent in it is a goroutine while it works and a record on disk while it waits, so one more agent costs almost nothing. What sets it apart is that it is Go all the way: one binary with no cgo, whose window is native UI and never a web page.

> [!NOTE]
> A proof of concept lives in this module (`cmd/gotato-desktop`, `cmd/gotato-run`), and nothing is released. The docs below say what Gotato Desktop will be and in which order.

---

## Run

From `apps/desktop`, with `ANTHROPIC_API_KEY` set (or saved in `~/.config/gotato/env`, optionally with `GOTATO_MODEL`, `GOTATO_EFFORT`, `GOTATO_ENDPOINT`):

```sh
cd apps/desktop
go run ./cmd/gotato-desktop          # native window
go run ./cmd/gotato-run "your prompt" # headless prompt, events as JSON lines
```

Check this module from the repository root with `scripts/check.sh apps/desktop`.

---

## What it does

Every line is planned:

- 🪶 **Cheap agents**: A new Session starts a goroutine and no process, so many work side by side.
- 🗂️ **Done and not archived**: A finished conversation is set aside and stays whole, while memory takes care of itself.
- 🔄 **No reload**: A changed skill, rule or MCP server counts from the next request.
- 🖥️ **A native window**: Go draws every pixel, and the app stays light enough to leave open all day.
- 🧰 **A harness with no window**: The same tools and configuration run behind a command, and later on a server.
- 🔍 **What the model sees**: The window shows what each request holds and what it costs.

---

## Architecture

```
ways in         a native window (cmd/gotato-desktop) · a headless command (cmd/gotato-run)
                      │
harness         tools · skills · rules · configuration, shared by every Session
                      │  (public API only; boundary_test.go forbids gotato/internal/)
Gotato runtime  the loop, the Session and its record (root module at ../..)
```

---

## Docs

12 docs:

- [PROPOSAL.md](PROPOSAL.md): Why Gotato Desktop should exist.
- [PHILOSOPHY.md](PHILOSOPHY.md): The stances it is built on.
- [DESIGNS.md](DESIGNS.md): The guidelines every design must meet.
- [GLOSSARY.md](GLOSSARY.md): What its words mean.
- [FEATURES.md](FEATURES.md): What it does and will do.
- [plan/GOALS.md](plan/GOALS.md): What is checked and how.
- [plan/ROADMAP.md](plan/ROADMAP.md): When, and how far along.
- [plan/ISSUES.md](plan/ISSUES.md): The agreed work that adds no capability.
- [plan/TODO.md](plan/TODO.md): What is still open.
- [specs/decisions/](specs/decisions/): The choices made and the ones not taken.
- [CHANGELOG.md](CHANGELOG.md): What changed in each release.
- [AGENTS.md](AGENTS.md): How the work goes here.

---

## License

Gotato is licensed under the [Apache License 2.0](../../LICENSE).
