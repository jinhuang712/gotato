# 064. A soft ceiling compacts a Session at the start of a Run, at the model's price tier

Decided: 2026-12-03

## The problem
Some models charge a higher rate for the whole request once its prompt passes a size, five times the rate past 100K tokens for one of them. The ceiling sits near the window and guards a failure, so a long Session pays the higher rate on every request between the tier and the ceiling.

## The choice
- The runtime keeps two lines. The ceiling guards a failure and compacts before any model call. The soft ceiling guards a cost and compacts only before a Run's first call, so no work is cut short.
- The soft ceiling is the model's first price tier, a model fact that a catalog fills, unless the Agent sets its own. A model priced alike at every size has none.
- It lives in the compaction policy and the default Trigger, so every host has it and the harness sets nothing.
- With a soft ceiling, the Segments' budget is half of it, so the Segments alone never keep the Context past it.

## Not chosen
- A Trigger in the harness alone: a second place would decide when to compact, and another host would lack it.
- Compaction as soon as a Run ends: it needs a timer of its own and a cancel when a message arrives, and it spends a Recap on a Session that may never be prompted again. The price of the choice is a wait for the compaction when the next prompt arrives.
- A fixed number of tokens, or a share of the window, for every model: it follows no model's prices, and on a model priced alike it saves nothing the ceiling does not.
- Compaction mid-Run past the soft ceiling: it would cut work short for a cost, which a limit never does (decision 038).

## Consequences
A Session on a tiered model starts a Run past the tier only after a Run that grew past it, and that one Run pays the higher rate until it ends. The Segments merge sooner, at half the soft ceiling, and each merge rewrites the start of the Context once. Whether a model priced alike gets a soft ceiling is still open.
