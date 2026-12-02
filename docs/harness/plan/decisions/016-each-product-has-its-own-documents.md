# 016. Each product has its own documents

Decided: 2026-12-02

---

## The problem

The documents of the harness and of the desktop app were one set under `apps/desktop`. An issue of the shell tool was filed among the issues of the window, and a person who works on the harness, which runs with no window and is meant to run in the cloud as well, read past the window's features, goals and checkpoints to find its own.

---

## The choice

The harness has its documents under `docs/harness/`, beside the runtime's under `docs/runtime/`, and `apps/desktop` keeps the window's. A section went whole to the product it describes: what the Daemon, the tools and the configuration do is the harness's, and what a person sees or does in the window is the app's. A product holds only the documents it has something to say in.

Nothing was renumbered. A feature, a checkpoint, a goal, an issue and a decision keep their IDs, so the two sets share one series of each and an ID names one thing.

---

## Not chosen

- **One set under `apps/desktop`**: the harness is a product of its own, used without the app.
- **Only the lists of features and issues split**: the stances, the guidelines and the goals of the harness would stay filed under the app.
- **New numbers for each set**: every reference in both sets would change at once. It can be a step of its own.

---

## Consequences

- A document of one set links into the other, where a feature of the window rests on a guideline of the harness.
- `PROPOSAL.md` is the harness's, whole: it is one pitch for the harness and its desktop client, and the app has no proposal of its own.
- The model layer has its documents under `docs/models/`: what it does alone is told there, and what a Session does with its model stays the runtime's.
