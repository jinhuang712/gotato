# Contributing

Gotato is a monorepo holding **the model layer** (`docs/models/`: the module `models`), **Gotato Runtime** (`docs/runtime/`: the root module with `core` and `runtime`, and the adapters `adapters/http` and `adapters/mcp`), **the harness** (`docs/harness/`: the agent harness in `harness/`) and **Gotato Desktop** (`apps/desktop/`: the native desktop app). A change is welcome when it keeps each product line small, respects module boundaries, and keeps the contracts intact. For how to use Gotato, see [README.md](README.md) and [docs/runtime/README.md](docs/runtime/README.md); for current priorities, see [ROADMAP.md](ROADMAP.md).

## Before you start

A change to the Runtime passes one test first: would a Go service that embeds an agent want this on its own? Anything else belongs to an application built on Gotato (`harness/`, `apps/desktop/`), and *Not planned* in [docs/runtime/FEATURES.md](docs/runtime/FEATURES.md#not-planned) lists what was already ruled out, with the reason. For `apps/desktop/`, see [apps/desktop/AGENTS.md](apps/desktop/AGENTS.md) and *Not planned* in [apps/desktop/FEATURES.md](apps/desktop/FEATURES.md#not-planned).

- **Ask first** in an issue for anything bigger than a fix, so the design is agreed before the code.
- **A choice with another way open** becomes a decision in the active product's `plan/decisions/` ([runtime](docs/runtime/plan/decisions/README.md), [harness](docs/harness/plan/decisions/README.md) or [desktop](apps/desktop/plan/decisions/README.md)), written when the choice is made.
- **A break** of the Go API, the HTTP contract or a stored shape needs a before-and-after note in [docs/runtime/CHANGELOG.md](docs/runtime/CHANGELOG.md), or in [docs/models/CHANGELOG.md](docs/models/CHANGELOG.md) for the module `models`.

## Set up

The repository holds nine Go modules: `models`, `.` (the root), `adapters/http`, `adapters/mcp`, `harness`, `apps/desktop`, `bench/refservice`, `internal/cmd/gotato` and `eval`. Each of them needs Go 1.27.4 or newer, and nothing else: the tests run with no network and no model provider.

## Make a change

- **One concern per branch,** named with a type prefix such as `fix/` or `feat/`, and one change per commit where it is practical.
- **A fix comes with a test** that fails before it.
- **The docs move with the code:** a change to what a user sees updates the product line's `FEATURES.md` and `CHANGELOG.md` in the same change, and a change to how a part works updates its spec.
- **Never rewrite shared history** or force-push `main`.

[AGENTS.md](AGENTS.md) holds the full rules for this repository, for people and coding agents alike.

## Checks

`scripts/check.sh` runs every check: gofmt, build, vet, tests with the race detector, and the linter where it is installed, in every module. `scripts/check.sh adapters/http` runs one module. A change is ready when the modules it touched pass.

## Cut a release

A version belongs to a module, never to a package: the packages of the root module (`core`, `core/ref`, `runtime/record`, `runtime/compaction`, `runtime/store`, `runtime/profile`, `runtime/host`) share the root's version, and the packages of `models` share its. The modules release in three ways.

| Modules | How they are versioned |
|---|---|
| The 5 libraries a program imports: `models`, the root, `adapters/http`, `adapters/mcp`, `harness` | One train: one commit, one version number, tagged together. A nested module's tag carries its path, such as `models/v0.4.0` |
| `apps/desktop` | A version of its own, which names the app; its tag carries its path, such as `apps/desktop/v0.1.0` |
| The test CLI, the benchmark | Not tagged, and not for `go get` |

- **A module of the train that did not change is tagged all the same.** One number then always names modules that were tested together. A consumer who paired a new root with an older tag of an adapter would compile a pairing nobody tested, since Go gives every module the highest root that any of them asks for.
- **Before 1.0, a break raises the minor number** of the whole train, and a release without one raises the patch number.
- **The app's version follows the app.** It builds from the commit it is tagged on, with every library at that commit, so no pairing of an app version and a library version exists to keep.

No release script exists yet, so the steps for the train are manual.

1. **Set every module's `require` of the train.** In the release commit, every `go.mod` that requires `models`, the root, an adapter or the harness names the new version of each. The libraries need it because a consumer ignores the `replace` that points at another module of this repository; the test CLI, the benchmark and `apps/desktop` need it because they import a library of the train, and `go build` stops with "updates to go.mod needed" while two versions differ.
2. **Wait for CI on the commit you tag.** Push `main`, and tag only once CI passes on it in every module: `scripts/check.sh` runs with your Go, and CI runs each module with the Go its `go.mod` names, the oldest it supports.
3. **Push the tag of `models` first, then the root's,** since the root requires `models` and every other library requires the root at a release.
4. **Push the tags of the 2 adapters, then the harness's,** on the same commit, since the harness requires `adapters/http`, and warm the proxy with a `.info` request for each tag, such as `curl https://proxy.golang.org/github.com/<owner>/gotato/adapters/mcp/@v/v0.4.0.info`.
5. **Check from a clean module cache.** In a new module, with `GOMODCACHE` set to a temporary directory, run `go get` for each of the 5 libraries at the new tag. Announce the release only when this passes.
6. **Expect lag.** A new nested tag can take minutes, sometimes about an hour, to appear on proxy.golang.org; a consumer can set `GOPROXY=direct` until it does.
