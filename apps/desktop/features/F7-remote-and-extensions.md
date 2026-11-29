# F7: Remote and extensions

```
F7: Remote and extensions
├── F7.1: Local and remote Sessions in one window
└── F7.2: Extensions in Go
```

This group takes Gotato Desktop beyond one machine and one codebase. Both features are long-term: they wait for the daily tool to work and for a need to call for them, and the design of each is still open.

---

## F7.1: Local and remote Sessions in one window

The window shows Sessions that run on the person's machine beside Sessions that run on a server. A remote Session is reached over Gotato's HTTP API, and the person works with it as with a local one.

- **Stance**: [Where does the harness run?](../PHILOSOPHY.md#where-does-the-harness-run)
- **Design**:
  - [1. Gotato through its public API only](../DESIGNS.md#1-gotato-through-its-public-api-only)
  - [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)

**Stories** (1):

- The person follows a long task that runs on a server, to keep working when the laptop is closed.

---

## F7.2: Extensions in Go

A developer adds to Gotato Desktop with Go code. What an extension can add and how it is loaded are not decided yet.

- **Stance**: [How does a service grow?](../PHILOSOPHY.md#how-does-a-service-grow)

**Stories** (1):

- A developer writes an extension for their own workflow, to add what Gotato Desktop does not ship.
