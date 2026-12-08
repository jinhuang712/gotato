# 064. Past the soft ceiling, a Session compacts when its Run ends

Decided: 2026-12-03; the 400K of a model priced alike on 2026-12-08

## The problem
Some models charge a higher rate for the whole request once its prompt passes a size, five times the rate past 100K tokens for one of them. The ceiling sits near the window and guards a failure, so a long Session pays the higher rate on every request between the tier and the ceiling. On a model priced alike at every size, each request of a Session near a window of 1M tokens still pays for all of it.

## The choice
- The runtime keeps two lines. The ceiling guards a failure and compacts before any model call. The soft ceiling guards a cost and never cuts a Run short.
- Past the soft ceiling, a Session compacts as soon as its Run ends: its reply is out, and nobody waits for the Session. A message that arrives meanwhile cancels that compaction and is served first, and its Run compacts before its first call instead.
- The soft ceiling is the Agent's own, else the model's first price tier, a model fact that a catalog fills, else 400K tokens where the ceiling is higher.
- A value worked out from the cost and the use of Sessions takes the place of the 400K only when its confidence is high enough. The confidence decides whether the value is used, and is no term of the formula that gives it.
- It lives in the compaction policy, the default Trigger and the host's warm copy, so every host has it and the harness sets nothing.
- With a soft ceiling, the Segments' budget is half of it, so the Segments alone never keep the Context past it.

## Not chosen
- At the start of the next Run only: the person who sends the next message waits for the compaction, when the end of the Run before had nobody waiting.
- A Trigger in the harness alone: a second place would decide when to compact, and another host would lack it.
- The same number of tokens, or share of the window, for every model: it follows no model's prices.
- The size at which a Session costs least, for a model priced alike: cost alone gave about 150K tokens, and a long task would compact, and read its files again, too often.
- Compaction mid-Run past the soft ceiling: it would cut work short for a cost, which a limit never does (decision 038).

## Consequences
A Session on a tiered model starts its Runs below the tier, and only a Run that grows past it pays the higher rate, until it ends. A Session nobody prompts again has still paid for its compaction, a Recap when one is on. The Segments merge sooner, at half the soft ceiling, and each merge rewrites the start of the Context once. A host that keeps no warm copy, or turns the idle compaction off, compacts at the next Run's start. No worked-out value is used yet: Gotato has no measure of how much a Context grows back after a compaction, and the measure of another agent tool's work on this repository varied too much, from 4.7K to 29.3K tokens at 95%.
