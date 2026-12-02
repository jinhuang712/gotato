# 047. A value a layer owns is set only through that layer, and any other way is refused

Decided: 2026-11-02

## The problem
[Principle 10](../../DESIGNS.md#10-each-layer-does-one-job-and-each-default-can-be-replaced) says nothing plugged in bypasses a layer that owns a guarantee, yet four paths do, silently. A caller's metadata key under `gotato.` replaces the instruction or switches the Agent; `Agent.Options` run after the Runner's own; a Transcript's capabilities are found by type assertion, so a wrapper that forgets one loses durability; and `CreateSession` returns a detached Record whose `Set` is stored nowhere.

## The choice
Each value has one owner and one typed way in, and any other way fails with `invalid_argument` before anything is written.

- **The definition** owns instruction, model, tools, cap, Sampling and run policy: `Agent.Options` goes, its uses become typed fields, and the Runner builds every `SessionOption`.
- **The Runner** owns every key under `gotato.`: a caller's key there fails with `ErrReservedKey`, the Agent changes only by `RunRequest.Agent`, a tool switch only by `SetToolActive`, and the cache key only by `Fork`.
- **`gotato.Session`** refuses a single-valued option given twice, and a Transcript declares its `Capabilities()`, so `NewSession` refuses a durable one that lacks a part.
- **Values, not handles**: `CreateSession` and `Fork` return a `RecordInfo`, `Record` a `Document`, and `Runner.Store()` goes.

## Not chosen
- Dropping reserved keys, or filtering only in the HTTP API: a silent drop is the same bug, and in-process callers keep the path.
- `Agent.Options` applied first: the Runner wins, and the option is lost silently.
- A per-Session instruction or ceiling setting: the definition is no longer read in one place, and a TaskSpec covers it.
- Assertion plus a wrapper conformance check: it catches only where someone runs it.
- A read-only Record interface: a second type over `RecordInfo` and `Document`.
- An `Authorizer` on every Runner method: a second place to decide who may ([025](025-callers-credentials-and-quotas-belong-to-the-service.md)).

## Consequences
Each value has one place to set it, and a wrapper that loses durability fails at `NewSession`, not weeks later. A Session has no instruction or ceiling of its own: another one is another AgentProfile, and one job's text is the Background of a TaskSpec ([044](044-an-agent-profile-and-a-task-spec-are-registered-inline-or-from-a-store.md)).
