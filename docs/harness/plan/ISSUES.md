# Issues

Concrete test, acceptance, and baseline work items for `harness`. Open design discussions and future ideas live in [TODO.md](TODO.md). The issues of the window are in [apps/desktop/plan/ISSUES.md](../../../apps/desktop/plan/ISSUES.md).

---

## Summary

```text
Issues
├── CP4 · Models and configuration
│   ├── ⬜ I25: A sign-in that OpenAI refuses on its own page leaves the command waiting
│   ├── ⬜ I26: A plan request past about 1 MiB may be refused
│   └── ⬜ I27: A ChatGPT plan's requests read little from the cache
├── CP5 · Tools
│   └── ⬜ I17: A file a shell command changed is not shown as changed
├── CP6 · Sessions and the Daemon
│   ├── ⬜ I20: Set Aside may need no warm-Session lease
│   └── ⬜ I23: A message sent between two Runs starts a Run of its own
├── CP7 · Platforms
│   └── ⬜ I19: The harness does not build for Windows, and nothing has run on Linux
└── CP13 · Full evaluation
    ├── ⬜ I5: The task set and root /eval/ pipeline
    ├── ⬜ I6: A baseline of the five agent CLIs
    └── ⬜ I24: The chat-completions wire has not run against a real model
```

Each checkpoint builds its checks before its features, so `I5`, `I6` and `I24` are measures themselves, and the other 7 are what the first cut of the harness still owes. (`scripts/check.sh harness` and CI already enforce formatting, build, vet, `-race` tests, and `golangci-lint` across this module.)

---

## I5: The task set and root /eval/ pipeline

