# Issues

Concrete test, acceptance, and baseline work items for `harness`. Open design discussions and future ideas live in [TODO.md](TODO.md). The issues of the window are in [apps/desktop/plan/ISSUES.md](../../../apps/desktop/plan/ISSUES.md).

---

## Summary

```text
Issues
├── CP3.1 · Acceptance for the harness & /eval/
│   ├── ⬜ I5: The task set and root /eval/ pipeline
│   ├── ⬜ I6: A baseline of the five agent CLIs
│   └── ⬜ I7: Tests of the tools, RCU registry, crash recording, and headless command
└── CP4.1 · Acceptance for daily use
    ├── ⬜ I16: A model sometimes writes the list of an edit as broken text
    ├── ⬜ I17: A file a shell command changed is not shown as changed
    ├── ⬜ I19: The harness does not build for Windows, and nothing has run on Linux
    ├── ⬜ I20: Set Aside may need no warm-Session lease
    ├── ⬜ I23: A message sent between two Runs starts a Run of its own
    └── ⬜ I24: A long shell output reaches the model without its end
```

Each checkpoint builds its checks before its features, so the first 3 issues are the acceptance checks themselves, and the last 6 are what the first cut of the harness still owes. (`scripts/check.sh harness` and CI already enforce formatting, build, vet, `-race` tests, and `golangci-lint` across this module.)

---

## I5: The task set and root /eval/ pipeline

- status: ⬜ open
- checkpoint: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness)
- type: test
- why: Evaluating Gotato Runtime, `apps/desktop`, and baseline CLIs cleanly across the 6 dimensions and 40 metrics in [GOALS.md](GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers) requires building the independent `/eval/` Go module first ([007](decisions/007-tiered-evaluation-pipeline-at-repo-root.md)).
- found: while goals and evaluation framework were set, 2026-11-29
- touches:
  - [F3: Tools](../features/F3-tools.md)
  - [GOALS.md](GOALS.md)
