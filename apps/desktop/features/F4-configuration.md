# F4: Configuration

```
F4: Configuration
├── F4.1: Model and provider — which model answers
├── F4.2: Skills — instructions the model loads when it needs them
├── F4.3: Rules — instructions every request carries
├── F4.4: Layers — Global, Workspace and Folder
└── F4.5: Changes at the next Run — with no reload
```

The configuration is files on disk: which model answers, which skills and rules apply and which MCP servers are connected. The person changes a file, and Gotato Desktop picks the change up by itself.

---

## F4.1: Model and provider

The person names an endpoint, a key and a model. Any provider that speaks a wire API Gotato supports works through this configuration alone.

- **Design**:
  - [1. Gotato through its public API only](../DESIGNS.md#1-gotato-through-its-public-api-only)

**Stories** (1):

- The person points Gotato Desktop at the provider they pay for, to use the model they trust.

---

## F4.2: Skills

A skill is a `SKILL.md` file with instructions for one kind of task. Gotato Desktop finds the skills in the configured places and tells the model which exist. The model loads the body of a skill only when a task calls for it.

- **Design**:
  - [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)

**Stories** (1):

- The person writes down how releases are cut, to have the Agent follow it whenever a release comes up.

---

## F4.3: Rules

A rule file holds instructions that every request of a Session carries.

- **Design**:
  - [3. The harness has no window](../DESIGNS.md#3-the-harness-has-no-window)

**Stories** (1):

- The person states how they want replies written, to stop repeating it in every conversation.

---

## F4.4: Layers

The configuration has 3 layers:

- **Global**: It holds for every Workspace.
- **Workspace**: It holds for one Workspace.
- **Folder**: It holds for one directory inside a Workspace.

How two layers that disagree combine is not decided yet.

**Stories** (1):

- The person gives one project its own skills, to keep them out of every other project.

---

## F4.5: Changes at the next Run

A changed skill, rule or MCP server counts from the next Run. The person runs no reload command and restarts no Session. A Run that is under way keeps the configuration it started with.

- **Stance**: [What does a change of configuration ask of the person?](../PHILOSOPHY.md#what-does-a-change-of-configuration-ask-of-the-person)
- **Design**:
  - [4. Configuration changes between Runs](../DESIGNS.md#4-configuration-changes-between-runs)

**Stories** (1):

- The person edits a skill while a conversation is open, to have the next request follow the new text.
