# 004. One Go module until someone outside imports the harness

Decided: 2026-11-29

---

## The problem

An earlier plan gave the harness a Go module of its own beside a desktop app module so that the headless harness would never pull UI toolkit dependencies into its graph. Inside `apps/desktop`, that adds another version to keep in step while every caller of the harness lives in the same directory, and the harness still has to stay free of the UI toolkit.

---

## The choice

`apps/desktop` is one Go module (`github.com/jinhuang712/gotato/apps/desktop`). The harness, the window and the two commands (`gotato-desktop` and `gotato-run`) are packages in it, and `boundary_test.go` keeps the harness and `gotato-run` from importing the window or the UI toolkit (and keeps all of `apps/desktop` from importing `gotato/internal/`). The harness becomes a module of its own when code outside `apps/desktop` wants to import it.

---

## Not chosen

- **A module for the harness from the start**: Every importer of the harness lives in `apps/desktop`, so a second module adds a release step that serves nobody.
- **A module for each command**: `cmd/gotato-run`'s binary already leaves the UI toolkit out, because it imports no package that uses it.

---

## Consequences

- All of `apps/desktop` needs the Go version the UI toolkit needs.
- A program outside `apps/desktop` that imports the harness would get the UI toolkit in its module graph, which is the signal to split.
- Its `go.mod` moves when the root Gotato module releases, while using `replace github.com/jinhuang712/gotato => ../..` in the monorepo.
