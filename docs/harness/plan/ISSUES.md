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
    └── ⬜ I23: A message sent between two Runs starts a Run of its own
```

Each checkpoint builds its checks before its features, so the first 3 issues are the acceptance checks themselves, and the last 5 are what the first cut of the harness still owes. (`scripts/check.sh harness` and CI already enforce formatting, build, vet, `-race` tests, and `golangci-lint` across this module.)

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
- next: The first part is built since 2026-12-03, as `specs/eval.md` describes: a task as a folder, the adapter of the harness, the trace, the check, the counts, the metrics of one trial, the `--max-cost` cap, several prompts in a task, the curves of the Context and the cache with their page, trials read as a median with its spread, `--variant`, `gotato-eval diff` and `gotato-eval keep`, with 4 of the 8 tasks chosen that day. Owed, in this order: a first kept baseline; the other 4 tasks; a judge with the first task that needs one.

---

## I6: A baseline of the five agent CLIs

- status: ⬜ open
- checkpoint: [CP3.1](ROADMAP.md#cp31-acceptance-for-the-harness)
- type: test
- why: Comparison [C3](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis) and effectiveness/cost baselines need `claude --print`, `codex exec`, `agy`, `opencode run`, and `pi --print` adapters inside `/eval/` running on the same task set under `Tier 3`.
- found: while the goals were set, 2026-11-29
- touches:
  - [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- next: `scripts/desktop-compare.sh cli` runs one small task through the headless mode of all 5 (agy's is `agy --print`), and its first reading of 2026-12-01 is in [C3](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis); opencode could not run, because its key had expired. Of low priority since 2026-12-03: the maintainer finds a comparison across harnesses, and with the scores a model was published with, too heavy for now, and the task set is for our own iteration first. When it is taken up, the open-source runner Harbor, which has adapters for these 5 CLIs, is tried before an adapter is written here; it runs an agent in a container, so the harness must run on Linux first ([I19](#i19-the-harness-does-not-build-for-windows-and-nothing-has-run-on-linux)).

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
- why: On a task that fixes three bugs, `claude-haiku-5-5` sent `edit` three calls at once whose `edits` was a text that began like a list and broke off, in 1 run of 3; the runtime refused each for its shape, and the model sent them again a request later. Since 2026-12-01 `edit` also takes one replacement as two strings, which the model then used in 4 runs of 6, and the broken list still came in 1 of those 6. On 2026-12-03, in 3 runs of a task that fixes 2 bugs, 5 of the 6 first `edit` calls came this way: each was one replacement, written as `edits` with a text that began like a list and with `new_text` beside it, the two forms mixed; after the refusal the model sent each as two strings, and all applied. A task with 9 replacements in one call sent a proper list in 3 runs of 3. The arguments were well-formed JSON and the decoder keeps the pieces of each call apart, which points to the model and not to the harness. On 2026-12-03 the tool was tried with one form only, each as a variant, in 3 runs of each of the 3 smoke tasks with `claude-haiku-5-5`, beside 3 runs with both forms. With the two strings only, no `edit` was refused in 9 runs, and the task of 9 replacements took 9 calls for 1, 5 requests for 3 and $0.0022 for $0.0015. With the list only, the 2 first `edit` calls of the task that fixes 2 bugs came as the same broken text in 3 runs of 3, with `new_text` beside `edits` though the tool no longer named it, and the list of 9 came well-formed in 3 runs of 3. The model writes a list of one replacement badly whether the other form is there or not. A second round that day read 5 forms on the 2 tasks that edit, 5 runs each, and 3 of them on the task of 8 prompts, 3 runs each. An example of each form in the description changed nothing: 7 of 22 `edit` calls were refused with both forms and examples and 14 of 32 with the list and examples, beside 10 of 26 with both forms and none. With the two strings only, 0 of 114 calls were refused and 2 did not apply. With one string of search and replace blocks in plain text, 0 of 58 calls were refused and 6 did not apply, 5 of them a call of 2 blocks of which one was wrong. Every run of every form passed, and on the task of 8 prompts no form had a refused call and the three cost the same.
- found: by a comparison run with a real model, 2026-12-01
- touches:
  - [F3.2: Write and edit a file](../features/F3-tools.md#f32-write-and-edit-a-file)
- next: The maintainer chooses the form that stays: the two strings only, or the blocks in plain text. The list is ruled out by the runs of 2026-12-03, with examples or without. One model was read, so a second model is worth a run before a form is removed.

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