- status: ⬜ open
- checkpoint: [CP13: Full evaluation](ROADMAP.md#cp13-full-evaluation), or before it with the first task that needs a judge
- type: test
- why: Evaluating Gotato Runtime, `apps/desktop`, and baseline CLIs cleanly across the 6 dimensions and 40 metrics in [GOALS.md](GOALS.md#evaluation-framework-6-dimensions-40-metrics-4-tiers) requires building the independent `/eval/` Go module first ([007](decisions/007-tiered-evaluation-pipeline-at-repo-root.md)).
- found: while goals and evaluation framework were set, 2026-11-29
- touches:
  - [F3: Tools](../features/F3-tools.md)
  - [GOALS.md](GOALS.md)
- next: The first part is built since 2026-12-03, as `specs/eval.md` describes: a task as a folder, the adapter of the harness, the trace, the check, the counts, the metrics of one trial, the `--max-cost` cap, several prompts in a task, the curves of the Context and the cache with their page, trials read as a median with its spread, `--variant`, `gotato-eval diff`, `gotato-eval keep`, and `gotato-eval changed`, which plays a change against its base, with its 11 tasks; every run is recorded in `eval/runs/`; a check reads the Agent's last text, and a trial counts its rereads. The first baseline, `eval/baselines/2026-12-03-haiku-5-5.jsonl`, is kept: 12 trials of the suites `smoke` and `context`, all passed, for $0.097, from before `smoke` took 3 tasks of everyday work. Owed: a judge, with the first task that needs one.

---

## I6: A baseline of the five agent CLIs

- status: ⬜ open
- checkpoint: [CP13: Full evaluation](ROADMAP.md#cp13-full-evaluation)
- type: test
- why: Comparison [C3](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis) and effectiveness/cost baselines need `claude --print`, `codex exec`, `agy`, `opencode run`, and `pi --print` adapters inside `/eval/` running on the same task set under `Tier 3`.
- found: while the goals were set, 2026-11-29
- touches:
  - [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- next: `scripts/desktop-compare.sh cli` runs one small task through the headless mode of all 5 (agy's is `agy --print`), and its first reading of 2026-12-01 is in [C3](GOALS.md#c3-memory-of-a-headless-run-against-agent-clis); opencode could not run, because its key had expired. Of low priority since 2026-12-03: the maintainer finds a comparison across harnesses, and with the scores a model was published with, too heavy for now, and the task set is for our own iteration first. When it is taken up, the open-source runner Harbor, which has adapters for these 5 CLIs, is tried before an adapter is written here; it runs an agent in a container, so the harness must run on Linux first ([I19](#i19-the-harness-does-not-build-for-windows-and-nothing-has-run-on-linux)).

---

## I17: A file a shell command changed is not shown as changed

- status: ⬜ open
- checkpoint: [CP5: Tools](ROADMAP.md#cp5-tools)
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
- checkpoint: [CP7: Platforms](ROADMAP.md#cp7-platforms)
- type: task
- why: The front page says "one language, one binary, every OS". On 2026-12-01 a build with no cgo for Linux succeeded in every module, and one for Windows failed in `harness` and so in `apps/desktop`: the shell tool starts its command in a process group of its own (`Setpgid`), which Windows does not have. The model layer and the runtime build for both. Nothing has been run on Linux or on Windows, the window least of all: every test and every reading so far is from macOS.
- found: while the front page was rewritten on 2026-12-01, by `GOOS=linux` and `GOOS=windows` builds of each module
- touches:
  - [F3.4: Shell](../features/F3-tools.md#f34-shell)
- next: Since 2026-12-03 the harness builds for Windows with no cgo: the shell tool ends a command's process tree there with the system's `taskkill`, and the Daemon asks Windows whether a process still runs, where it sent signal 0. `scripts/linux-check.sh` runs the checks of a module in a Linux container, and the harness passed all of them, after a test that read a process's session through a call Linux's `syscall` lacks read it from `/proc`. The same day the suite `smoke` passed its 6 tasks in a Linux container on arm64 with `claude-haiku-5-5`, for $0.0174, recorded in `eval/runs/`; the headless command peaked at 19.6 MB there. CI's first run of the harness on Windows, on 2026-12-03, failed in 8 of the module's 9 packages with tests, and the job was taken out of CI until CP7 starts, kept in commit `12765948`: the runtime's file store syncs a directory after a rename or a link (`syncDir`), which Windows refuses, so no Session's Record is created; tests check Unix modes of the key file, a folder and the socket; the shell prints a path in Unix form (`/tmp/...`) where a test wants the Windows one, and a result names a file with `\`; a file made unreadable by its mode stays readable; and the Client did not reach a Daemon it started. Owed: the job back in CI; each of these, the store first, each read through a run of CI on Windows; a test that a command's process tree ends on Windows, with [Which shell the shell tool runs on Windows](TODO.md#p2discussion-which-shell-the-shell-tool-runs-on-windows); and a run on amd64, where CI's Linux runs.

---

## I20: Set Aside may need no warm-Session lease

- status: ⬜ open
- checkpoint: [CP6: Sessions and the Daemon](ROADMAP.md#cp6-sessions-and-the-daemon)
- type: test
- why: Set Aside waits for a cold provider cache and 30 idle minutes, and a warm Session holds a lease that keeps the Daemon alive. The provider's cache follows the request's prefix, which Gotato builds again from the Record, so a Session held in memory may keep nothing warm.
- found: in the review of 2026-11-30
- touches:
  - [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- next: The test exists since 2026-12-02 and passes: after the harness ends and another starts on the same directories, the next request begins with every Message of the one before it, under the same instruction and tools (`harness/local`). The code already keeps one idle timer and counts no warm Session among its leases. Owed: the documents, which still tie Set Aside to a cold cache and name warm Sessions among the leases.

---

## I23: A message sent between two Runs starts a Run of its own

- status: ⬜ open
- checkpoint: [CP6: Sessions and the Daemon](ROADMAP.md#cp6-sessions-and-the-daemon)
- type: bug
- why: When a Run fails with a message queued, the runtime starts a following Run with it, and the harness learns of that Run at its `run_started`. For the milliseconds between the first Run's `run_ended` and that Event the harness holds the Session as not running, so a message sent then waits for the following Run to end and starts a Run of its own, where it should have been queued into the Run in flight.
- found: while the harness was made to follow a Run the runtime starts, 2026-12-02
- touches:
  - [F1.6: Control a Run in flight](../../../apps/desktop/features/F1-conversation.md#f16-control-a-run-in-flight)
- next: Know from the watch that a Run left messages queued, or ask the Runner whether it holds the Session, and write a test that sends the message inside the gap.

---

## I24: The chat-completions wire has not run against a real model

- status: ⬜ open
- checkpoint: [CP13: Full evaluation](ROADMAP.md#cp13-full-evaluation)
- type: test
- why: 280 of the catalog's providers speak `openai-chat-completions`, more than the other two wires together, and its requests have been checked only against the fake provider. On 2026-12-04 the maintainer had no key of a provider on it, and chose to leave it to the full evaluation, which plays several models in any case.
- found: while [CP4: Models and configuration](ROADMAP.md#cp4-models-and-configuration) was cut down to what can be run, 2026-12-04
- touches:
  - [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)
- next: with the key of any provider on the wire, or a local server that speaks it, play the suite `smoke` once, and read it beside the readings of the other two wires.

---

## I25: A sign-in that OpenAI refuses on its own page leaves the command waiting

- status: ⬜ open
- checkpoint: [CP4: Models and configuration](ROADMAP.md#cp4-models-and-configuration)
- type: bug
- why: OpenAI shows some refusals of a sign-in on its own page and never calls the harness back, such as an organization's policy that keeps its plan from open-source apps (`3p_delegated_access_policy_denied`). `gotato-run` then waits until its timeout, and the terminal says nothing of why.
- found: at the first sign-in with a real account, 2026-12-04
- touches:
  - [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)
- next: say beside the address that a refusal shows only in the browser, and how to stop the wait.

---

## I26: A plan request past about 1 MiB may be refused

- status: ⬜ open
- checkpoint: [CP4: Models and configuration](ROADMAP.md#cp4-models-and-configuration)
- type: bug
- why: Another agent tool compresses its requests to a ChatGPT plan, and its code says the plan refuses a request past about 1 MiB that is not compressed. Not yet verified: OpenAI's documents of the sign-in say nothing of a size, and the standard library compresses with gzip but has no zstd. A long Session can send such a request.
- found: while the sign-in was built, 2026-12-04
- touches:
  - [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)
- next: once a plan signs in, send a request past 1 MiB, and compress it only if it is refused.

---

## I27: A ChatGPT plan's requests read little from the cache

- status: ⬜ open
- checkpoint: [CP4: Models and configuration](ROADMAP.md#cp4-models-and-configuration)
- type: perf
- why: In the suite `smoke` of 2026-12-04, `chatgpt/gpt-6-luna` read a median of 0% to 18% of each task's prompts from the cache, where `anthropic/claude-haiku-5-5` read 56% to 81% of the same tasks', and `many-edits` broke the cache 1 to 3 times a trial. A plan's cost is read at the API's rates, so its runs read dearer than they would with the cache. The cause is not yet verified: a plan's request drops `prompt_cache_options` with the fields a plan refuses, and a plan may not report its cached tokens.
- found: in the suite `smoke` played on both wires, 2026-12-04
- touches:
  - [F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)
- next: send the same request twice on the plan and read `cached_tokens`, with and without `prompt_cache_options`.
