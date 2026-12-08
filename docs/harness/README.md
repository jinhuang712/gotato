# Harness

> A general-purpose Go agent harness built as a service cluster: cheap enough to run by the dozen, the same at a desk and in the cloud, with a native desktop client as its first way in.

The harness (`harness/`) is the agent harness inside the [Gotato](../../README.md) monorepo. Inside it, decoupled Go services provide shared sandbox execution, shared MCP servers and resources, and a shared multi-agent orchestration layer over Gotato Runtime. An active Session is a goroutine while it works and a compact record on disk while it waits. The harness carries no window: [Gotato Desktop](../../apps/desktop/README.md) is its first Client, and the headless command `gotato-run` is another.

> [!NOTE]
> A first cut of the harness lives in its module, and nothing is released yet. [FEATURES.md](FEATURES.md) names what each part still lacks.

---

## Run

Save a provider's key as a line in `~/.config/gotato/env`, under the provider's own variable, such as `ANTHROPIC_API_KEY=...` or `DEEPSEEK_API_KEY=...`, or, with a ChatGPT Plus or Pro plan and no key, run `GOTATO_SIGN_IN=chatgpt gotato-run` and open the address it prints. The file is read again for each prompt, so nothing restarts after an edit. `~/.config/gotato/models.json` is optional and names the default model, the models to offer and any provider of your own; [features/F4-configuration.md](features/F4-configuration.md) describes it.

```sh
(cd harness && go run ./cmd/gotato-run "your prompt")   # one prompt, the answer as text; --json prints each event
```

Check the module from the repository root with `scripts/check.sh harness`.

---

## What it does

The list is the plan. [FEATURES.md](FEATURES.md) marks what is built of each item:

- 🧩 **Logical service cluster**: Shared Sandbox execution (`read`, `write`, `edit`, `bash`), shared MCP Servers & Resources, and shared Multi-Agent Orchestration run in-process locally and deploy cleanly to servers.
- 🧊 **Automatic `Set Aside` & lease exit**: Sessions leave memory after 30 or 60 idle minutes, as long as their provider keeps the prompt cache, and the Daemon exits to `0 MB` when all leases drop.
- 🔄 **Zero-reload RCU config**: Edited skills, rules, and MCP servers swap atomically between Runs with connection draining and zero mid-Run cache breaks.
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

- [PROPOSAL.md](PROPOSAL.md): Why the harness and its desktop client exist, one pitch for both.
- [PHILOSOPHY.md](PHILOSOPHY.md): The stances it is built on.
- [DESIGNS.md](DESIGNS.md): The guidelines every design must meet.
- [GLOSSARY.md](GLOSSARY.md): What its words mean.
- [FEATURES.md](FEATURES.md): What it does and will do (grouped under [features/](features/)).
- [plan/GOALS.md](plan/GOALS.md): What is checked, the 6-dimension / 40-metric / 4-tier evaluation framework, and how it runs.
- [plan/ROADMAP.md](plan/ROADMAP.md): Checkpoints, current status, and next steps.
- [plan/ISSUES.md](plan/ISSUES.md): Concrete test, baseline, and acceptance work.
- [plan/TODO.md](plan/TODO.md): Open discussions and ideas.
- [plan/decisions/README.md](plan/decisions/README.md): The choices made and the ones not taken.
- [specs/ARCHITECTURE.md](specs/ARCHITECTURE.md): How the Clients, the Daemon cluster, and Gotato Runtime fit together.
- [specs/eval.md](specs/eval.md): How the evaluation pipeline in `/eval/` runs a task and reads what happened.
- [specs/events-and-notices.md](specs/events-and-notices.md): Every kind of Event and of notice, and what of each Event reaches the model.
- [CHANGELOG.md](CHANGELOG.md): What changed in each release.
- [../../apps/desktop/AGENTS.md](../../apps/desktop/AGENTS.md): Module rules of the harness and the app (extending [../../AGENTS.md](../../AGENTS.md)).

---

## License

Gotato is licensed under the [Apache License 2.0](../../LICENSE).
