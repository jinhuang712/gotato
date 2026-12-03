# F2: Sessions and Workspaces

```text
F2: Sessions, Client–Daemon, and Multi-Agent
├── F2.2: Session list — conversation-only sidebar list with live lifecycle & activity indicators
└── F2.7: A quick Session for a small job — started in one step
```

A Session is one conversation running inside the Harness Daemon. This group covers conversation navigation in the window ([UI/UX spec](../specs/UIUX.md)). What the Daemon does with a Session is the harness's, in [F2: Sessions and Workspaces](../../../docs/harness/features/F2-sessions-and-workspaces.md).

---

## F2.2: Session list

The left sidebar presents a flat conversation-only list showing each Session's title (refined by Agent semantic `Title`), relative timestamp (`now`, `12m`, `2h`), and live objective indicator (`●` running). Selecting any conversation attaches the center reading column; if that Session was `Set Aside`, the Daemon loads its Record transparently from disk. Until [CP9: Sessions and folders](../plan/ROADMAP.md#cp9-sessions-and-folders), navigation stays strictly **conversation-only** in the left sidebar; how a person picks and switches the folder they work in is open in [TODO.md](../plan/TODO.md#p2discussion-what-a-workspace-is-and-how-the-left-sidebar-shows-it).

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
