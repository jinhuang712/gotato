# Issues of the model layer

Concrete defects, performance tasks, and test gaps against the model layer (`models`, `models/wire`, `models/catalog`, `models/provider`, `models/wiretest`). The runtime's issues are in [../../runtime/plan/ISSUES.md](../../runtime/plan/ISSUES.md).

## Summary

```text
Issues
└── ⬜ I6: Three checks of the model layer do not exist yet [P2 · test]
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
