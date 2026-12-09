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

The left sidebar lists the conversations, grouped by the folder they work in, each as a card with its title and age. The card of a running conversation says what it does now and how many of its steps are done, also when the person never opened it. One that finished or failed says what it came to, in a color of its own, until the person looks at it or 7 days passed; there is nothing to mark as done. A folded group says so for the conversations in it. The cards have three sizes. Selecting any conversation attaches the center reading column; if that Session was `Set Aside`, the Daemon loads its Record transparently from disk. A panel groups them by date or not at all instead, sorts them, and hides those that do not run or are older than 7 or 30 days. What is open is in [TODO.md](../plan/TODO.md#p2discussion-how-the-left-sidebar-shows-the-folders).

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

A person finds an old conversation by its title or by what they or the Agent said in it, as the maintainer chose on 2026-12-09 ([F2.16: Search the conversations](../../../docs/harness/features/F2-sessions-and-workspaces.md#f216-search-the-conversations)). `Search`, under `New conversation` in the left sidebar, or Shift+Command+F opens it in the conversation's place, which the maintainer chose that day over the sidebar and a panel over the window. It lists each conversation found with its title, its age, its folder or Workspace and the sentences that hold the words, which are marked. A click on a sentence opens the conversation at that match, with its find field holding the words. The search keeps its words and what it found, so a click on `Search` goes back to them to open the next one. It asks the Daemon 200 ms after the last key.

A test plays it on a real Daemon with a fake model: the sentence of a reply found in a new window opens the conversation at that reply. No person has used it on a lit screen.

**Stories** (1):

- The person types a word they remember, opens the first conversation found at its sentence, sees it is not the one, and goes back to the list to open the next.
