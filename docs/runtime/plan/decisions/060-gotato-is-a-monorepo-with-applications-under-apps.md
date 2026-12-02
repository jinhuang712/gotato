# 060. Gotato is a monorepo with applications under apps/

Decided: 2026-11-29

## The problem
A native desktop app and agent harness built on Gotato lived in a repository of their own, so every fix they needed from the runtime waited for a tagged release, and the project's identity, docs and checks were split across two trees.

## The choice
Gotato is one monorepo for its runtime library and the applications built on it under `apps/`, starting with `apps/desktop`. The app is a Go module of its own with a local `replace`, and a boundary test keeps it from importing the runtime's `internal/` packages.

## Not chosen
- Two separate repositories: waiting on a tagged runtime release slowed day-to-day work on the app.
- The app inside the root Go module: UI toolkit dependencies in the root `go.mod` would land in every cloud service that imports Gotato ([010](010-gotato-is-a-light-library-with-a-versioned-contract.md), [026](026-gotato-ships-no-machine-no-client-and-no-tool-catalog.md)).

## Consequences
The runtime and its adapters stay small for cloud services, and a runtime change reaches the app in the same commit, tested together by `scripts/check.sh` and CI.
