# Gotato Desktop

![Gotato Desktop](assets/hero.svg)

> A light, native agent for everyday work: hand it a bug to find, a folder to sort, a document to read, a report to write or a script to run. One Go binary draws its own window, with no webview.

Gotato Desktop (`apps/desktop`) is the native desktop Client of the harness inside the [Gotato](../../README.md) monorepo, and the binary that starts the harness's local Daemon. The harness under it has documents of its own, in [../../docs/harness/README.md](../../docs/harness/README.md). The desktop window (`window/`) draws native UI with zero cgo and zero webview.

> [!NOTE]
> A first cut of the app lives in this module, and nothing is released yet. It has run with a real model in a window on screen on macOS; its tests run offscreen on macOS and on Linux, and it has not run on Windows. [FEATURES.md](FEATURES.md) names what each part still lacks.
>
> The Agent changes files and runs commands without asking first, and the app cannot undo what it did. Keep a folder that matters in Git, or keep a copy of it.

---

## Run

The app is built from source for now, and an install for macOS, Windows and Linux is planned.

```sh
scripts/desktop-app.sh                # from the repository root: builds apps/desktop/build/Gotato.app on macOS
(cd apps/desktop && go run ./cmd/gotato-desktop)        # the window, which finds the Daemon or starts it
```

At its first start the app opens on Settings → Models: continue with ChatGPT, or add a provider's key. The key is kept as a line in `~/.config/gotato/env`, under the provider's own variable, such as `ANTHROPIC_API_KEY=...`, and a developer may write that line by hand (an app opened from the Finder does not see a shell's variables). The file is read again for each prompt, so nothing restarts after an edit. `~/.config/gotato/models.json` is optional and names the default model, the models to offer and any provider of your own; [F4: Configuration](../../docs/harness/features/F4-configuration.md) describes it.

The harness and the app are two Go modules, `harness/` and `apps/desktop/`. Check both from the repository root with `scripts/check.sh harness apps/desktop`.

---

## What it does

The list is the plan. [FEATURES.md](FEATURES.md) marks what is built of each item:

- 🪶 **Work that outlives the window**: One Go binary opens the window and starts the agent's service in the background, so closing, crashing or updating the window loses no work (`Detach`, `Reattach`, and an upgrade in the middle of a Run).
- 🖥️ **A native window**: Go draws every pixel: replies as they arrive, each step the agent takes, the controls to steer or stop it, and what the model sees and costs.

---

## Docs

Start with [plan/ROADMAP.md](plan/ROADMAP.md) and [plan/ISSUES.md](plan/ISSUES.md) to see what is open, or [../../ROADMAP.md](../../ROADMAP.md) for the whole monorepo.

- [PROPOSAL.md](../../docs/harness/PROPOSAL.md): Why the harness and its desktop client exist, kept with the harness.
- [PHILOSOPHY.md](PHILOSOPHY.md): The stances it is built on.
- [DESIGNS.md](DESIGNS.md): The guidelines every design must meet.
- [GLOSSARY.md](GLOSSARY.md): What its words mean.
- [FEATURES.md](FEATURES.md): What it does and will do (grouped under [features/](features/)).
- [plan/GOALS.md](plan/GOALS.md): What is checked of the window.
- [plan/ROADMAP.md](plan/ROADMAP.md): Checkpoints, current status, and next steps.
- [plan/ISSUES.md](plan/ISSUES.md): Concrete test, baseline, and acceptance work.
- [plan/TODO.md](plan/TODO.md): Open discussions and ideas.
- [plan/decisions/README.md](plan/decisions/README.md): The choices made and the ones not taken.
- [specs/ARCHITECTURE.md](specs/ARCHITECTURE.md): The app's packages, what the window owns, and how it is tested.
- [specs/UIUX.md](specs/UIUX.md): Window layout, conversation stream, controls, and Overview UI/UX spec.
- [prototype/README.md](prototype/README.md): Visual wireframe pages for evaluating UI options.
- [CHANGELOG.md](CHANGELOG.md): What changed in each release.
- [../../docs/harness/README.md](../../docs/harness/README.md): The documents of the harness, with its architecture.
- [AGENTS.md](AGENTS.md): Module rules (extending [../../AGENTS.md](../../AGENTS.md)).

---

## License

Gotato is licensed under the [Apache License 2.0](../../LICENSE).