- next: Settle the initial task list in [Which tasks the task set holds](TODO.md#p2discussion-which-tasks-the-task-set-holds), scaffold `/eval/` (`tasks`, `--extra-tasks`, `pricing.yaml`, `metrics/`, `judge/`, `--variant` + `gotato-eval diff`, `--max-cost` cap), and hook Tier 0 / Tier 1 / Tier 2 / Tier 3 runners.

---

## I6: A baseline of the five agent CLIs

- status: ⬜ open
- checkpoint: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness)
- type: test
- why: Comparison [C3](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis) and effectiveness/cost baselines need `claude --print`, `codex exec`, `agy`, `opencode run`, and `pi --print` adapters inside `/eval/` running on the same task set under `Tier 3`.
- found: while the goals were set, 2026-11-29
- touches:
  - [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- next: `scripts/desktop-compare.sh cli` runs one small task through the headless mode of all 5 (agy's is `agy --print`), and its first reading of 2026-12-01 is in [C3](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis); opencode could not run, because its key had expired. Owed: the adapters inside `/eval/` and the Tier 3 set.

---

## I7: Tests of the tools, RCU registry, crash recording, and headless command

- status: ⬜ open
- checkpoint: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness)
- type: test
- why: Every core harness capability needs `$0` `Tier 0` unit/integration tests before feature code ships: minimal 4 env tools (`read`, `write`, `edit`, `bash` foreground/background), protocol tools (`update_session`, `load_skill`, `spawn_agent`, `send_message`, `read_agent`), RCU `CatalogSnapshot` diff/swap & retired MCP connection draining, Shared MCP Pool reuse (`R4`), and `SIGKILL` faithful interrupted `ToolResult` recovery.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F3: Tools](../features/F3-tools.md)
  - [F4: Configuration](../features/F4-configuration.md)
  - [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- next: The first cut came with its tests, so most of this exists: the 4 environment tools, `update_session` and `load_skill`, the Registry's snapshots, a Session a stopped Daemon left in a tool call, and the headless command. Since 2026-12-02 a test of `harness/local` changes a rule and a skill during a Run and reads the next. Owed, each with the feature it tests: `spawn_agent`, `send_message` and `read_agent` ([F2.9: Multi-agent orchestration](../features/F2-sessions-and-workspaces.md#f29-multi-agent-orchestration)), and the MCP pool with its draining ([F3.5: MCP servers](../features/F3-tools.md#f35-mcp-servers)).

---

## I16: A model sometimes writes the list of an edit as broken text

- status: ⬜ open
- checkpoint: [CP3.3](ROADMAP.md#cp33-tools--shared-sandbox)
- type: bug
- why: On a task that fixes three bugs, `claude-haiku-5-5` sent `edit` three calls at once whose `edits` was a text that began like a list and broke off, in 1 run of 3; the runtime refused each for its shape, and the model sent them again a request later. Since 2026-12-01 `edit` also takes one replacement as two strings, which the model then used in 4 runs of 6, and the broken list still came in 1 of those 6.
- found: by a comparison run with a real model, 2026-12-01
- touches:
  - [F3.2: Write and edit a file](../features/F3-tools.md#f32-write-and-edit-a-file)
- next: Count the refused calls over the task set once [I5](#i5-the-task-set-and-root-eval-pipeline) exists (`D4.B1`), and decide whether the list stays in the tool at all.

---

## I17: A file a shell command changed is not shown as changed

- status: ⬜ open
- checkpoint: [CP4.4](../../../apps/desktop/plan/ROADMAP.md#cp44-inspection)
- type: bug
- why: The window learns that a file changed from the result of a `write` or an `edit` alone. A file that a `bash` command wrote, moved or deleted (a formatter, a script, `sed -i`, `mv`, `git checkout`) appears nowhere: not on the tool's line, not under Changed files in the Overview, not in the line counts. The person then sees a list of changes that is shorter than what happened, which [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent) rules out.
- found: in the review of 2026-12-01
- touches:
  - [F1.5: Tool calls](../../../apps/desktop/features/F1-conversation.md#f15-tool-calls)
  - [F5.4: Session overview and progress](../../../apps/desktop/features/F5-inspection.md#f54-session-overview-and-progress)
- next: Decide how the sandbox learns what a command changed (the state of the Workspace before and after the command, or of the files Git tracks), report it as facts of the `bash` result, and show it where a `write` shows.

---

## I19: The harness does not build for Windows, and nothing has run on Linux

- status: ⬜ open
- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- type: task
- why: The front page says "one language, one binary, every OS". On 2026-12-01 a build with no cgo for Linux succeeded in every module, and one for Windows failed in `harness` and so in `apps/desktop`: the shell tool starts its command in a process group of its own (`Setpgid`), which Windows does not have. The model layer and the runtime build for both. Nothing has been run on Linux or on Windows, the window least of all: every test and every reading so far is from macOS.
- found: while the front page was rewritten on 2026-12-01, by `GOOS=linux` and `GOOS=windows` builds of each module
- touches:
  - [F3.4: Shell](../features/F3-tools.md#f34-shell)
- next: Give the shell tool a way to end a command and its children on Windows, and add a build for Linux and Windows to CI; then run the headless command on Linux, which is also the first step of the harness in the cloud.

---

## I20: Set Aside may need no warm-Session lease

- status: ⬜ open
- checkpoint: [CP4.2](ROADMAP.md#cp42-sessions-client-daemon-and-multi-agent)
- type: test
- why: Set Aside waits for a cold provider cache and 30 idle minutes, and a warm Session holds a lease that keeps the Daemon alive. The provider's cache follows the request's prefix, which Gotato builds again from the Record, so a Session held in memory may keep nothing warm.
- found: in the review of 2026-11-30
- touches:
  - [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- next: The test exists since 2026-12-02 and passes: after the harness ends and another starts on the same directories, the next request begins with every Message of the one before it, under the same instruction and tools (`harness/local`). The code already keeps one idle timer and counts no warm Session among its leases. Owed: the documents, which still tie Set Aside to a cold cache and name warm Sessions among the leases.

---

## I23: A message sent between two Runs starts a Run of its own

- status: ⬜ open
- checkpoint: [CP4.3](../../../apps/desktop/plan/ROADMAP.md#cp43-tool-calls-progress-and-control-of-a-run)
- type: bug
- why: When a Run fails with a message queued, the runtime starts a following Run with it, and the harness learns of that Run at its `run_started`. For the milliseconds between the first Run's `run_ended` and that Event the harness holds the Session as not running, so a message sent then waits for the following Run to end and starts a Run of its own, where it should have been queued into the Run in flight.
- found: while the harness was made to follow a Run the runtime starts, 2026-12-02
- touches:
  - [F1.6: Control a Run in flight](../../../apps/desktop/features/F1-conversation.md#f16-control-a-run-in-flight)
- next: Know from the watch that a Run left messages queued, or ask the Runner whether it holds the Session, and write a test that sends the message inside the gap.

---

## I24: A long shell output reaches the model without its end

- status: ⬜ open
- checkpoint: [CP3.3](ROADMAP.md#cp33-tools--shared-sandbox)
- type: bug
- why: The shell tool keeps the end of a long output, at most 50 KB or 2,000 lines, because a build or a test says what failed in its last lines. The runtime then moves a result longer than one page of 32 KB out of the Context, and leaves its first 8,000 bytes with a ref. A probe with a fake model and the real tool showed the two together: an output of 40 KB reached the model as its first 99 lines of 500, and an output of 93 KB as the start of the end the tool kept, each without its last line. The model can read the rest page by page with `read_result`, which costs a call and needs the model to know that the end is what it lacks.
- found: by a probe, while the cuts of a tool result were compared with those of other agent tools, 2026-12-02
- touches:
  - [F3.4: Shell](../features/F3-tools.md#f34-shell)
- next: First [F3.6: Scratchpad](../features/F3-tools.md#f36-scratchpad), so that the whole output has a place that goes with its Session. Then decide where the fix belongs, which the maintainer has not chosen: a shell result that stays within one page and names the file, which is the harness's, or a preview that keeps the start and the end of a result, which is the runtime's. Then keep the probe as a test.
