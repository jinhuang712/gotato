# 013. The harness is a module of its own

Decided: 2026-12-01

---

## The problem

[004](004-one-go-module-until-someone-outside-imports-the-harness.md) kept the harness, the window and both commands in one Go module, and said the harness would become a module "when code outside `apps/desktop` wants to import it". A hosted Session for a person is that code: it runs the harness with no window. Inside one module, a program that imported the harness got the UI toolkit in its module graph, and a path did not say that the harness is a unit of the repository and not a part of the app.

---

## The choice

The harness is the Go module `github.com/jinhuang712/gotato/harness`, at `harness/` in the repository root. It holds the package `harness` and its packages (`accounts`, `daemon`, `local`, `protocol`, `registry`, `sandbox`), the contract of the Daemon's routes (`harness/contract`), the Go client of them (`harness/client`) and the headless command (`harness/cmd/gotato-run`). `apps/desktop` keeps the window, the timeline and `cmd/gotato-desktop`, and requires the harness.

Each module holds the test of its own boundary. `harness/boundary_test.go` keeps the module free of the window, of the UI toolkit and of `apps/desktop`, and holds the rules of [011](011-one-door-into-the-daemon-and-one-into-the-runtime.md) and [012](012-the-providers-are-a-module-and-a-persons-choices-are-the-harnesss.md). `apps/desktop/boundary_test.go` keeps the window and the timeline on the harness's client and contract alone.

---

## Not chosen

- **One module, as in [004](004-one-go-module-until-someone-outside-imports-the-harness.md)**: its own condition for the split is met.
- **The contract and the client left in `apps/desktop`**: a Client that is not the desktop app needs both, and would have to import the app to get them.
- **The timeline in the harness too**: it is the fold a Client shows, and nothing on the Daemon's side uses it. It can move when a second Client wants it. It moved on 2026-12-08, to `harness/timeline`, before there was one: the maintainer wants the harness to say what an Agent does, and a Client only to show it.

---

## Consequences

- The harness rides the libraries' release train; the app keeps a version of its own.
- `scripts/desktop-measure.sh` times the tests of `apps/desktop` alone, so its test times are not comparable with those taken before the split.
- The harness's tests no longer run with the UI toolkit in the build.
