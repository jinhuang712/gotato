# 025. A caller's identity, credential and quota belong to the service around Gotato

Decided: 2026-10-16

## The problem
Every service already authenticates its callers, decides who may touch which Session, and owns its quotas, each in its own way. Gotato could build none of it better than the service that has it.

## The choice
- **No authentication**: Gotato passes the request's `context.Context` to every store and extension call, so the application's own code sees the caller where it enforces its rule.
- **A refusal is `not_found`**: a store wrapper returns it for a Session the caller does not own, which does not reveal that the Session exists.
- **No stored credential**: a caller's credential travels in the `ctx`, and a tool reads it there when it calls out, while the model call runs with the service's own key.
- **No global scheduling or quotas**: Gotato bounds its own concurrent Runs and keeps one Run per Session.

## Not chosen
- Built-in authentication, OAuth or a tenant model: each service already has its own.
- A credential store, or a token kept in an Agent or a Session: a secret in the Record.
- Scheduling resources or provider quotas across services: system policy, which the application owns.

## Consequences
A service enforces access with the code it already has. Gotato offers no "who may" answer of its own, and work it starts itself, such as an idle compaction, has no caller ([FEATURES.md → Not planned](../../FEATURES.md#not-planned)).
