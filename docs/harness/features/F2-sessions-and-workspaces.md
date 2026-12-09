# F2: Sessions and Workspaces

```text
F2: Sessions and Workspaces
├── F2.1: Workspaces — project scope for configuration
├── F2.3: Session lifecycle, Detach, and zero-downtime upgrade — SSE after_seq resume & two Daemons side by side
├── F2.4: Local storage and crash recording — durable Record with honest SIGKILL interruption capture
├── F2.5: Idle Sessions leave memory — eviction when the prompt cache ends & lease-based Daemon exit
├── F2.6: Many Sessions at once — concurrent goroutines sharing Sandbox, MCP Pool, and Orchestration
├── F2.8: Self-reporting sessions — code objective state plus agent semantic Title/Status/Progress
├── F2.9: Multi-agent orchestration — flat-Session sub-agents, cross-session messaging, and Notice wakeups
├── F2.10: Go back to an earlier message — the same Session goes on from before it, also past a compaction
├── F2.11: Undo what the Agent changed — the files of a folder as they were before a Run
├── F2.12: Fork a conversation — a second Session with a copy of the history, from before a message
├── F2.13: Files handed over with a message — each named by a mark in the text, and opened by the model from its path
├── F2.14: Named Workspaces — several folders bound together, with rules, skills and plugins that every conversation in it carries
└── F2.16: Search the conversations — the titles, and what the person and the Agent said in each conversation
```

A Session is one conversation running inside the Harness Daemon. This group covers Client–Daemon Detach/Reattach and zero-downtime upgrades, automatic memory and lease management, multi-agent coordination over flat Gotato Sessions, and the split between deterministic code state and Agent-reported semantic intent ([Architecture](../specs/ARCHITECTURE.md)). The list of conversations and the quick Session are the window's, in [F2: Sessions and Workspaces](../../../apps/desktop/features/F2-sessions-and-workspaces.md).

---

## F2.1: Workspaces

A Workspace identifies a project directory scope for configuration layers (`Global`, `Workspace`, `Folder`) and Sandbox execution boundaries. On a desk it is a local folder.

**Stories** (1):

- A conversation carries project rules, skills, and execution directory scope cleanly.

---

## F2.3: Session lifecycle, Detach, and zero-downtime upgrade

A Client speaks HTTP + JSON + SSE (`after_seq` resumable streams) to the Daemon. On a desk the Daemon listens on a per-PID Unix domain socket (`~/.gotato/run/daemon-<pid>.sock`) and is started automatically by `cmd/gotato-desktop`.

- **Detach and Reattach:** Closing, restarting, or crashing a Client drops only its stream; active Runs and sub-agents continue inside the Daemon, and reopening reattaches via `after_seq` without duplicate or lost Events.
- **Zero-downtime local upgrade:** The upgraded program starts a Daemon of its own build, which takes new and idle Sessions, and the old Daemon finishes the Runs it has, however long they take, and ends with its last lease. A Client talks to its own Daemon alone: a request for a Session that runs in the other one is forwarded there.
- **Two Daemons side by side:** The same holds for the window beside the headless command. Through either Daemon a Client lists a Run of the other as running, reads its reply as it is written, sends it a message, stops it, and lists and stops its background tasks. When one Daemon is killed, the other ends its Run as interrupted.

Built on 2026-12-08, as the maintainer chose that day, and played with `claude-haiku-5-5` on two builds of the headless command: a message sent through the new Daemon changed the story the old one was writing, the conversation then went on in the new one, and both Daemons were gone 40 seconds later. A test does the same with the window drawn offscreen. 2 limits remain:

- A Run goes on with the old code until it ends, and a background task that nobody stops keeps the old Daemon.
- A Daemon looks at the others once a second, so the window lists a conversation that another Daemon created, renamed or deleted, with no Run of a second or more, only when it next reads the list.

