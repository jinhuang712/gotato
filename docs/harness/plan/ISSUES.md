# Issues

Concrete test, acceptance, and baseline work items for `harness`. Open design discussions and future ideas live in [TODO.md](TODO.md). The issues of the window are in [apps/desktop/plan/ISSUES.md](../../../apps/desktop/plan/ISSUES.md).

---

## Summary

```text
Issues
├── CP4 · Models and configuration
│   └── ⬜ I26: A plan request past about 1 MiB may be refused
├── CP5 · Tools
│   ├── ⬜ I29: What view has not been tried on
│   ├── ⬜ I30: A Message holds each image twice
│   └── ⬜ I32: A Context of more than 600 images is refused
├── CP6 · Sessions and the Daemon
│   ├── ⬜ I23: A message sent between two Runs starts a Run of its own
│   └── ⬜ I33: A title the Agent reported is lost when the Daemon stops during the Run
├── CP7 · Platforms
│   └── ⬜ I19: The harness does not build for Windows, and nothing has run on Linux
├── CP12 · The headless command
│   └── ⬜ I31: A failed Run does not say what the provider answered
├── CP15 · Upgrades and idle Sessions
│   └── ⬜ I20: Set Aside may need no warm-Session lease
├── CP8 · Servers and remote Sessions
│   └── ⬜ I28: What the changed files of a command leave out
└── CP13 · Full evaluation
    ├── ⬜ I5: The task set and root /eval/ pipeline
    ├── ⬜ I6: A baseline of the five agent CLIs
    └── ⬜ I24: The chat-completions wire has not run against a real model
```

