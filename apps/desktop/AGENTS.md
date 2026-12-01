# AGENTS.md (`apps/desktop`)

This module holds Gotato Desktop (the native desktop app, agent harness, and `gotato-run` headless command). Repository-wide rules, doc conventions, status marks, guard tags, and git flow live in [../../AGENTS.md](../../AGENTS.md).

## Start here

1. Read [../../ROADMAP.md](../../ROADMAP.md) and [plan/ROADMAP.md](plan/ROADMAP.md) for current checkpoint status and next steps.
2. Read [plan/ISSUES.md](plan/ISSUES.md) and [plan/TODO.md](plan/TODO.md) for open acceptance tasks and blocking discussions.
3. Read [PROPOSAL.md](PROPOSAL.md), [PHILOSOPHY.md](PHILOSOPHY.md), [DESIGNS.md](DESIGNS.md), [GLOSSARY.md](GLOSSARY.md), [FEATURES.md](FEATURES.md) (and [features/](features/)), [specs/ARCHITECTURE.md](specs/ARCHITECTURE.md), [specs/UIUX.md](specs/UIUX.md), [plan/GOALS.md](plan/GOALS.md), [plan/decisions/](plan/decisions/README.md), and [CHANGELOG.md](CHANGELOG.md) on demand in full before editing what they own; never hand a doc to a subagent to read or write.

## Module-specific rules

- **Public runtime API only:** `apps/desktop` imports nothing from `github.com/jinhuang712/gotato/internal/`. When the runtime lacks something `apps/desktop` needs, fix the runtime module first under [../../AGENTS.md](../../AGENTS.md) rather than adding workarounds here.
- **Keep the harness UI-free:** Packages under `harness/` and `cmd/gotato-run/` may never import `window/` or `github.com/egoist/mygo`. Both rules are enforced by `boundary_test.go`.
- **One door each way:** A Client reaches the Daemon through the routes `contract` names, and the harness reaches the runtime through `host.Runner`. `boundary_test.go` lists the files that may import the runtime's `store`; the list is meant to shrink, so when the Runner lacks a call, add it to the runtime under [../../AGENTS.md](../../AGENTS.md) and do not add a file to the list.
- **Providers live in `llm`:** What a provider is and how a connection to one is built belongs to the module `llm` at the repository root; one person's keys and choices belong to `harness/accounts`; the package `harness` imports neither.
- **No cgo, no webview:** Every screen is native UI drawn in Go; if a native widget fails a check, fix it here or in the UI toolkit rather than falling back to HTML/webview.
- **Checkpoints build checks first:** For each checkpoint (`CP2`–`CP4`), build its acceptance tests/probes/baselines and see them fail before building its features, then judge the checkpoint by running the same checks again. Do not build checks for unstarted checkpoints or set numeric limits before baseline measurements exist.
- **Run checks:** `scripts/check.sh apps/desktop` from the repository root (runs `gofmt`, `go build`, `go vet`, `go test -race`, and `golangci-lint`). If you also changed the runtime, run `scripts/check.sh . apps/desktop`.
- **Live smoke (Tier 1):** `GOTATO_LIVE=1 GOTATO_LIVE_DIR=<dir> go test -run TestLive -count=1 .` in `apps/desktop` works two tasks through the offscreen window, a real Daemon and a real model (`claude-haiku-5-5`, with the key of `~/.config/gotato/env`), and writes frames of the window and `report.json` (requests, tokens, cache rate, title, steps) to `<dir>`. It costs about a cent, is skipped unless `GOTATO_LIVE` is set, and is the check to run after a change to the instruction, a tool, the Context or the window's stream.
- **The real window, driven:** a build with the `e2e` tag (`go build -tags e2e ./cmd/gotato-desktop`) links the toolkit's automation plugin, which listens on the socket `MYGO_AUTOMATION` names; `mygo-automation` (in the toolkit's module, with its own guide: `mygo-automation skills`) then reads and drives the window on the screen, and `MYGO_FRAME_STATS=all` logs every frame. Start it on a temporary home whose path is short, and only with the maintainer's leave to use the screen.
- **Keep docs in sync:** Update [FEATURES.md](FEATURES.md) (and [features/](features/)), [plan/ROADMAP.md](plan/ROADMAP.md), [plan/ISSUES.md](plan/ISSUES.md), [plan/TODO.md](plan/TODO.md), [plan/GOALS.md](plan/GOALS.md), and [CHANGELOG.md](CHANGELOG.md) in the same change as behavior or status changes, and write forks in the road to [plan/decisions/](plan/decisions/README.md).
