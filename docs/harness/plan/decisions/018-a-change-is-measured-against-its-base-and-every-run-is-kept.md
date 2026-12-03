# 018. A change is measured against its base, and every run is kept

Decided: 2026-12-03

---

## The problem

The light evaluation played each task of the suites a change touched once, and read it beside the kept baseline. A baseline is taken at one commit, so a later run differs from it by every change since, and one trial marks no reading: the run showed a task that stopped passing, and no more. A task's readings also spread wide over 3 trials, from 31 to 57 requests on `ledger-in-steps`, so a run of whole suites hides what one change did. And a run's lines lived in `eval/results/`, which Git ignores: the runs played in a worktree on 2026-12-03 were lost when the worktree was removed.

---

## The choice

How a comparison is chosen and read is in [specs/eval.md](../../specs/eval.md#what-a-change-runs).

- **Against its base:** `gotato-eval changed` builds `gotato-run` from the commit the branch was forked from and from the working tree, plays each task 3 times on each side, a trial of the base and then one of the change in turn, with the newest baseline's model, and reads the two side by side.
- **The tasks it moves:** the tasks are the ones `--task` names, or else the ones the files touched choose. A task is chosen, or written, so that the reading the change moves is large beside its spread.
- **Tier 1:** the agent that made the change plays this comparison under `--max-cost` and reports it, with no approval. `Tier 2` keeps the runs beyond one change: a new baseline, a suite against a baseline, a variant tried for its own sake.
- **Every run kept:** every run in the repository records its trials, stripped as `keep` strips them, in `eval/runs/<run>.jsonl`, which is committed with the change; the raw output stays in `eval/results/`. A trial of a private task, from `--extra-tasks`, is not recorded.

The maintainer chose the tier and the record on 2026-12-03.

---

## Not chosen

- **Reading a change beside the kept baseline:** it mixes every change since the baseline's commit.
- **Approving each comparison:** a comparison of one change costs about $0.01 to $0.15 with `claude-haiku-5-5`, less than the $0.5 to $2 of `Tier 1`, and a wait at each change slows the iteration the evaluation is for.
- **Committing each line whole:** twice the size, and the arguments of the calls and the last text serve no reading.
- **Keeping the runs outside Git:** a run is lost with its worktree, and a reading is no longer beside the commit it was taken for.

---

## Consequences

- The reading of a change lands with the change, and `diff` reads it again from `eval/runs/`.
- The repository grows by about 7.7 KB a trial, about 46 KB for a comparison of one task.
- A kept baseline serves the comparisons across checkpoints.
- On 2026-12-03 a comparison of the harness with itself on `many-edits`, 3 trials a side, marked no reading, for $0.0136.