Each checkpoint builds its checks before its features, so `I5`, `I6` and `I24` are measures themselves, and the other 10 are what the first cut of the harness still owes. (`scripts/check.sh harness` and CI already enforce formatting, build, vet, `-race` tests, and `golangci-lint` across this module.)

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
- next: The first part is built since 2026-12-03, as `specs/eval.md` describes: a task as a folder, the adapter of the harness, the trace, the check, the counts, the metrics of one trial, the `--max-cost` cap, several prompts in a task, the curves of the Context and the cache with their page, trials read as a median with its spread, `--variant`, `gotato-eval diff`, `gotato-eval keep`, and `gotato-eval changed`, which plays a change against its base, with its 12 tasks; every run is recorded in `eval/runs/`; a check reads the Agent's last text, and a trial counts its rereads. The first baseline, `eval/baselines/2026-12-03-haiku-5-5.jsonl`, is kept: 12 trials of the suites `smoke` and `context`, all passed, for $0.097, from before `smoke` took 3 tasks of everyday work. Owed: a judge, with the first task that needs one.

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
- checkpoint: [CP15: Upgrades and idle Sessions](ROADMAP.md#cp15-upgrades-and-idle-sessions)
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

## I28: What the changed files of a command leave out

- status: ⬜ open
- checkpoint: [CP8: Servers and remote Sessions](ROADMAP.md#cp8-servers-and-remote-sessions), with the shell's bounds
- type: bug
- why: Since 2026-12-04 a command's result names the files of the Workspace it changed, from the size and the modification time of each file before and after it. The list shows its 5 gaps.
  - A command's change counts no lines, since a file's earlier content is not kept.
  - A background task's changes are not tracked, nor those of a Workspace of more than 100,000 files.
  - A result lists 100 files at most; the rest count on the command's line and are missing from Changed files.
  - Two commands that run at once in one Workspace each name the other's changes as their own.
  - The window's card and line were checked by unit tests of their text, and never drawn in an offscreen frame with a command's changes.
- found: when the changed files of a command were built, 2026-12-04
- touches:
  - [F3.4: Shell](../features/F3-tools.md#f34-shell)
  - [F5.4: Session overview and progress](../../../apps/desktop/features/F5-inspection.md#f54-session-overview-and-progress)
- next: with the shell's bounds, which may keep a file's earlier content and see each command apart, close the first 4; draw the card in an offscreen frame.

---

## I29: What view has not been tried on

- status: ⬜ open
- checkpoint: [CP5: Tools](ROADMAP.md#cp5-tools)
- type: test
- why: By 2026-12-07 `view` was read on 3 images, a scan and a long list that scripts drew and one photograph, with two models of one provider; its other paths ran in unit tests alone, on files the tests build. Since then the suite `image` of the evaluation holds 6 images that scripts draw: the scan, a long list, a wide sheet, a chart, a diagram and a photo of a page stored sideways; `claude-haiku-5-5`, `claude-sonnet-5-5` and `gpt-6.1-terra` answered the 5 new ones right in 2 runs each. The list shows its 7 gaps.
  - The tokens of an image, a 750th of its pixels, and the limit of a model that states none, 1,568 pixels and 1.15 megapixels, are Anthropic's, and the description tells them to a model of any provider; of the other providers, the catalog states a limit for OpenAI's models alone, taken from OpenAI's agent tool and not measured. Anthropic's API counted an image of 100 by 2,576 pixels as about 371 tokens, 4 by 92 squares of 28 pixels, where a 750th of its pixels gives 343.
  - The numbers of the rule were set on those 3 images: 3 tenths of a block's contrast, 8 places and 4 parts. No photograph of a page that a camera took and no screenshot of a desktop went through it.
  - `claude-haiku-5-5` takes 2 to 4 requests for the list where 2 are enough, and took 3 to 9 before the sum below, for 3 reasons of its own. It views each failed row again, enlarged, before it answers, and worked the percent out from a part: since each line goes before its image it no longer lands a whole part off, and since each line gives the sum from a point to percent, no region missed its row in 6 runs, where one did in 4 of 12 before. On the wide sheet it guesses a column's place from the shrunk image, which shows no heading, and misses: 4 to 7 requests where 2 or 3 are enough, which is left to the model by the maintainer's choice of 2026-12-07 and is no gap to close. It checks the file with a command first in most runs. And in 4 of 18 runs it cut the image up itself, with regions or with a command, though the description says to start with the path alone. It answered row numbers where codes were asked in 2 of 21 runs of a draft without `inspect` and in 1 of the 15 runs before each line went before its image, that one after 10 requests, and in none of the 12 since; the cause is not known, and 12 runs do not prove it gone.
  - No photo from a phone was viewed: whether the JPEG that `sips` writes from a HEIC photo is already upright is not known, and if it is, `view` may turn it a second time.
  - No real TIFF, BMP or WebP file went to a model.
  - The runs of 2026-12-07 were on Anthropic's wire and, for one model of a ChatGPT plan, on `openai-responses`: `view` has answered no model on `openai-chat-completions` since it changed, and none on `openai-responses` with a key.
  - The window shows a view's path and draws nothing of the image.
- found: when `view` was built, 2026-12-04
- touches:
  - [F3.7: View an image](../features/F3-tools.md#f37-view-an-image)
- next: view a HEIC photo taken with a phone held upright and one held sideways, a TIFF, a BMP and a WebP, a photographed page and a screenshot of a desktop; play the two questions of [F3.7: View an image](../features/F3-tools.md#f37-view-an-image) on a model of `openai-responses` with a key and on one of `openai-chat-completions`, the second with [I24](#i24-the-chat-completions-wire-has-not-run-against-a-real-model).

---

## I30: A Message holds each image twice

- status: ⬜ open
- checkpoint: [CP5: Tools](ROADMAP.md#cp5-tools)
- type: task
- why: The runtime keeps a tool's result in one Message of at most 4 MiB, and the Message holds each image twice, in base64, so the images of one result take about 1.5 MB together, and a Record takes twice the bytes of every image. `view` stays within that: an image that takes too many bytes is sent as a JPEG, and places and parts that take too many are left to calls of their own, which costs the model a request. One image fits: a photograph of 2,236 by 1,257 pixels saved as a PNG of 4.1 MB reached `claude-haiku-5-5` as a JPEG of 449 kB.
- found: when `view` was read again for what it could do better, 2026-12-04, with a photograph, where every run before used a scan a script drew
- touches:
  - [F3.7: View an image](../features/F3-tools.md#f37-view-an-image)
- next: the maintainer chooses: the runtime keeps an image once in a Message, which halves what a Record holds of each image and doubles what one result sends, or it stays.

---

## I31: A failed Run does not say what the provider answered

- status: ⬜ open
- checkpoint: [CP12: The headless command](ROADMAP.md#cp12-the-headless-command)
- type: bug
- why: When a provider refuses a request, the Run ends as failed with the cause `model_failure`, and neither the Event that ends it nor `gotato-run` says what the provider answered. On 2026-12-07 a request of 682 images was refused, and the reason, too many images, was learned only by sending such a request again outside the harness.
- found: when the images of a call were bounded, 2026-12-07
- touches:
  - [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- next: find whether the Record keeps the provider's answer; carry its public text in the Event that ends the Run, print it in `gotato-run`, and hold both with a test on the fake provider's refusal.

---

## I32: A Context of more than 600 images is refused

- status: ⬜ open
- checkpoint: [CP5: Tools](ROADMAP.md#cp5-tools)
- type: bug
- why: A Context keeps every image until a compaction, which comes by tokens and not by the number of images or their bytes. On 2026-12-07 Anthropic's API refused a request of 601 images; its documents give 32 MB for a request, though it took one of 64 MB that day. A call of `view` sends 9 images at most, so a Session reaches 600 after 67 calls at the least, and every request after that holds the same images. Not verified: whether a compaction still runs then. A bound that turned the oldest images into lines, 100 images or 8 MiB at a time, was built and not kept, as the maintainer chose on 2026-12-07: each step misses the cache once.
- found: when the images of a call were bounded, 2026-12-07
- touches:
  - [F3.7: View an image](../features/F3-tools.md#f37-view-an-image)
- next: the maintainer chooses: leave it until a Session meets it, or let a compaction come early when the images of a Context near what a provider takes, which is a change of the runtime.

---

## I33: A title the Agent reported is lost when the Daemon stops during the Run

- status: ⬜ open
- checkpoint: [CP6: Sessions and the Daemon](ROADMAP.md#cp6-sessions-and-the-daemon)
- type: bug
- why: The harness stores the title an Agent reported once its Run has ended. On 2026-12-07 the window's end-to-end test stopped its Daemon while the Run that had reported a title still went, and the Daemon started next on the same files listed the Session under the first line of its prompt, in 12 of 15 plays; once the test waited for the Run to end before the stop, in none of 20. Not yet verified: why the title is not stored as the harness closes, and whether a kill or an upgrade beside a running Daemon loses it the same way.
- found: when the window moved to the toolkit's retained views, whose quicker frames let the test stop the Daemon earlier, 2026-12-07
- touches:
  - [F2.8: Self-reporting sessions](../features/F2-sessions-and-workspaces.md#f28-self-reporting-sessions)
  - [F2.3: Session lifecycle, Detach, and zero-downtime upgrade](../features/F2-sessions-and-workspaces.md#f23-session-lifecycle-detach-and-zero-downtime-upgrade)
- next: write a test in `harness/local` that stops the harness during a Run that reported a title, and see it fail; then keep the title across the stop.
