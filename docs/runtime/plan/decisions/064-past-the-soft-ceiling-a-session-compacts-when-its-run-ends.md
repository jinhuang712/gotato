# 064. Past the soft ceiling, the model's price tier, a Session compacts when its Run ends

Decided: 2026-12-03

## The problem
Some models charge a higher rate for the whole request once its prompt passes a size, five times the rate past 100K tokens for one of them. The ceiling sits near the window and guards a failure, so a long Session pays the higher rate on every request between the tier and the ceiling.

## The choice
- The runtime keeps two lines. The ceiling guards a failure and compacts before any model call. The soft ceiling guards a cost and never cuts a Run short.
- Past the soft ceiling, a Session compacts as soon as its Run ends: its reply is out, and nobody waits for the Session. A message that arrives meanwhile cancels that compaction and is served first, and its Run compacts before its first call instead.
- The soft ceiling is the model's first price tier, a model fact that a catalog fills, unless the Agent sets its own. A model priced alike at every size has none.
- It lives in the compaction policy, the default Trigger and the host's warm copy, so every host has it and the harness sets nothing.
- With a soft ceiling, the Segments' budget is half of it, so the Segments alone never keep the Context past it.

## Not chosen
- At the start of the next Run only: the person who sends the next message waits for the compaction, when the end of the Run before had nobody waiting.
- A Trigger in the harness alone: a second place would decide when to compact, and another host would lack it.
- A fixed number of tokens, or a share of the window, for every model: it follows no model's prices, and on a model priced alike it saves nothing the ceiling does not.
- Compaction mid-Run past the soft ceiling: it would cut work short for a cost, which a limit never does (decision 038).

## Consequences
A Session on a tiered model starts its Runs below the tier, and only a Run that grows past it pays the higher rate, until it ends. A Session nobody prompts again has still paid for its compaction, a Recap when one is on. The Segments merge sooner, at half the soft ceiling, and each merge rewrites the start of the Context once. A host that keeps no warm copy, or turns the idle compaction off, compacts at the next Run's start. Whether a model priced alike gets a soft ceiling is still open.
