# F2: Sessions and Workspaces

```
F2: Sessions and Workspaces
├── F2.1: Workspaces — the project directories Gotato Desktop works in
├── F2.2: Session list — the conversations of a Workspace
├── F2.3: Open, Done and Archived — what a conversation means to the person
├── F2.4: Local storage — every step saved on disk
├── F2.5: Idle Sessions leave memory — and come back when opened
├── F2.6: Many Sessions at once — side by side in one process
└── F2.7: A quick Session for a small job — started in one step
```

A Session is one conversation, and a Workspace is the project directory it works in. This group covers how the person finds a conversation, how they set one aside, how many they can run at once and how Gotato Desktop keeps them all without holding them all in memory.

---

## F2.1: Workspaces

The person opens a project directory as a Workspace. Gotato Desktop lists the Workspaces it knows, and the Sessions of a Workspace work in its directory.

**Stories** (1):

- The person opens the directory of a project, to keep its conversations apart from those of other projects.

---

## F2.2: Session list

The window lists the Sessions of a Workspace with the state of each. The person opens one to continue it, or starts a new one.

**Stories** (1):

- The person looks over the conversations of a project, to pick up the one they need.

---

## F2.3: Open, Done and Archived

A conversation is in 1 of 3 states:

- **Open**: The person is still working on it.
- **Done**: The person set it aside.
- **Archived**: The person put it away for good.

Marking a conversation as Done moves it out of the open ones and changes nothing else. It stays whole, and opening it again continues where it stopped. No state gives memory back or holds it ([F2.5: Idle Sessions leave memory](#f25-idle-sessions-leave-memory)). What Archived adds to Done is not decided yet.

- **Stance**: [Who frees the memory of a finished conversation?](../PHILOSOPHY.md#who-frees-the-memory-of-a-finished-conversation)
- **Design**:
  - [5. Keeping and holding are apart](../DESIGNS.md#5-keeping-and-holding-are-apart)

**Stories** (2):

- The person marks a finished task as Done, to clear it from view without losing it.
- The person opens a Done conversation a week later, to continue it where it stopped.

---

## F2.4: Local storage

Every step of a Session is saved on disk as it happens, in Gotato's file store. Quitting Gotato Desktop loses nothing, and a crash loses at most the step that was under way.

- **Design**:
  - [1. Gotato through its public API only](../DESIGNS.md#1-gotato-through-its-public-api-only)

**Stories** (1):

- The person quits Gotato Desktop in the middle of a day, to find every conversation as it was the next morning.

---

## F2.5: Idle Sessions leave memory

A Session that waits holds no process. After it has been idle for a set time it leaves memory, and Gotato's default for that time is 60 minutes. Opening it loads it from disk again. The person does nothing for either step and cannot force one.

- **Stance**: [Who frees the memory of a finished conversation?](../PHILOSOPHY.md#who-frees-the-memory-of-a-finished-conversation)
- **Design**:
  - [5. Keeping and holding are apart](../DESIGNS.md#5-keeping-and-holding-are-apart)

**Stories** (1):

- The person leaves twenty conversations open for a week, to return to any of them without first tidying up.

---

## F2.6: Many Sessions at once

Several Sessions work at the same time, each on its own Run. They share one process and one connection to each MCP server, so one more Session adds a goroutine and no process. The person switches between them while they work, and none waits for another.

- **Stance**: [Is a harness an app or a service?](../PHILOSOPHY.md#is-a-harness-an-app-or-a-service)
- **Design**:
  - [6. One more Session costs a goroutine](../DESIGNS.md#6-one-more-session-costs-a-goroutine)

**Stories** (1):

- The person sets three Agents to three parts of a job, to have all three done in the time of one.

---

## F2.7: A quick Session for a small job

The person starts a new Session for a small job in one step, such as reading a log or checking a claim. It carries a small Context of its own and leaves the conversation the person was in untouched. How it is started and what it takes from that conversation are not decided yet.

- **Stance**: [Is a harness an app or a service?](../PHILOSOPHY.md#is-a-harness-an-app-or-a-service)
- **Design**:
  - [6. One more Session costs a goroutine](../DESIGNS.md#6-one-more-session-costs-a-goroutine)

**Stories** (1):

- The person hands a side question to a fresh Agent, to keep their main conversation on its subject.

