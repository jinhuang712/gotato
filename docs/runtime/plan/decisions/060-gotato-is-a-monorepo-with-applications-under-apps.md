# 060. Gotato is a monorepo with applications under apps/

Decided: 2026-11-29    Status: current

## The problem

A native desktop app and agent harness built on Gotato lived in a repository of their own, forcing every fix or addition needed from the runtime behind a tagged release and splitting the project's identity, docs and checks across two trees.

## The choice

Gotato is one monorepo for both its runtime library (the root module and `adapter/*`) and the applications built on it under `apps/`, starting with `apps/desktop` under the unified Gotato name. `apps/desktop` is a Go module of its own with a local `replace` to `../..`, and `apps/desktop/boundary_test.go` forbids any file under `apps/desktop` from importing a package under `gotato/internal/`.

## Not chosen

- **Two separate repositories**: Waiting on a tagged runtime release slowed day-to-day work on the app and harness while forcing local `go.work` overrides to test changes together.
- **Placing the app and harness inside the root Go module**: Adding UI toolkit dependencies and desktop concerns to the root `go.mod` would bloat every cloud service importing `gotato` and break decisions [010](010-gotato-is-a-light-library-with-a-versioned-contract.md) and [026](026-gotato-ships-no-machine-no-client-and-no-tool-catalog.md).

## Consequences

- The root runtime and its adapters stay small for cloud services, while applications under `apps/` stay above the runtime behind `boundary_test.go`.
- Runtime changes reach `apps/desktop` in the same commit and are tested together by `scripts/check.sh` and CI.
- The repository holds seven Go modules: the root, `adapter/http`, `adapter/mcp`, `internal/cmd/gotato`, `examples/larkbot`, `bench/refservice` and `apps/desktop`.
