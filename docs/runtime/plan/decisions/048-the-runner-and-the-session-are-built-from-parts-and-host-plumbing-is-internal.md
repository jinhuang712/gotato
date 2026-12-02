# 048. The Runner and the Session are built from parts with one job each, and host plumbing leaves the public API

Decided: 2026-11-02

## The problem
`service.Runner` has 37 fields across eight jobs, and `gotato.Session` 49 fields and 6 locks. The core also defines what only the service uses (nine Instance Events, five error codes, about fifteen host calls), and every exported name is contract ([010](010-gotato-is-a-light-library-with-a-versioned-contract.md)) that a library user can call by mistake.

## The choice
- **Parts**: a part does one job, with its own lock and file, and the outer type calls its parts in order. The Runner holds its Liveness row, its admitted Runs, its warm copies and one clock; the Session holds `def`, `life`, `run`, `events`, `history`, `tools`, `queue` and `host`, with 4 locks where it had 6.
- **One new seam, admission**: whether a Run may start is the service's policy, so an `Admitter` decides it from the Run, the instance's counts and the caller's `ctx`. The memory bound and the drain stay the Runner's and run first, since they guard the instance.
- **Host plumbing goes to `internal/hostlink`**: function values the core sets, which the host type-checks once. The nine Instance Events and the five codes move to `service`, with their kinds and strings unchanged.
- **An option type that holds nothing goes**: adding `opts` later breaks no caller.

## Not chosen
- Comments that section the types: nothing stops the next field landing anywhere.
- An interface per part: nobody replaces one, and each is code to maintain.
- Admission by numbers only: a limit per tenant needs the instance's counts, which a proxy in front cannot see.
- Eviction behind `Admitter`: a policy could then hold more Sessions than memory allows.
- A public package for hosts: plumbing stays contract for a second host nobody writes; if one appears, `hostlink` becomes it.
- One live Session across Runs: it changes [036](036-a-warm-copy-is-a-cache-not-a-lock.md) and [021](021-messages-reach-the-writer-and-take-effect-in-its-process.md), and needs its own decision.
- A global registry of Event types: import order would decide decoding.
- The Session across packages: its parts share one goroutine and lock order.

## Consequences
Each part is read and tested alone, and a library user sees only the Session's API. `gotato.UnmarshalEvent` reads a service Event as an `UnknownEvent`, and Gotato ships no Go client that needs more ([026](026-gotato-ships-no-machine-no-client-and-no-tool-catalog.md)).
