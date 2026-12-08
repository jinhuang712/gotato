# 008. A Client derives a Session's state from its stream

Decided: 2026-11-30

---

## The problem

The window shows more than messages: the Agent's `Title`, `Status` and `Progress`, the files a Session read and changed, its background tasks, its `Activity`, and how full its Context is. Decision [006](006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md) expected these to travel as application events on the Session's stream, which waits for a primitive Gotato Runtime does not have. A tool cannot reach its Session's Record either, so it cannot write metadata while a Run goes.

Three more things were open: what the window reads a Session through, where the Go client of the HTTP contract lives, and what keeps a Run alive when the request that started it ends.

---

## The choice

- **The stream already holds the facts.** A tool call and its result are stored Events. The tools write what code observed into the result's `Metadata` (the path, the lines added and removed, the exit code, the background task), and `update_session` carries the Agent's semantic state as its arguments. A Client folds the stream into the state it shows, with one pure package, `timeline`, that the window and the Daemon share. Nothing is stored twice, a reattached Client rebuilds the same state from the same Events, and no model token is spent on a fact.
- **One name for each fact.** Package `contract` holds the tools' IDs and arguments, the keys of a result's `Metadata`, the shape of the semantic state, and the keys of a Session's metadata. The harness, the headless command and the window read the same names.
- **One data path for the window.** The window reads a Session only through the HTTP and server-sent-event contract. A test starts the same server in its own process on a temporary socket, so no second, in-process path exists.
- **The client lives in `apps/desktop/client`.** It moves to `adapter/http` when a second program needs it.
- **The Daemon starts Runs of its own.** In the runtime's HTTP contract a Run lives as long as the request that started it. The Daemon therefore serves the runtime's contract for reading, streaming, queueing and stopping, and adds routes of its own that start a Run on the Daemon's side and answer at once. The Client watches the Run on the Session's stream.
- **One Daemon in the first release.** A Client detaches and reattaches. The upgrade with two Daemons beside each other follows as a later step.

---

## Not chosen

- **Waiting for application events in the runtime:** It holds every view of the window behind a runtime change, and the facts are in the stream already.
- **A ledger the harness keeps beside the Record:** A second store can disagree with the first after a crash.
- **An in-process path for the window, replaced later by HTTP:** The window's data path would be written twice, and the contract would be first exercised late.

---

## Consequences

- A Session whose stream a Client has not read shows only what its metadata holds. The Daemon writes the title there when a Run starts.
- The stream names a queued message by its ID and holds no text of it, so a Client shows the text of the messages it sent itself. Since 2026-12-08 a Client takes one back by that ID, whoever sent it, and is answered with the text.
- The Daemon's own routes are a contract of `apps/desktop`, apart from the runtime's.
