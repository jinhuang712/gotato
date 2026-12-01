# 011. One door into the Daemon, and one into the runtime

Decided: 2026-12-01

---

## The problem

The Daemon served two HTTP APIs on its socket: its own 16 routes, and all 18 of the runtime's, mounted whole. Creating a Session, starting a Run and sending a message existed in both, and the runtime's copy skipped what the Daemon does around each: choosing the model, checking the key, the title, settling what a stopped Daemon left. On its other side the harness went around `host.Runner` and opened the store itself in three files, because the Runner lacked a call for what it needed. Neither side had one door, so neither could be moved: a Session served from another machine would expose the bypass, and a second harness could not do what ours did.

---

## The choice

- **A Client reaches the Daemon through the Daemon's routes.** The handler serves the 6 routes of the runtime that a Client calls (the health check, and the stream, the context, compact, abort and delete of one Session), named once in `contract`, and answers every other path of the runtime with 404.
- **The harness reaches the runtime through `host.Runner`.** A test lists the files of `apps/desktop` that may import the runtime's `store`, each with its reason, and a new importer fails it. What the Runner lacks becomes a public call of the runtime, and the file leaves the list.
- **Four more edges are written into the same test**, each of which held already: `contract` imports nothing of the repository; `timeline` and `client` import no window and no harness; the window imports no harness.

---

## Not chosen

- **The runtime's routes behind routes of the Daemon's own, one for one.** Six wrappers that change nothing; the list in `contract` says as much, and a wrapper can be written the day a route needs one.
- **A rule on calls of `store`, not on its import.** A file that only names a type the Runner's own API takes would pass, and the test would have to read expressions; the reason beside each file says the same.
- **Leaving the detours until the runtime is ready.** Without the list a fourth appears unseen.

---

## Consequences

- A Client that is not the window is held to the same routes, which is what a Session on a server needs.
- The list began with 4 files and holds 3: the one that builds the stores, one that names a type of the Runner's API, and `recover.go`, which writes the result of a call a stopped Daemon left open. Whether that result belongs in the store or is worked out at each load, as the runtime does, is open in [TODO.md](../TODO.md#p2discussion-where-the-result-of-an-interrupted-call-lives).
- The runtime gained `Runner.SetMetadata`, which writes a Session's metadata outside a Run.
