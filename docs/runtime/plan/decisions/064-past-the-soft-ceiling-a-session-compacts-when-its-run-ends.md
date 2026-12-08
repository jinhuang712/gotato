# 064. Past the soft ceiling, a Session compacts when its Run ends

Decided: 2026-12-03; the 400K of a model priced alike on 2026-12-08; the Recap a message's Run goes on with on 2026-12-09

## The problem
Some models charge a higher rate for the whole request once its prompt passes a size, five times the rate past 100K tokens for one of them. The ceiling sits near the window and guards a failure, so a long Session pays the higher rate on every request between the tier and the ceiling. On a model priced alike at every size, each request of a Session near a window of 1M tokens still pays for all of it.

## The choice
- The runtime keeps two lines. The ceiling guards a failure and compacts before any model call. The soft ceiling guards a cost and never cuts a Run short.
- Past the soft ceiling, a Session compacts as soon as its Run ends: its reply is out, and nobody waits for the Session. A message that arrives meanwhile cancels that compaction and is served first. Its Run compacts before its first call instead, and goes on with the Recap the model was writing, so the person waits only for the rest of it and it is paid for once.
- The soft ceiling is the Agent's own, else the model's first price tier, a model fact that a catalog fills, else 400K tokens where the ceiling is higher.
- A value worked out from a person's own work, the one that best balances what that work costs and how often it is compacted, is suggested to the person once it is known to within 25%, and counts only when they take it. Its confidence decides whether it is suggested, and is no term of what gives it.
- It lives in the compaction policy, the default Trigger and the host's warm copy, so every host has it and the harness sets nothing.
- The Segments' budget is a share of the lower of the two lines, so the Segments alone never keep the Context past it.

## Not chosen
- At the start of the next Run only: the person who sends the next message waits for the compaction, when the end of the Run before had nobody waiting.
- A message that waits until the compaction is done: its Run would not be started meanwhile, so the window would show nothing of it, and a notice or a title written before the Run would cancel the compaction all the same.
- A Trigger in the harness alone: a second place would decide when to compact, and another host would lack it.
- The same number of tokens, or share of the window, for every model: it follows no model's prices.
- The size at which a Session costs least as the default: it moves from about 140K to 350K tokens with how much the model reads again after a compaction, which differs from one person's work to another's, and a limit set too low costs far more than one set too high.
- The size at which a person's work costs least as the suggestion: the cost is flat around it and the compactions are not, so it buys the last part of the saving with about half of the added compactions.
- Cost plus the time of a compaction at a price an hour, or cost times time: the first asks the person for a number, and the second hides one.
- Compaction mid-Run past the soft ceiling: it would cut work short for a cost, which a limit never does (decision 038).

## Consequences
A Session on a tiered model starts its Runs below the tier, and only a Run that grows past it pays the higher rate, until it ends. A Session nobody prompts again has still paid for its compaction, a Recap when one is on. The Segments merge sooner than under the ceiling alone, and each merge rewrites the start of the Context once. A host that keeps no warm copy, or turns the idle compaction off, compacts at the next Run's start.
