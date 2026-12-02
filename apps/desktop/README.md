# Gotato Desktop

![Gotato Desktop](assets/hero.svg)

> The native desktop client of Gotato's harness: one zero-cgo Go binary that draws its own window, with no webview.

Gotato Desktop (`apps/desktop`) is the native desktop Client of the harness inside the [Gotato](../../README.md) monorepo, and the binary that starts the harness's local Daemon. The harness under it has documents of its own, in [../../docs/harness/README.md](../../docs/harness/README.md). The desktop window (`window/`) draws native UI with zero cgo and zero webview.

> [!NOTE]
> A first cut of the app lives in this module, and nothing is released yet. It has been checked with fake models and offscreen tests only: it has not run with a real model or in a window on screen. [FEATURES.md](FEATURES.md) names what each part still lacks.

---

## Run

Save a provider's key as a line in `~/.config/gotato/env`, under the provider's own variable, such as `ANTHROPIC_API_KEY=...` or `DEEPSEEK_API_KEY=...` (an app opened from the Finder does not see a shell's variables). The file is read again for each prompt, so nothing restarts after an edit. `~/.config/gotato/models.json` is optional and names the default model, the models to offer and any provider of your own; [F4: Configuration](../../docs/harness/features/F4-configuration.md) describes it.

```sh
scripts/desktop-app.sh                # from the repository root: builds apps/desktop/build/Gotato.app
(cd apps/desktop && go run ./cmd/gotato-desktop)        # the window, which finds the Daemon or starts it
```

The harness and the app are two Go modules, `harness/` and `apps/desktop/`. Check both from the repository root with `scripts/check.sh harness apps/desktop`.

---

## What it does

The list is the plan. [FEATURES.md](FEATURES.md) marks what is built of each item:

- 🪶 **Client–Daemon with self-spawn**: One zero-cgo Go binary runs the pure native UI Client and auto-spawns the local Daemon (`Detach`/`Reattach` and zero-downtime `NotWriter`/`Drain` upgrades).
- 🖥️ **Native window**: Go draws every pixel with live `Progress`, collapsible tool cards, Steer/Interrupt/Stop controls, conversation-only navigation, and the `Overview` sidebar.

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
