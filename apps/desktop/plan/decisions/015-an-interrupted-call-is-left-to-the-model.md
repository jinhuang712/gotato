# 015. An interrupted call is left to the model, and the harness writes no result for it

Decided: 2026-12-02

---

## The problem

A Daemon that stops in the middle of a tool call leaves that call with no result. Two mechanisms answered it: the runtime works out a result at every load and writes nothing, and the harness wrote a result of its own wording into the store, around `host.Runner`.

---

## The choice

An interrupted call is interrupted. The harness resumes nothing and writes nothing for it: the runtime's answer at the next load tells the model that the call stopped and that its effect is unknown, and the model decides what to do.

---

## Not chosen

- **A result the harness stores.** The Record would say what happened and an export would show it, but it is a second mechanism for one fact, and the last detour around the Runner.
- **A replay of the call by the harness.** Whether the call took effect is unknown, and judging that belongs to the model.

---

## Consequences

One mechanism answers an interrupted call, and its wording is the runtime's. The stored Record keeps the call with no result, and a Client tells it from a failed call by the cause its Run ended with. The harness still takes a Session over once, so that a Run a stopped Daemon left is stored as ended; that detour stays until the Runner has a call for it.
