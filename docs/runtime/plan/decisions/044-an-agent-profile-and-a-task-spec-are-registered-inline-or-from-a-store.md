# 044. An Agent profile and a task spec are registered inline or from a store

Decided: 2026-11-02

## The problem
`service.Agent` mixes what an Agent can do, how its Sessions are hosted and Go values in one struct, and the Runner fixes its Agents in `service.New`, so a definition kept in a database has no way in. A job that runs again and again has no place for its own background and narrower bounds.

## The choice
An optional package, `profile` ([050](050-each-package-is-one-layer-named-for-its-job.md)), holds two definitions, and the core runs without either.

- An **AgentProfile** is a kind of Agent: name, instruction, model, tools and ToolSets, Effect cap, Sampling, compaction parts and limits, and a Run timeout. How the host keeps its Sessions is the host's setting.
- A **TaskSpec** is a job that runs again: a name, its AgentProfile, a Background, and bounds that only narrow. A run of one opens a new Session and keeps the TaskSpec in the Record, so every instance reads the same Session after the spec changes.
- **Each definition is registered inline, as a value, or from a store, by name.** A stored definition is data only, resolved through a Catalog the service fills with its Go tools and models, so it selects what the code offers and never adds to it.
- **A Session looks up its AgentProfile by name each time it is built**, so a replaced profile reaches new and rebuilt Sessions, never a Run in flight.

## Not chosen
- AgentProfile and TaskSpec in the core: the core must run on options alone.
- Keep the name `Agent`: most libraries mean the running thing.
- One registration call that looks in code, then in a store: two explicit ways say where each name comes from, with no order to get wrong.
- A store that answers for every name not registered: a new row would become a usable Agent unseen.
- Gotato loading from a database: the query, its cache and the connection are the service's ([003](003-gotato-owns-the-shapes-and-adapters-own-storage.md), [024](024-gotato-builds-no-infrastructure.md)).
- A TaskSpec that widens: whoever writes a row could pass the cap ([015](015-only-the-agent-sets-the-effect-cap.md)).
- A Background per Run: it changes the start of every request ([006](006-the-request-is-laid-out-for-the-cache-and-a-change-is-appended.md)).
- Where a TaskSpec's result goes, and when it runs: the service's scheduler and outbox.

## Consequences
Definitions live in code, in a database, or both, and the host asks one registry. A row in a store becomes usable once its name is registered, limited to the Catalog, which the service has to fill.
