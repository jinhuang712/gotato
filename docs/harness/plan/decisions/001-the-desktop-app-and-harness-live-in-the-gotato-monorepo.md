# 001. The desktop app and harness live in the Gotato monorepo

Decided: 2026-11-29

---

## The problem

The desktop app and its harness share one codebase, one runtime and one maintainer with Gotato's core library. An earlier decision placed them in a repository of their own so their dependencies and daily-tool features would stay out of the root library module, at the cost of waiting on a tagged runtime release for every fix or new capability needed by the desktop app.

---

## The choice

The desktop app and harness live inside the Gotato repository at `apps/desktop` under the unified Gotato name. `apps/desktop` is a nested Go module (`github.com/jinhuang712/gotato/apps/desktop`) with a local `replace` to `../..`, keeping its UI and app dependencies out of the root runtime module and adapters. `apps/desktop/boundary_test.go` fails if any file under `apps/desktop` imports a package under `github.com/jinhuang712/gotato/internal/`.

---

## Not chosen

- **A separate repository**: Splitting one project across two repositories forced unreleased runtime changes behind uncommitted `go.work` overrides and split issues, PRs and CI.
- **Putting the desktop app and harness into the root Go module**: Adding the UI toolkit and desktop dependencies to the root `go.mod` would pull desktop requirements into every cloud service that imports `gotato`.

---

## Consequences

- Runtime fixes reach the desktop app in the same commit with no version lag, while `boundary_test.go` keeps the app honest to Gotato's public API.
- The core runtime (`gotato`, `record`, `store`, `profile`, `host`, `model`) and its adapters (`adapter/http`, `adapter/mcp`) stay minimal and free of UI dependencies.
- `scripts/check.sh` and CI test `apps/desktop` alongside the root module and adapters.
- Nothing in the monorepo depends on `apps/desktop`, so the harness can still become a library module of its own later if needed.
