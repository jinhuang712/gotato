# 045. The gateway is four layers a team can replace, over one core description of the model

Decided: 2026-11-02

## The problem
`gateway.Client` is closed ([DESIGNS → 10](../../DESIGNS.md#10-each-layer-does-one-job-and-each-default-can-be-replaced)): the wire API is an enum checked in nine places, so a new wire API means editing Gotato, and auth is a static key. Provider rules come from tables of hosts and model names, one model is described twice, and the core finds the window through probes a wrapper can hide.

## The choice
- **One model, one core type**: `gotato.ModelConfig{Name, Facts, Sampling}`, which `Model.Config()` returns. `ModelFacts` is what the model is (its window, its cache retention, how it takes reasoning back), stated by the team and never guessed from a name; the window is a number or "unknown", written out. `Sampling` holds defaults that `WithSampling` overrides field by field.
- **Four gateway layers**, each with a shipped default, joined by `gateway.New(wire, conn, model, opts...)`: the wire API encodes a call and decodes its stream; the `Connection` holds the endpoint, the key and the `http.Client`, whose `RoundTripper` carries any other auth ([025](025-callers-credentials-and-quotas-belong-to-the-service.md)); `Retry` is a value; a `Classifier` says what a failure means.
- **A wire never sends, retries or classifies**, so the restart guard against repeated output holds for any wire.

## Not chosen
- More enum cases: every new wire API waits for a release.
- Export the sender, the restarter and the SSE reader: a larger surface, and every wire repeats the assembly.
- A credential interface: a `RoundTripper` does it, signing too.
- `Provider` names as a registry, presets per provider, or a table of models: a table by name goes stale, and a stale window puts the ceiling in the wrong place.
- A model pool that picks a model and falls back to another: that is routing, which stays with the infrastructure ([024](024-gotato-builds-no-infrastructure.md)).
- Keep the capability probes: a wrapper that forgets `Unwrap` hides the window, and the ceiling with it.
- A retry interface: a value covers every case so far.
- The flat `Config` as a shim: two ways to build a Client.
- `LoadYAML` in the library: a file format and a YAML dependency in every service.

## Consequences
A new wire API is one type outside Gotato that reuses the other layers, and any auth is an `http.Client`. A team that omits a fact sends more reasoning or gets the default retention, and the provider accepts both. An outside wire keeps [DESIGNS → 2](../../DESIGNS.md#2-a-request-only-grows-at-its-end) on its own. This replaces the part of [001](001-one-implementation-per-wire-api.md) that said a configuration "may also name the provider".
