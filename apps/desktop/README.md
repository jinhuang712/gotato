# Gotato Desktop

![Gotato Desktop](assets/hero.svg)

> A general-purpose Go agent harness built as a service cluster: cheap enough to run by the dozen, the same at a desk and in the cloud, with a native desktop client as its first way in.

Gotato Desktop (`apps/desktop`) is the native desktop Client and local Daemon agent harness inside the [Gotato](../../README.md) monorepo. Inside it, decoupled Go services provide shared sandbox execution, shared MCP servers and resources, and a shared multi-agent orchestration layer over Gotato Runtime. An active Session is a goroutine while it works and a compact record on disk while it waits, and the desktop window (`window/`) draws native UI with zero cgo and zero webview.

> [!NOTE]
> A first cut of the app lives in this module, and nothing is released yet. It has been checked with fake models and offscreen tests only: it has not run with a real model or in a window on screen. [FEATURES.md](FEATURES.md) names what each part still lacks.

---

## Run

Save a provider's key as a line in `~/.config/gotato/env`, under the provider's own variable, such as `ANTHROPIC_API_KEY=...` or `DEEPSEEK_API_KEY=...` (an app opened from the Finder does not see a shell's variables). The file is read again for each prompt, so nothing restarts after an edit. `~/.config/gotato/models.json` is optional and names the default model, the models to offer and any provider of your own; [features/F4-configuration.md](features/F4-configuration.md) describes it.

```sh
scripts/desktop-app.sh                # from the repository root: builds apps/desktop/build/Gotato.app
(cd apps/desktop && go run ./cmd/gotato-desktop)        # the window, which finds the Daemon or starts it
(cd harness && go run ./cmd/gotato-run "your prompt")   # one prompt, events as JSON lines
```

The harness and the app are two Go modules, `harness/` and `apps/desktop/`. Check both from the repository root with `scripts/check.sh harness apps/desktop`.

---

## What it does

The list is the plan. [FEATURES.md](FEATURES.md) marks what is built of each item:

- 🪶 **Client–Daemon with self-spawn**: One zero-cgo Go binary runs the pure native UI Client and auto-spawns the local Daemon (`Detach`/`Reattach` and zero-downtime `NotWriter`/`Drain` upgrades).
- 🧩 **Logical service cluster**: Shared Sandbox execution (`read`, `write`, `edit`, `bash`), shared MCP Servers & Resources, and shared Multi-Agent Orchestration run in-process locally and deploy cleanly to servers.
- 🧊 **Automatic `Set Aside` & lease exit**: Idle Sessions evaporate from memory once their provider prompt cache cools past 30 minutes, and the Daemon exits to `0 MB` when all leases drop.
- 🔄 **Zero-reload RCU config**: Edited skills, rules, and MCP servers swap atomically between Runs with connection draining and zero mid-Run cache breaks.
- 🖥️ **Native window**: Go draws every pixel with live `Progress`, collapsible tool cards, Steer/Interrupt/Stop controls, conversation-only navigation, and the `Overview` sidebar.
- 🧰 **Code facts vs agent intent**: Code maintains objective Lifecycle, Activity, resources, and costs; agents report only semantic `Title`, `Status`, and `Progress`.

---

## Architecture

```text
clients         native window (cmd/gotato-desktop) · headless runner (harness/cmd/gotato-run) · remote HTTPS
                   │  HTTP/1.1 + JSON + SSE (per-PID Unix socket locally, HTTPS remotely)
daemon cluster  Session & Orchestration · RCU Registry · MCP Pool · Shared Sandbox · Store · Model
                   │  public API only; boundary_test.go forbids gotato/internal/
Gotato runtime  the loop, Session, Record, Claim/Drain/NotWriter, Context compaction (../../)
```

---

## Docs

Start with [plan/ROADMAP.md](plan/ROADMAP.md) and [plan/ISSUES.md](plan/ISSUES.md) to see what is open, or [../../ROADMAP.md](../../ROADMAP.md) for the whole monorepo.

- [PROPOSAL.md](PROPOSAL.md): Why Gotato Desktop exists.
- [PHILOSOPHY.md](PHILOSOPHY.md): The stances it is built on.
- [DESIGNS.md](DESIGNS.md): The guidelines every design must meet.
- [GLOSSARY.md](GLOSSARY.md): What its words mean.
- [FEATURES.md](FEATURES.md): What it does and will do (grouped under [features/](features/)).
- [plan/GOALS.md](plan/GOALS.md): What is checked, the 6-dimension / 40-metric / 4-tier evaluation framework, and how it runs.
- [plan/ROADMAP.md](plan/ROADMAP.md): Checkpoints, current status, and next steps.
- [plan/ISSUES.md](plan/ISSUES.md): Concrete test, baseline, and acceptance work.
- [plan/TODO.md](plan/TODO.md): Open discussions and ideas.
- [plan/decisions/README.md](plan/decisions/README.md): The choices made and the ones not taken.
- [specs/ARCHITECTURE.md](specs/ARCHITECTURE.md): How the window Client, Daemon cluster, and Gotato Runtime fit together.
- [specs/UIUX.md](specs/UIUX.md): Window layout, conversation stream, controls, and Overview UI/UX spec.
- [prototype/README.md](prototype/README.md): Visual wireframe pages for evaluating UI options.
- [CHANGELOG.md](CHANGELOG.md): What changed in each release.
- [AGENTS.md](AGENTS.md): Module rules (extending [../../AGENTS.md](../../AGENTS.md)).

---

## License

Gotato is licensed under the [Apache License 2.0](../../LICENSE).
