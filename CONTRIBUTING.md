# Contributing

Gotato is a monorepo holding **Gotato Runtime** (`docs/runtime/`, the root library module plus `adapter/http` and `adapter/mcp`) and **Gotato Desktop** (`apps/desktop/`, the native desktop app and agent harness). A change is welcome when it keeps each product line small, respects module boundaries, and keeps the contracts intact. For how to use Gotato, see [README.md](README.md) and [docs/runtime/README.md](docs/runtime/README.md); for current priorities, see [ROADMAP.md](ROADMAP.md).

## Before you start

A change to the Runtime passes one test first: would a Go service that embeds an agent want this on its own? Anything else belongs to an application built on Gotato (`apps/desktop/`, `examples/larkbot/`), and *Not planned* in [docs/runtime/FEATURES.md](docs/runtime/FEATURES.md#not-planned) lists what was already ruled out, with the reason. For `apps/desktop/`, see [apps/desktop/AGENTS.md](apps/desktop/AGENTS.md) and *Not planned* in [apps/desktop/FEATURES.md](apps/desktop/FEATURES.md#not-planned).

- **Ask first** in an issue for anything bigger than a fix, so the design is agreed before the code.
- **A choice with another way open** becomes a decision in the active product's `plan/decisions/` ([runtime](docs/runtime/plan/decisions/README.md) or [desktop](apps/desktop/plan/decisions/README.md)), written when the choice is made.
- **A break** of the Go API, the HTTP contract or a stored shape needs a before-and-after note in [docs/runtime/CHANGELOG.md](docs/runtime/CHANGELOG.md).

## Set up

The repository holds seven Go modules:

| Module | Minimum Go version |
|---|---|
| `.` (root), `adapter/http`, `internal/cmd/gotato`, `bench/refservice` | Go 1.24 |
| `adapter/mcp` | Go 1.25.0 |
| `examples/larkbot` | Go 1.26.0 |
| `apps/desktop` | Go 1.27.3 |

Use the newest Go version among the modules you run (Go 1.27.3+ to check every module). Nothing else is needed: the tests run with no network and no model provider.

## Make a change

- **One concern per branch,** named with a type prefix such as `fix/` or `feat/`, and one change per commit where it is practical.
- **A fix comes with a test** that fails before it.
- **The docs move with the code:** a change to what a user sees updates the product line's `FEATURES.md` and `CHANGELOG.md` in the same change, and a change to how a part works updates its spec.
- **Never rewrite shared history** or force-push `main`.

[AGENTS.md](AGENTS.md) holds the full rules for this repository, for people and coding agents alike.

## Checks

`scripts/check.sh` runs every check: gofmt, build, vet, tests with the race detector, and the linter where it is installed, in every module. `scripts/check.sh adapter/http` runs one module. A change is ready when the modules it touched pass.

## Cut a release

The root module and the two adapters a service imports, `adapter/mcp` and `adapter/http`, are tagged together; each adapter's tag carries its path, such as `adapter/mcp/v0.3.0`. The test CLI, the example, the benchmark and `apps/desktop` are modules too, and they are not for `go get`. No release script exists yet, so the steps are manual.

1. **Set every module's `require` of the root.** In the release commit, every `go.mod` that requires the root names the new root version. The adapters need it because a consumer ignores the `replace` that points at `../..`; the test CLI, the example, the benchmark and `apps/desktop` need it because they import the root or adapters, and `go build` stops with "updates to go.mod needed" while the two versions differ.
2. **Wait for CI on the commit you tag.** Push `main`, and tag only once CI passes on it in every module: `scripts/check.sh` runs with your Go, and CI runs each module with the Go its `go.mod` names, the oldest it supports.
3. **Push the root tag first,** since each adapter requires the root at a release.
4. **Push the adapter tags** at once after it, on the same commit, and warm the proxy with a `.info` request for each tag, such as `curl https://proxy.golang.org/github.com/<owner>/gotato/adapter/mcp/@v/v0.3.0.info`.
5. **Check from a clean module cache.** In a new module, with `GOMODCACHE` set to a temporary directory, run `go get` for the root and for each adapter at the new tag. Announce the release only when this passes.
6. **Expect lag.** A new nested tag can take minutes, sometimes about an hour, to appear on proxy.golang.org; a consumer can set `GOPROXY=direct` until it does.