- **Stance**: [1. Is a harness an app or a service cluster?](../PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Design**:
  - [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)
  - [3. Failures stop honestly](../DESIGNS.md#3-failures-stop-honestly)
- **Why**:
  - [005: Client–Daemon separation with single-binary self-spawn](../plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md)

**Stories** (2):

- The person restarts or upgrades the desktop app mid-Run without losing in-progress agent work.
- The person closes the laptop app window while long-running background commands settle cleanly in the Daemon.

---

## F2.4: Local storage and crash recording

Every Turn and Event persists to Gotato's disk file store as it happens (`store.Records`). A planned stop drains to Safe Points, and an upgrade leaves a Run to finish ([F2.3](#f23-session-lifecycle-detach-and-zero-downtime-upgrade)). If the Daemon suffers an unexpected `SIGKILL` or power loss mid-tool-call, the call stays interrupted: at the next load the runtime answers any dangling `ToolCallStarted` with a result stating that side effects are unknown, and recovery judgment is handed back to the model rather than performing speculative automatic tool replays ([decision 015](../plan/decisions/015-an-interrupted-call-is-left-to-the-model.md)).

- **Stance**: [3. What belongs to code, and what belongs to the model?](../PHILOSOPHY.md#3-what-belongs-to-code-and-what-belongs-to-the-model)
- **Design**:
  - [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)
  - [3. Failures stop honestly](../DESIGNS.md#3-failures-stop-honestly)

**Stories** (1):

- After a sudden crash during a shell edit, the Session resumes transparently with an accurate record of the interruption so the Agent inspects actual disk state before acting again.

---

## F2.5: Idle Sessions leave memory

Idle memory reclamation is automatic (`Set Aside`): once a Session has sat idle as long as its provider keeps the prompt cache, the Daemon drops all in-memory state (`0` goroutines, `0` retained RAM) while keeping its full Record whole on disk. Reopening it loads seamlessly from disk. The next request is built from the Record either way, so leaving memory costs nothing of the provider's prompt cache, which a test holds. The table shows the times; 5 minutes before its end, a conversation that grew by 20K tokens or more since its last compaction is compacted, so that its next message does not pay for the whole of it again.

| Models | Leaves memory after | Compacted at |
|---|---|---|
| Anthropic's | 60 idle minutes | 55 |
| OpenAI's from GPT-5.6 on, with a key or on a ChatGPT plan | 30 | 25 |
| any other | 60 | 55 |

The life of a plan's cache is not documented, and 30 minutes is the API's. A Daemon that ended, as it does half a minute after the window closes, compacts nothing: the next message of such a conversation then sends the whole of it with no cache.

At the process level, on a desk, the Daemon tracks active leases (connected UI Clients, running Runs or sub-agents, active background tasks, active remote listeners/schedulers) and exits cleanly down to `0 MB` after a short grace period once all leases expire.

- **Stance**: [2. Who manages memory, configuration, and lifecycle?](../PHILOSOPHY.md#2-who-manages-memory-configuration-and-lifecycle)
- **Design**:
  - [6. Memory follows idle time and leases, not manual cleanup](../DESIGNS.md#6-memory-follows-idle-time-and-leases-not-manual-cleanup)
- **Why**:
  - [005: Client–Daemon separation with single-binary self-spawn](../plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md)

**Stories** (2):

- The person leaves twenty conversations untouched after a workday; within the hour the Sessions are `Set Aside` onto disk, and once the window closes the Daemon exits to `0 MB`.
- Opening a week-old conversation reloads it invisibly from disk without searching archive bins.

---

## F2.6: Many Sessions at once

Concurrent Sessions and sub-agents run in parallel inside the Daemon's logical service cluster, sharing the Shared Sandbox execution layer, Shared MCP Pool, and Shared Orchestration layer. One more Session costs a goroutine and metadata rather than an OS process or duplicate MCP servers.

- **Stance**: [1. Is a harness an app or a service cluster?](../PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)

**Stories** (1):

- Three Agents run concurrently across independent subtasks in one project without spawning three MCP server trees.

---

## F2.8: Self-reporting sessions

Every Session combines an authoritative **Code State Machine** with sparse **Agent-reported Semantic State**:

- **Objective state (code-maintained, zero tokens):** `Lifecycle` (`created`, `idle`, `running`, `draining`, `set_aside`, `deleted` + `last_run_outcome`), live `Activity` (`idle`, `compacting`, `waiting_model`, `streaming_reply`, `running_tool`, `waiting_subagents`), resource ledger (`Changed files`, `Files`, loaded `Skills`, attached `MCP servers`, `Sub-agents`, `Background tasks`), and exact token/cache/cost/latency metrics.
- **Semantic state (agent-reported via `update_session`):** `Title` (concise task topic), `Status` (current intent), and `Progress` (`steps: [{label, state: pending|in_progress|done|blocked}]`, with counts/percentages computed by code). Simple Q&A turns skip calling `update_session`. A report counts once the tool accepted it, an empty list of steps clears the steps, code changes none of it when a Run fails or finishes, and the Agent is told when the person's own title is shown in place of the one it reported. A reported title is stored once its Run has ended, and as the Daemon closes when its stop ended the Run. After a kill it is stored from the Record's Messages when the Session is first read, and until then the list shows the title stored before.
- **The last Run in the list:** the list says of each Session how its last Run ended, when, and the start of its last reply, from the write that ended the Run. A Run cut by a kill is listed as interrupted once the Session is first read; until then the list says nothing of it.

- **Stance**: [3. What belongs to code, and what belongs to the model?](../PHILOSOPHY.md#3-what-belongs-to-code-and-what-belongs-to-the-model)
- **Design**:
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)
- **Why**:
  - [006: Microservice-cluster harness with RCU registry and shared layers](../plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md)

**Stories** (1):

- The UI shows accurate live file changes, elapsed timers, and semantic multi-step progress without wasting prompt tokens on deterministic bookkeeping.

---

## F2.9: Multi-agent orchestration

Parent Agents delegate parallel or isolated subtasks to sub-agents (`spawn_agent`, `send_message`, `read_agent`) managed by the Daemon's Shared Orchestration Layer:

- **Flat Runtime identity:** Main and Sub Sessions are identical `core.Session` instances; parent/child lineage, roles, and aggregation state live strictly in `Session.Metadata` ([DESIGNS.md → 7](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)).
- **Clean Context & asynchronous Notice wakeup:** Sub-agents launch with a clean isolated Context seeded by an explicit `brief` and references, share the Sandbox and MCP Pool, accept standard `Steer`/`Interrupt`/`Abort` controls, and wake their parent cleanly upon completion via Gotato `Notice`.
- **Or a fork of the parent:** a parameter of the call starts the sub-agent from the parent's history instead, which it reads in the parent's log and from its cache ([F2.2: Fork a Session](../../runtime/FEATURES.md#f22-fork-a-session)). The maintainer set this on 2026-12-08, apart from the fork a person makes, which copies the history.

- **Design**:
  - [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
- **Why**:
  - [006: Microservice-cluster harness with RCU registry and shared layers](../plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md)

**Stories** (1):

- A coordinator Session spawns three worker sub-agents with isolated contexts, gets notified asynchronously as each completes, and shows all sub-agent statuses in the Overview sidebar.

---

## F2.10: Go back to an earlier message

A person goes back to a message they sent earlier, changes its text and sends it again, and the conversation goes on from there. It stays the same Session: one Session can hold several branches, and a fork, which makes a second Session with the same history, is another thing ([F2.12: Fork a conversation](#f212-fork-a-conversation)). A prompt names the message it takes the place of, and nothing changes until it is sent. The runtime takes the Session back ([F2.7: Go back in a Session](../../runtime/FEATURES.md#f27-go-back-in-a-session)), so the model is sent what it was sent then, also when a compaction has closed that message since. Played with a real model on 2026-12-08: after a compaction and a further Run, the model knew what came before the message, knew nothing of what came after it, and found the file as the later Run had left it.

- The branch that was left stays in the Record, and what it cost still counts. `harness/timeline` gives a Client the messages that were sent in one another's place, and the conversation as it last stood with one of them.
- A prompt can go on from the end of such a branch. Played with a real model on 2026-12-08: in each of two branches it knew the code word it was told there and not the other, and read from a file the word the later branch had written.
- A title that is still the first line of the first message follows that message when it is replaced. One the person gave or the Agent reported stays.
- Only a message that started a Run can be gone back to or gone on from, not one that a Run took while it went, and not while a Run goes.
- When a tool was called after that point, the model is told that the conversation went back and that what the tools changed did not ([events and notices](../specs/events-and-notices.md)). A message stopped at once, changed and sent again leaves nothing of the first try in the Context.
- The files the Agent changed after that message stay as they are: going back changes the conversation, and it undoes no command. What takes a change of files back is [F2.11: Undo what the Agent changed](#f211-undo-what-the-agent-changed).

- **Design**:
  - [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)

**Stories** (1):

- The person sees that a message sent the Agent the wrong way, goes back to it, words it better and sends it again, with the first attempt still there to read.

---

## F2.11: Undo what the Agent changed

A person takes back what the Agent did to the files of a folder, such as a sorting that went wrong, and has them as they were. No dialog asks before a tool call, so a person needs a way back, and a person whose folder is in no Git repository has none today. The maintainer put it off on 2026-12-08, and the release of the window's 0.1 does not wait for it. Not built and not designed: the Record names the files a `write`, an `edit` or a command changed, and keeps nothing of what a file held before. [How a person undoes what the Agent changed](../plan/TODO.md#p2discussion-how-a-person-undoes-what-the-agent-changed) holds what is open.

- **Stance**: [4. Who stands between the Agent and a tool?](../PHILOSOPHY.md#4-who-stands-between-the-agent-and-a-tool)
- **Design**:
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)

**Stories** (2):

- The person asks for a downloads folder sorted, finds the result wrong, and takes the whole Run back.
- A developer lets the Agent change twenty files, dislikes the direction, and has the files as they were, with no commit made.

---

## F2.12: Fork a conversation

A person opens a second conversation from before a message they sent, and the first stays as it is: from then on they are two Sessions, and either can be deleted. `POST /daemon/v1/sessions/{id}/fork` makes it, with a copy of the history up to that message, or of the whole of it when no message is named. It rests on the runtime's clone ([F2.2: Fork a Session](../../runtime/FEATURES.md#f22-fork-a-session)). Played with a real model on 2026-12-08: the fork's first request read the history from the prompt cache, and its model found the file that the first conversation had made after that message.

- The first conversation's Run goes on while it is forked. Only a fork of the whole history waits for its end.
- Both work in the same folder, and nothing keeps their changes to its files apart.
- When a tool was called after that message, the fork's model gets the notice of a conversation that went back: what the tools changed was not changed back ([events and notices](../specs/events-and-notices.md)).
- Its title is the first one's with "(fork)" after it. A fork from before the first message is empty, and takes its title from what is sent in it, unless the person had named the first.
- The Scratchpad and the background tasks stay with the first conversation.

- **Design**:
  - [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)

**Stories** (1):

- The person tries a second way from the middle of a long conversation, keeps both to compare, and deletes the one they do not need.

---

## F2.13: Files handed over with a message

A person hands over files with a message, such as a screenshot, a PDF or a folder, and the text says which is which: a mark such as `[Image #1]`, `[File #2]` or `[Folder #3]` stands where the person put the file. The message ends with one line for each file, its mark, its path and what it is, such as "PNG image, 1280×800 pixels". The model opens the file by that path, an image with `view` ([F3.7: View an image](F3-tools.md#f37-view-an-image)), and nothing of the file is in the message itself, as the maintainer chose on 2026-12-08.

- A file with no path, such as an image from the clipboard, travels in the request, and the Daemon keeps it in its data folder, `attachments/<Session ID>`. It is kept for as long as the conversation or a fork of it is.
- Any other file stays where it is. One that was moved or deleted since is gone for the model too.
- A request holds at most 64 MiB, pasted images included.
- The headless command has no flag for a file: a prompt there names a path.

Played with `claude-haiku-5-5` on 2026-12-08: in 3 of 3 runs the model opened two pasted images and a text file named in one sentence and told them apart, and it gave the first image's path two messages later. A bank statement, a receipt and a lease were handed over through the window the same day, and the model found the rent that was paid twice.

- **Design**:
  - [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)

**Stories** (1):

- The person pastes a screenshot into the middle of a sentence, drops a lease after it, and asks whether the two agree.

---

## F2.14: Named Workspaces

A person makes a Workspace, names it, binds the folders of the work to it, and gives it rules (an `AGENTS.md`), skills and plugins. A conversation belongs to the Workspace and to no one folder of it: it is started in none, works in all of them, and carries what the Workspace was given. Its settings are plain files, as the rest of the configuration is, so the Agent reads and changes them with the tools it has, and the person in the window. It stands beside the plain folder and does not replace it: a conversation started in no named Workspace takes its rules and skills from its folder ([F2.1: Workspaces](#f21-workspaces)).

- **Where it is**: a folder of its own under `~/.config/gotato/workspaces`, with `workspace.json` (its name and folders), `AGENTS.md` and `.gotato/skills`. A rename leaves the folder's name as it is.
- **What a conversation carries**: the Global rules, the Workspace's, then those of each bound folder; of two skills of one name, the bound folder's, then the Workspace's.
- **Where it works**: the instruction names the bound folders, and says which is not there now, such as one on a disk that is not plugged in. With none bound, a file for the person goes into their home folder. The files a command changed are found in every bound folder.
- **Who changes it**: the person through a Client, and the Agent in the files when the person asks. A change of the rules by the person is refused when the Agent changed them meanwhile, so neither writes over the other.
- **Removing it** deletes no file, and its conversations go on without the bound folders.

Plugins come with the extensions, and what a person sees of a change the Agent made to the settings is the window's. Tried on 2026-12-09 with `claude-haiku-5-5` in one conversation of 4 messages: it moved a file between two bound folders that the person named in plain words, wrote a new one into them, bound a third when asked and read from it at the next message, and left no file beside the settings.

- **Why**:
  - [019: A named Workspace is a small folder that names others](../plan/decisions/019-a-named-workspace-is-a-small-folder-that-names-others.md)

**Stories** (1):

- The person binds the folder of receipts and the downloads to a Workspace for their taxes, and one conversation works in both by the same rules.

---

## F2.16: Search the conversations

A person finds an old conversation by what was said in it, as the maintainer chose on 2026-12-09: `GET /daemon/v1/search?q=` answers with the conversations whose title or text holds the words, matched as they are typed with no regard to case, most recently updated first. The text is what the person and the Agent said, the messages and the replies as a Client shows them; a tool's output, a thought and a notice are not searched. Each conversation found says how many times its text holds the words, and gives the sentence of each of its first 3 messages or replies that do, with the ID a Client's timeline gives that message and who said it, so that a Client opens the conversation there. `by=person` or `by=agent` looks only in what the person or the Agent said, and then a title alone finds nothing.

- **What it reads**: the list's conversations, the 500 updated last. A conversation is read as a Client folds its Events, so its version that stands is searched and the one a person went back from is not.
- **How fast**: the Daemon keeps the text it read until the conversation is updated. Over 100 conversations of 5 messages each, the first search took 106 ms and the next ones 8 ms, measured on 2026-12-09 with a fake model.
- **Not yet**: words apart from each other, such as "refund May", are not found unless they stand together. The text to search is to be a table of the store once the Record moves to SQLite, as [When the file store gives way to SQLite](../plan/TODO.md#p2discussion-when-the-file-store-gives-way-to-sqlite) has it.

- **Design**:
  - [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)

**Stories** (1):

- The person remembers that a refund came up weeks ago, types the word, and opens the conversation at the sentence that names it.
