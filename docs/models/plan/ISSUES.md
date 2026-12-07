# Issues of the model layer

Concrete defects, performance tasks, and test gaps against the model layer (`models`, `models/wire`, `models/catalog`, `models/provider`, `models/wiretest`). The runtime's issues are in [../../runtime/plan/ISSUES.md](../../runtime/plan/ISSUES.md).

## Summary

```text
Issues
├── ⬜ I6: Three checks of the model layer do not exist yet [P2 · test]
└── ⬜ I7: A notice goes as user text to a model that takes a system message in mid-conversation [P2 · task]
```

## I6: Three checks of the model layer do not exist yet

- status: ⬜ open
- priority: P2
- type: test
- created: 2026-12-01
- description: The model layer became a module of its own on 2026-12-01. A test holds that it depends on nothing else of Gotato ([R3: The model layer depends on nothing else of Gotato](../../runtime/plan/GOALS.md#r3-the-model-layer-depends-on-nothing-else-of-gotato)), and three other checks do not exist. No wire API has been written outside the package `wire` with its exported names alone. No benchmark measures a call of the layer apart from a Session. The program that takes the layer alone was built by hand, 9.5 MB not stripped on darwin/arm64, with no script that builds it again.
- found: while the wants of the model layer were written down.
- next: add a test module that requires `models` alone and writes a wire API there; add the benchmark to the module `models`; put the build of the model-call program in a script under `scripts/`.
- related: [F7.8: Replace a layer](../FEATURES.md#f78-replace-a-layer)

## I7: A notice goes as user text to a model that takes a system message in mid-conversation

- status: ⬜ open
- priority: P2
- type: task
- created: 2026-12-07
- description: Each of the three wire APIs sends a notice ([F4.4: Notices](../../runtime/FEATURES.md#f44-notices)) as tagged text in a user turn: a request captured on its way to Anthropic on 2026-12-07 held the notice as a text block of the user message, after the user's own text. Anthropic takes a system message in the middle of a conversation on 9 models that `models/wiretest` lists, Claude Sonnet 5 not among them, and text in a user turn cannot imitate one. Chat Completions has no such message. Not known: whether the `developer` role of the Responses API can carry a notice. The Record and the Context keep a notice as a Message of its own role, so only what a wire sends changes, and a Session that moves to another model needs no change to its history.
- found: while a captured request was read for [CP14: Events and notices](../../harness/plan/ROADMAP.md#cp14-events-and-notices); the maintainer chose on 2026-12-07 to use the message where a model takes it, as the work of the part that composes the request and not of the Record.
- next: state as a fact of a model whether it takes a system message in mid-conversation; send a notice as one where it does, and as tagged text elsewhere; check the provider's rules of placement against a real model, with a notice after a Tool Result; read whether the `developer` role of the Responses API fits; measure the prompt cache beside the text form.
- related: [F7.1: Three wire APIs](../FEATURES.md#f71-three-wire-apis), [F7.2: State a model's facts](../FEATURES.md#f72-state-a-models-facts)
