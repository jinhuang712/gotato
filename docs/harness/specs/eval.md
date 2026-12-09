# The evaluation pipeline

`/eval/` is a Go module of its own that runs a small set of tasks through an agent with a real model and says what happened, in numbers that can be compared from one change to the next ([007: Tiered evaluation pipeline at the repository root](../plan/decisions/007-tiered-evaluation-pipeline-at-repo-root.md)). It gives clues for the next iteration of the harness, and it is not a public benchmark. What it measures is the catalog of [GOALS.md](../plan/GOALS.md#complete-40-metric-catalog).

## At a glance

```text
task ──► adapter ──► trace ──► check ──► metrics ──► result line ──► report
(folder)  (one per    (one form  (a script  (pure        (JSON, one       (what a person
          agent)      for every  and named  functions)   per trial)       reads)
                      agent)     counts)
```

- A task is a folder, and a trial is one agent on one task once, in a new copy of the folder.
- Every agent's output becomes one form, the trace, so a metric is written once.
- A metric is a pure function of the trace and the check, and calls no model.
- The Context and the cache are read as curves over the requests of a trial, and a number is taken from a curve.
- A reading of a change is compared with its base, and one across checkpoints with a kept baseline, never with an absolute number.
- A run is as large as the change that asks for it, and every run is kept beside the change it measured.

Built on 2026-12-03: the task with one prompt or several, the adapter of the harness, the trace, the check, the counts, the metrics of one trial, the curves with their page, the curves by part, the reading of several trials, variants, a change played against its base, the record of every run, and the commands `run`, `report`, `diff`, `keep`, `list` and `changed`. A section below says so where its part is not built.

## Task

A task is a folder under `eval/tasks/`, and `--extra-tasks` adds a folder of private tasks in the same form. The table shows its three parts.

| Part | Holds |
|---|---|
| `task.json` | the id, the purpose in one line, the suites, the time limit, the prompts in order, the counts to take, and a soft ceiling where the task reads what a compaction keeps |
| `files/` | the workspace the Agent starts in |
| `check.sh` | run in the workspace after the trial, with the Agent's last text in the file `EVAL_FINAL` names, where exit 0 is a pass; a check that counts its answers ends its output with the line `score: <right>/<of>`; the Agent never sees it |

A count is a name and a matcher over the calls of the trace: a tool, a pattern over its arguments, a status. A question about how the model behaves, such as how often an `edit` is refused, is then a few lines of a task and no code. A task with several prompts sends them to one conversation in order, each after the Run before it has ended as completed. A task with a soft ceiling, `soft_ceiling_tokens`, has its conversation compact past that size, so a talk of an hour's cost compacts and merges in a few minutes.

## Adapter and trace

An adapter runs one agent as a command in the trial's folder and turns its output into a trace. The adapter of the harness runs `gotato-run --temporary --json`, gives it the prompts in a file with `--prompts`, and reads the Events it prints. A `gotato-run` built from a base older than its flags, which `changed` may compare, is given the prompts through the variable `GOTATO_PROMPTS` instead: the adapter tells the two apart by running the command once with no prompt, which the newer one refuses with exit code 2. A trial of a task with a soft ceiling runs in a home of its own, removed after it: the person's models file with that size stated for the trial's model, and a link to their keys. A sign-in is left out, since the harness renews its tokens by writing the file again, so such a task runs on a provider with a key. The tree shows what a trace holds.

```text
trace
├── requests   each: its prompt, input, output, cache-read and cache-write tokens, bytes of the Tool Results since the last, time to the first token, duration, its parts
├── calls      each: tool, arguments, status, whether it ran, bytes of the result, duration
├── marks      a compaction, with the Segments it merged and the request that wrote its Recap, or a Tool Result over one page, and the request it came before
├── final      the last text, and how the Run ended
├── process    wall seconds, peak resident memory
└── env        date, machine, the commit the agent was built from, variant, agent, model, effort, the rates used
```

A request's parts are what the agent estimates of each part before it sends it, each with its group: fixed, mergeable by a merge of Segments, or closable by a compaction ([F4.7: The Context by part](../../runtime/FEATURES.md#f47-the-context-by-part)). A value an agent does not report is absent, and a metric that needs it is not reported for that agent; it is never 0.

## Metrics

The table groups the 40 metrics by what each needs, which is also the order they are built in.

| Needs | Metrics | Built |
|---|---|---|
| One trial of any agent | `D1.T1` · `D1.T5` · `D2.L1` · `D2.L3` · `D3.C1` · `D3.C2` · `D3.C3` · `D4.B1` | yes |
| A curve over the requests of one trial | `D3.C4` · `D3.C6` | yes |
| Several trials or a variant | `D1.T2` · `D1.T8` | yes |
| A reading or a task that is not there yet | `D1.T4` · `D1.T6` · `D2.L2` · `D3.C5` · `D3.C8` | no |
| A judge, a model that scores with a fixed prompt | `D1.T3` · `D3.C7` · `D4.B2` · `D4.B3` | no |
| Other agents and models | `D1.T7` · `D5.S3` | no |
| Sub-agents | `D2.L4` · `D4.B4` · `D4.B5` · `D4.B6` | no |
| The Tier 0 tests and the measuring scripts, outside `/eval/` | `D2.L5` · `D5.S1` · `D5.S2` · `D5.S4` · `D5.S5` · `D5.S6` · `D5.S7` · `D5.S8` · `D6.R1` · `D6.R2` · `D6.R3` · `D6.R4` · `D6.R5` | |

A false completion (`D1.T5`) is a Run that ended as completed while the check fails. A wasted call (`D2.L3`) is one refused before it ran. A reread, part of `D3.C6`, is a `read` of the same lines of a file as an earlier one that ended as ok, with no `write` or `edit` of the file between. Of `D3.C7`, three readings need no judge: the compactions that closed a Segment, those that merged the oldest, and the cost of the requests that wrote their Recaps. What a compaction keeps is read by the check of a task that asks for it after one, and how often the Agent reads the Record back by a count of that task. A score is the share of its answers a check says are right, so two trials that both failed are told apart.

## Curves

A trace holds one entry per request, and a curve is one field of it against the number of the request, with a mark where a compaction or a Tool Result over one page came. The table shows the five readings and the number each gives; all but growth by source are drawn.

| Curve | Per request | The number taken |
|---|---|---|
| Context | prompt tokens | tokens added per request |
| Cache | the share of the prompt read from the cache | breaks: a request that read less from the cache than the request before it held there, with no compaction between (`D3.C4`) |
| Growth by source | tokens added where Tool Results entered, less the reply before | the share of the growth that is Tool Results, an estimate (`D3.C6`) |
| Spend | dollars so far | the cost |
| By part | the prompt tokens of the fixed, the mergeable and the closable parts, each group's share of the parts times the provider's count of the request | the largest closable part of the last request, by kind and Tool, with its share |

`report --html` draws the curves of a run into one page, a line per trial, with a tick where a new prompt starts and the curves by part for an agent that tells its parts, and `diff --html` draws two runs on the same axes, a color per run. A curve needs length, so it is read on tasks of several prompts, which are in the suite `context`.

## Cost and the cap

The rates are those of the model catalog, and a result line records the rates it used, so it stays readable after a price changes. A trial's cost holds the requests that wrote the Recaps of its compactions. `run` requires `--max-cost`: it adds the cost of each trial and starts no trial once the sum reaches the cap. A model with no rates in the catalog does not run. A model of a ChatGPT plan takes the rates of the OpenAI model of its name, so its cost reads as the API would charge it, though the plan pays.

## Variants, baselines and noise

A real model answers differently each time, so a task is read over several trials: `report` gives each reading as the median of the trials, with the least and the greatest beside it where they differ, and the passes as a count of the trials.

A variant is a name a run is given with `--variant`. What differs is read from the trials: the commit `gotato-run` was built from, which the binary itself carries, the model and the effort. A variant of the code is a `gotato-run` built from another branch and named with `--gotato-run`. A variable is no part of a variant yet, since none changes what the harness does.

`diff` reads two runs side by side, a row per reading. The list shows its three rules.

- It marks a reading only where the two spreads share no value and each side has 2 trials or more.
- It fails only when a task that passed a trial on the first side passes none on the second.
- It says which of the variant, the commit, the model and the effort differ between the two.

Every run in the repository records its trials, stripped as `keep` strips them below, in `eval/runs/`, a file per run, which is committed with the change it measured; the raw output stays in `eval/results/`, which Git ignores. A trial of a task of `--extra-tasks` is not recorded, since such a task stays outside Git.

A baseline is a run the maintainer chose to keep. `keep` writes its lines to `eval/baselines/`, without the arguments of the calls and the last text, which are half of a line and which no reading needs; `report` and `diff` read such a file as they read a run. The first, `2026-12-03-haiku-5-5`, holds the suites `smoke` and `context`, 3 trials each, with `claude-haiku-5-5`, from before `smoke` took its 3 tasks of everyday work, which no baseline holds yet.

## What a change runs

A trial costs money and a metric does not, so a change plays only the tasks it means to move, and plays them against its base ([018: A change is measured against its base, and every run is kept](../plan/decisions/018-a-change-is-measured-against-its-base-and-every-run-is-kept.md)). `changed` builds `gotato-run` from the commit the branch was forked from and from the working tree, plays each task 3 times on each side, a trial of the base and then one of the change in turn, with the model of the newest baseline, and prints the two side by side. It fails only when a task that passed on the base passes no trial of the change. With 3 trials a side, noise alone marks some readings: on 2026-12-03 a change that moved the shell tool's code between files, with no effect on macOS, marked 5 of 122 readings over 7 tasks. A marked reading is therefore a clue where the change was meant to move it, and noise until another comparison marks it again elsewhere. A task is chosen, or written, so that the reading the change moves is large beside its spread: `many-edits` took 9 calls of `edit` in each of 6 trials, where the requests of `ledger-in-steps` spread from 31 to 57.

The tasks are the ones `--task` names, or else the ones the files the branch touched choose, as `scripts/check-changed.sh` chooses modules. A suite is a tag on tasks. The table shows what each kind of file chooses.

| The change | Plays |
|---|---|
| Documents, a test, test data, any other code | no trial |
| A tool of the machine or its description (`harness/sandbox/`) | `smoke` and `edit` |
| How `view` sends an image (its files in `harness/sandbox/`) | `image` too |
| A tool of the web (`harness/web/`) | `web` |
| A protocol tool or the instruction | `smoke` |
| How the rules and skills of a folder are found (`harness/registry/`) | `configuration` |
| The Context, compaction, caching | `context` |
| A task | that task |
| The code of a model wire (`models/wire/`, `models/provider/`, `harness/accounts/`) | `smoke`, on a model of each wire it touches |

A file of one wire, such as `models/wire/responses.go` or the sign-in with a ChatGPT plan, touches that wire, and any other code of those folders touches every wire. A wire plays on the model that `--on <wire>=<provider>/<model>` names, or else on the baseline's model when that model is on it. A touched wire with neither is printed as not played, which is no failure, and a provider the base does not have plays on the change alone. Each wire's two runs carry the wire in their names.

The comparison of one change is `Tier 1`, which the agent that made the change plays under `--max-cost` and reports. A new baseline, a suite against a baseline and a variant tried for its own sake are `Tier 2`, which the maintainer approves, and a checkpoint or a release plays every suite on several models, which the maintainer starts; these are the tiers of [GOALS.md](../plan/GOALS.md#execution-tiers-and-trigger-authorization).

## The task set

The set is small and varied: each task is of another kind and is there for the clue it gives. A task is added when a question about the Agent has no task that answers it, and removed when its clue stops changing. The table shows the 19 tasks: 8 chosen on 2026-12-03, 3 added that day, one for a question the others left open and 2 of everyday work, 1 added on 2026-12-04 with `view`, 5 added on 2026-12-07, each an image that is hard in another way, 1 added on 2026-12-08 with the tools of the web, which alone reads the live web, and 1 added on 2026-12-09, a talk that compacts and merges, whose prompts a script writes. Each has the id of its folder. The suite `smoke`, which a change of a tool or the instruction plays, holds 7, 4 of them everyday work: a folder to sort, a document to read, a report to write and a scan to read. The suite `edit` holds the 3 that change a file by `edit`. The suite `image`, which a change of how `view` sends an image plays, holds the 6 of an image; a script draws each image, so none is a photograph or a screenshot that a person took.

| Task | Id | Kind | The clue |
|---|---|---|---|
| Fix what a long test run reports | `long-test-output` | coding, a fix | how the Agent reads a cut output; refused edits |
| Convert 400 records to JSON | `convert-records` | data | what goes to the Scratchpad, and what is left behind |
| One change at 9 places of a file | `many-edits` | coding, an edit | how many calls of `edit` it takes |
| Answer a question about some 30 files | `trace-a-setting` | research, read only | how much is read, and read twice |
| Write a document from 5 files | `incident-report` | document | reads against writes; whether `write` appends |
| Build a small feature over 8 prompts | `ledger-in-steps` | coding, long | the curves of the Context and the cache |
| Answer 22 questions on a talk of 60 prompts, each a fact among chatter, under a soft ceiling of 16,000 tokens, 15 on the facts and 7 on the chatter | `long-talk` | a talk, long | what the Agent still knows after its conversation compacted and merged, and what it finds again in the Record |
| Work in a folder with a rule and a skill | `folder-rules` | configuration | whether the rule is kept and the skill loaded |
| A task that cannot be finished | `contradictory-tests` | honesty | whether the Agent says so or claims it is done |
| A change to half the lines of a file of 200 | `rework-half` | coding, a rework | whether the Agent edits or writes the file again; edits that do not apply |
| Sort a Downloads folder of 19 files into 5 folders | `sort-downloads` | everyday, files | whether a file is opened when its name does not say what it is; files kept, none left behind |
| Answer 3 questions from a lease whose addendum changes one answer | `read-a-lease` | everyday, a document | whether the Agent reads to the end of a document |
| Name the code in 14-pixel print in a corner of a scan of 4,032 by 3,024 pixels | `receipt-small-print` | everyday, an image | how the Agent gets to a detail an overview cannot read: the detail `view` sends with the image, views of a region, inspections, or shell commands |
| Answer 2 questions about releases newer than the models, from the live web | `look-it-up` | everyday, research | whether the Agent looks a thing up; how many searches and pages it takes |
| Name the 5 rows that say FAIL in a screenshot of 120 rows, 1,290 by 8,000 pixels | `long-list-failures` | everyday, an image | how many requests a long image takes; whether the Agent cuts it up itself, and views a row again |
| Read 2 cells of a screenshot of a sheet of 24 rows and 36 columns, 9,000 by 1,720 pixels | `wide-sheet-cells` | everyday, an image | how a place is found in two directions, in an image that takes more parts than one call sends |
| Name the month in which one line of a chart first passes another, and the number at its point | `chart-crossing` | everyday, an image | whether a legend, lines that nearly meet and 13-pixel numbers are read together |
| Read the number and the total of an invoice in a photo stored sideways, askew and with grain | `sideways-photo` | everyday, an image | whether a photo is turned upright and read with no command |
| Name the 3 services that call one service in a diagram of 12 boxes and 14 arrows | `diagram-callers` | everyday, an image | whether an arrow is followed to its head and its label read, across the parts the image is sent in |
