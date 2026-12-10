# F2: Sessions and Workspaces

```text
F2: Sessions and Workspaces
├── F2.2: Session list — conversations by folder or by date, each a card that says what it does
├── F2.7: A quick Session for a small job — started in one step
├── F2.15: Workspaces in the window — a named Workspace in the sidebar, and a view that manages it
└── F2.17: Search in the window — a conversation found by its title or by what was said in it, and opened there
```

A Session is one conversation running inside the Harness Daemon. This group covers conversation navigation in the window ([UI/UX spec](../specs/UIUX.md)). What the Daemon does with a Session is the harness's, in [F2: Sessions and Workspaces](../../../docs/harness/features/F2-sessions-and-workspaces.md).

---

## F2.2: Session list

The left sidebar lists the conversations, grouped by the folder they work in, each as a card with its title and age. The card of a running conversation says what it does now and how many of its steps are done, also when the person never opened it. One that finished or failed says what it came to, in a color of its own, until the person looks at it or 7 days passed; there is nothing to mark as done. A folded group says so for the conversations in it, each state in its mark. The cards have three sizes and open on the fullest. Selecting any conversation attaches the center reading column; if that Session was `Set Aside`, the Daemon loads its Record transparently from disk. A panel groups them by date or not at all instead, sorts them, and hides those that do not run or are older than 7 or 30 days. What is open is in [TODO.md](../plan/TODO.md#p2discussion-how-the-left-sidebar-shows-the-folders).

Since 2026-12-10 the sidebar has three more parts, as the maintainer asked:

- **Pinned:** `Pin` in a conversation's menu moves its card to a group at the top, where it shows once with the name of its folder, and `Unpin` sends it back. The group orders itself by what the cards say, and holds its order while the pointer moves over the list. A pin is the window's, kept in `~/.gotato/window.json`; deleting the conversation ends it, and a pinned conversation the Daemon no longer lists, since it lists the newest 500, shows nowhere until it is listed again.
- **Shrink to fit:** the size chosen is the largest the cards get, and while the conversations do not fit the cards step down by themselves, the idle ones first, and step up again with room to spare after 30 seconds. The pinned cards shrink last. It is on at first and the panel turns it off. A list too long for the smallest size, which every longer history is when its groups are open, is drawn at the smallest and scrolls.
- **Days that fold:** grouped by date, today and yesterday are open and an older day is one line of what goes on in it.

The card says of a conversation what the Daemon says of its Session, and the window adds one fact of its own, which results the person looked at. The table shows where each thing a card says comes from.

| The card says | From |
|---|---|
| That it runs | the Daemon's list of Sessions, or the Events of a conversation the window follows, once they start a Run the list does not name yet |
| What it does and the step it is at | the Events of the Run, which the window follows for every Session the list says runs |
| That it is done or failed, and what it came to | how the last Run ended and what it answered, in the list; for a Run that completed, the Events of a conversation the window follows, as soon as they end it |
| Nothing new, for a Run the person stopped | the same, when the Run ended as canceled |
| That background tasks run | the Daemon's list of tasks |
| Its age | when its Run started while it runs, else the Session's last change |

The list and the Events reach the window apart, the Events first. A card takes from them that a Run started and what a Run that completed came to, so that it says what the conversation beside it shows in the same moment; why a Run failed stays the list's to say. A test in the window plays the Events ahead of the list.

End-to-end tests on a real Daemon follow a card from a Run that goes to its result, to a failure and to a stop, each time against what the Daemon lists. The tasks on a card are tested in the window alone, and a Run that a dead Daemon left is said as `Interrupted.` by a test of the words alone. All of it is drawn offscreen alone; no person has pinned a card or watched the cards shrink on a lit screen.

**Stories** (1):

- The person looks over open conversations, switches between concurrent tasks, or returns to a week-old thread with one click.

---

## F2.7: A quick Session for a small job

The person opens a lightweight launcher (`⌘K`, `S5` in `UIUX.md`) to start an isolated small-context Session in one step for a quick check or question, leaving the active conversation untouched. Exact launcher surface and result-return options stay open in [TODO.md](../plan/TODO.md#p2discussion-how-a-quick-session-for-a-small-job-starts).

- **Stance**: [1. Is a harness an app or a service cluster?](../../../docs/harness/PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Design**:
  - [4. Everything is a shared service](../../../docs/harness/DESIGNS.md#4-everything-is-a-shared-service)

**Stories** (1):

- The person hands a side question to a fresh Agent without polluting their main conversation's Context.

---

## F2.15: Workspaces in the window

A named Workspace binds the folders of a piece of work and gives its conversations rules and skills ([F2.14: Named Workspaces](../../../docs/harness/features/F2-sessions-and-workspaces.md#f214-named-workspaces)). It heads its conversations in the left sidebar, over the plain folders. A click on its name opens the view that manages it: the name, the folders, the rules as a field that saves by itself, and the skills. The Agent changes the same settings when the person asks, and the view follows. When both change the rules at once, the person chooses which text stays. A new conversation picks its Workspace or folder under the composer, which is also where a Workspace is made. The window says nothing of the files the settings are kept in.

**Stories** (1):

- The person makes a Workspace for their taxes out of two folders, writes three rules, and starts every conversation about it there.

---

## F2.17: Search in the window

A person finds an old conversation by its title or by what they or the Agent said in it, as the maintainer chose on 2026-12-09 ([F2.16: Search the conversations](../../../docs/harness/features/F2-sessions-and-workspaces.md#f216-search-the-conversations)). `Search`, under `New conversation` in the left sidebar, or Shift+Command+F opens it in the conversation's place, which the maintainer chose that day over the sidebar and a panel over the window. It lists each conversation found with its title, its age, its folder or Workspace and the sentences that hold the words, which are marked. A click on a sentence opens the conversation at that match, with its find field holding the words. The search keeps its words and what it found, so a click on `Search` goes back to them to open the next one. It asks the Daemon 200 ms after the last key. Each row says what it is with an icon: a conversation, a sentence of the person or of the Agent, a Workspace or a folder.

Four buttons under the field sort and filter what was found, as the maintainer chose on 2026-12-09 over a panel behind one button and a column beside the list, since each says what it is set to:

| Button | Choices | Done by |
|---|---|---|
| Sort by | Recent, Most matches, Created | the window |
| Updated | Any time, Past week, Past month | the window |
| Said by | Anyone, You, Agent | the Daemon, which looks again |
| Where | All places, then each Workspace and folder of what was found, with how many | the window |

A button set otherwise than at first is filled, and the line under the field says how many conversations the filters hide. The choices stay with the words for as long as the window is open.

A test plays it on a real Daemon with a fake model: the sentence of a reply found in a new window opens the conversation at that reply. No person has used it on a lit screen.

**Stories** (2):

- The person types a word they remember, opens the first conversation found at its sentence, sees it is not the one, and goes back to the list to open the next.
- The person remembers the Agent named a price last week, chooses Agent and Past week, and finds the one sentence among many.
