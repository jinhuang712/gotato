# Issues of the model layer

Concrete defects, performance tasks, and test gaps against the model layer (`models`, `models/wire`, `models/catalog`, `models/provider`, `models/wiretest`). The runtime's issues are in [../../runtime/plan/ISSUES.md](../../runtime/plan/ISSUES.md).

## Summary

```text
Issues
└── Tests
    └── I1: The Gemini wire has not run against a real model (⬜ open)
```

---

## I1: The Gemini wire has not run against a real model

- status: ⬜ open
- type: test
- why: `wire.Gemini` (`google-gemini`) was implemented against Google's REST documentation and verified against `models/wiretest`. A live smoke check with `GEMINI_API_KEY` confirmed request routing (`:streamGenerateContent?alt=sse`), `x-goog-api-key` authentication, and HTTP 402 JSON error parsing, while full streaming generation, `thinkingConfig`, and `thoughtSignature` replay wait for funded AI Studio credits.
- found: when native Gemini wire support was added, 2026-12-11
- touches:
  - [F7: Model](../FEATURES.md#f7-model)
- next: once AI Studio prepayment credits are available, run a smoke prompt and a tool-calling turn with reasoning against `google/gemini-2.5-flash-lite` and a Gemini 3+ model, and update the "Not yet run against a real provider" line in `FEATURES.md`.
