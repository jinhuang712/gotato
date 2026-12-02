# 010. Gotato is a light library, tested with fake models, with a versioned contract

Decided: 2026-10-16

## The problem
Every dependency, required component and unannounced break lands in every service that embeds Gotato.

## The choice
- **Library first**: a small `main` with a fake model runs an agent in-process, and the service and the store are choices.
- **No network in tests**: fake and replay models keep tests deterministic, and CI needs no credentials.
- **Dependencies point inward**: every behavior lives in the packages first, the core uses only the standard library, and a layering test keeps each layer building only on the layers inside it.
- **Own types**: core types are Gotato's own, and provider data the core does not understand passes through untouched.
- **A named, versioned contract**: the exported identifiers, the Event types and their fields, the HTTP contract and the store contract. From the first release an addition is free, and a break is rare, has a before-and-after entry in [CHANGELOG.md](../../CHANGELOG.md) and raises the version.

## Not chosen
- A required server, daemon or database: it is the price of entry.
- Tests that depend on a live model: slow, costly and flaky.
- Behavior that only the service or only the test CLI has: it drifts between the library and the service.
- Vendor SDKs, or one module that carries every dependency: every dependency lands in every embedding service.
- One vendor SDK's types as the core's types: the core is tied to one vendor.

## Consequences
A service pulls in only what it uses, and an agent is run and tested in a few lines. The cost is that Gotato writes small things itself and keeps a mapping from its own types to each provider's.
