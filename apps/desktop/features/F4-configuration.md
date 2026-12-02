# F4: Configuration

```text
F4: Configuration
├── F4.1: Model and provider — which model answers (and inline Composer switching)
├── F4.2: Skills — instructions the model loads when it needs them (load_skill)
├── F4.3: Rules — instructions every request carries
├── F4.4: Layers — Global, Workspace and Folder
├── F4.5: RCU hot reload at the next Run — atomic snapshot swap with connection draining
└── F4.6: Settings view — clean panel for provider, config layers, and shared MCP status
```

The configuration is plain files on disk plus environment defaults: which models answer, which skills and rules apply, and which MCP servers connect. The person edits files directly; the Daemon's RCU `Service Registry` compares the files when a Run is admitted, with no reload command and no watcher.

---

## F4.1: Model and provider

A catalog supplies the facts of each provider and model, and two plain files hold the person's choices ([decision 010](../plan/decisions/010-a-catalog-supplies-the-models-and-plain-files-hold-the-choices.md)). The catalog (a copy of the open one at models.dev, built into the app and refreshed on demand) names each model's wire, endpoint, context window, efforts and rates. A provider is connected when its key is in `~/.config/gotato/env` or in the environment, under the provider's own variable (`ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`). `~/.config/gotato/models.json` names the default model and effort, the models the selector shows, and any provider the catalog lacks. A person, the Settings view or an agent writes these files, and the Daemon reads them again each time it needs them. The person switches model or reasoning effort from the inline `ModelSelector` inside the floating Composer footer (`S1`–`S4`, `S5`) for the next Run.

- **Design**:
  - [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)
  - [2. Configuration changes only between Runs](../DESIGNS.md#2-configuration-changes-only-between-runs)

**Stories** (1):

- The person selects a lighter model for a quick question in the Composer footer without disrupting an active Run's prefix.

---

## F4.2: Skills

A skill is a `SKILL.md` file holding instructions for a specialized workflow. The Daemon's `Service Registry` discovers skill summaries in the active `CatalogSnapshot` and lets the Agent load the full body on demand via `load_skill`, keeping inactive instructions out of Context until needed (`Loaded skills` in the Overview sidebar).

- **Design**:
  - [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)

**Stories** (1):

- The person defines twenty domain skills, and any conversation only pays prompt tokens for the one skill the task actually triggers.

---

## F4.3: Rules

A rule file holds instructions carried in the system prefix for matching requests.

- **Design**:
  - [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)

**Stories** (1):

- The person states house style and repository constraints once, so every Run carries them automatically.

---

## F4.4: Layers

The configuration has 3 layers:

- **Global**: applies across every project scope.
- **Workspace**: applies to one project directory.
- **Folder**: applies to a specific subdirectory within a Workspace.

Rules add up, Global first and Workspace after; a Workspace skill replaces a Global skill of the same name; and a Folder's `AGENTS.md` is listed in the instruction for the model to read before it works there. The person's files are in `~/.config/gotato`, and what the Daemon and the window write is in `~/.gotato` ([decision 014](../plan/decisions/014-the-configuration-adds-up-by-layer-and-is-compared-when-a-run-is-admitted.md)).

**Stories** (1):

- One repository carries project-specific rules and skills without leaking into unrelated folders.

---

## F4.5: RCU hot reload at the next Run

The `Service Registry` maintains the compiled rules, skills, and MCP server catalog as an immutable `CatalogSnapshot` published via `atomic.Pointer[CatalogSnapshot]`.

- Every active Run calls `Acquire()` at admission, pinning its snapshot from start to settle so provider prompt caches and in-flight MCP tool handles never break mid-Run.
- When a Run is admitted and the files on disk have changed, the Daemon builds a new snapshot by diffing against the current one, reuses unchanged MCP connections, atomically swaps the pointer for subsequent Runs, and closes retired MCP clients (`Connection Draining`) only after the old snapshot's reference count drops to zero.

- **Stance**: [2. Who manages memory, configuration, and lifecycle?](../PHILOSOPHY.md#2-who-manages-memory-configuration-and-lifecycle)
- **Design**:
  - [2. Configuration changes only between Runs](../DESIGNS.md#2-configuration-changes-only-between-runs)
- **Why**:
  - [006: Microservice-cluster harness with RCU registry and shared layers](../plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md)

**Stories** (1):

- The person edits a skill or MCP entry while a long Run is active: the active Run finishes cleanly without losing cache or breaking connections, and the very next prompt picks up the update automatically.

---

## F4.6: Settings view

Anchored to the bottom-left `⚙ Settings` trigger or `⌘,` ([UIUX.md → Settings and Config Pages](../specs/UIUX.md#settings-and-config-pages-s6)), this two-column view renders 6 config pages backed strictly by disk files and live RCU snapshots: `Models & Providers`, `Rules & Instructions`, `Skills (SKILL.md)`, `MCP Servers & Resources` (with live connection and RCU drain counts), `Daemon & Storage` (PID, Unix socket, leases, `30m` `Set Aside` threshold, graceful restart), and `Appearance & Shortcuts`.

**Stories** (1):

- The person checks which rules and MCP servers are connected and jumps straight to the config folder on disk to edit them.
