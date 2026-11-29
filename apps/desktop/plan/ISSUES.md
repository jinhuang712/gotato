# Issues

---

## Summary

```
Issues
└── test
    ├── I2: A baseline of the four desktop apps
    ├── I3: A frame-time probe
    ├── I4: Offscreen tests of the conversation window
    ├── I5: The task set
    ├── I6: A baseline of the five agent CLIs
    ├── I7: Tests of the tools and of the headless command
    ├── I8: Scripts of daily scenarios
    ├── I9: A set of daily failures
    └── I10: A measurement of a long stay
```

Each checkpoint builds its checks before its features, so all 9 issues are the checks themselves. (`scripts/check.sh apps/desktop` and CI already run gofmt, build, vet, `-race` tests and `golangci-lint` across this module.)

---

## I2: A baseline of the four desktop apps

- type: test
- why: The comparisons with desktop apps need a number for each app, read by one script in the same way.
- found: while the goals were set, 2026-11-29
- touches:
  - [2. One binary and a native window](../DESIGNS.md#2-one-binary-and-a-native-window)
- next: Two things are open. No Codex desktop app was found on the machine, and the long conversation each app holds for the second state is not chosen.

---

## I3: A frame-time probe

- type: test
- why: The two frame-time measures need the time of every frame the window draws, and nothing records it yet.
- found: while the goals were set, 2026-11-29
- touches:
  - [F1.1: Streaming replies](../features/F1-conversation.md#f11-streaming-replies)
  - [F1.4: Long conversations](../features/F1-conversation.md#f14-long-conversations)
- next: The UI toolkit has no call that returns frame times. With `MYGO_FRAME_STATS` set to a number of milliseconds it logs every frame slower than that with the time of each part, so the probe can read the log. Nobody has run it yet.

---

## I4: Offscreen tests of the conversation window

- type: test
- why: The window has to be tested in process with no window on screen, because the maintainer uses the machine while the tests run. The tests cover 4 things: streaming · selection · a conversation of 1,000 messages · the composer.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
- next: The proof of concept has 3 offscreen tests: a prompt answered · Shift+Enter · Enter while composing. Streaming at length, selection and a conversation of 1,000 messages are still to test.

---

## I5: The task set

- type: test
- why: The harness needs a fixed set of tasks with checks, so that its score and the scores of other tools mean the same thing.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F3: Tools](../features/F3-tools.md)
- next: [Which tasks the task set holds](TODO.md#p2discussion-which-tasks-the-task-set-holds) has to be settled first.

---

## I6: A baseline of the five agent CLIs

- type: test
- why: The comparison with agent CLIs needs each CLI run on the task set in its headless mode by one script.
- found: while the goals were set, 2026-11-29
- touches:
  - [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)
- next: Four headless modes are known: `claude --print` · `codex exec` · `opencode run` · `pi --print`. The headless mode of agy is not found yet.

---

## I7: Tests of the tools and of the headless command

- type: test
- why: Each tool needs tests on a temporary directory. The headless command has its end-to-end test since the proof of concept, and it will need more once it runs tools.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F3: Tools](../features/F3-tools.md)
  - [F4: Configuration](../features/F4-configuration.md)
  - [F6.1: One prompt in and events out](../features/F6-headless-command.md#f61-one-prompt-in-and-events-out)

---

## I8: Scripts of daily scenarios

- type: test
- why: The daily tool needs end-to-end scripts of whole scenarios, run through the offscreen window and the headless command.
- found: while the roadmap was set, 2026-11-29
- touches:
  - [F1: Conversation](../features/F1-conversation.md)
  - [F2: Sessions and Workspaces](../features/F2-sessions-and-workspaces.md)
- next: [What a day of work in Gotato Desktop means](TODO.md#p2discussion-what-a-day-of-work-in-gotato-desktop-means) names the scenarios.

---

## I9: A set of daily failures

- type: test
- why: A failure met in daily use should become a task with a check, so that it cannot come back unseen.
- found: in the first plan, 2026-11-29
- touches:
  - [F3: Tools](../features/F3-tools.md)

---

## I10: A measurement of a long stay

- type: test
- why: Memory and idle CPU after hours of use need a script that drives Gotato Desktop and reads both.
- found: in the first plan, 2026-11-29
- touches:
  - [F2.5: Idle Sessions leave memory](../features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)
- next: The number of hours is not chosen.
