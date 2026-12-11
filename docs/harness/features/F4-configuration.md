# F4: Configuration

```text
F4: Configuration
├── F4.1: Model and provider — which model answers
├── F4.2: Skills — instructions the model loads when it needs them (load_skill)
├── F4.3: Rules — instructions every request carries
├── F4.4: Layers — Global, Workspace and Folder
├── F4.5: RCU hot reload at the next Run — atomic snapshot swap with connection draining
└── F4.7: A suggested size to compact at — the best balance of cost and compactions for the person's own work
```

The configuration is plain files on disk plus environment defaults: which models answer, which skills and rules apply, which services a web search asks ([F3.12: Search and read the web](F3-tools.md#f312-search-and-read-the-web)), and which MCP servers connect. The person edits files directly; the Daemon's RCU `Service Registry` compares the files when a Run is admitted, with no reload command and no watcher. The view that shows it is the window's, in [F4: Configuration](../../../apps/desktop/features/F4-configuration.md).

---

## F4.1: Model and provider

A catalog supplies the facts of each provider and model, and two plain files hold the person's choices ([decision 010](../plan/decisions/010-a-catalog-supplies-the-models-and-plain-files-hold-the-choices.md)). The catalog (a copy of the open one at models.dev, built into the app and refreshed on demand) names each model's wire, endpoint, context window, efforts and rates, whether it takes images, for Anthropic's and OpenAI's models how long the prompt cache is kept, and for Anthropic's models the largest image it reads in full, whether the provider binds a reply's reasoning to the request it was written under, whether the model takes a system message in the middle of a conversation, and whether it writes notes for the person between its tool calls. A provider is connected when its key is in `~/.config/gotato/env` or in the environment, under the provider's own variable (`ANTHROPIC_API_KEY`, `DEEPSEEK_API_KEY`). A person with a ChatGPT Plus or Pro plan and no key signs in with ChatGPT instead: the plan is the provider `chatgpt`, whose tokens are kept in `~/.config/gotato/chatgpt.json` and renewed when a Run needs them, and whose cost reads at the API's rates of the OpenAI model of the same name though the plan pays, so it compares with a key's, unless the person's organization refuses its plan to open-source apps. A plan reads little of its prompts from the cache, which no field of the request changes: on 2026-12-04 the same request of 5,738 tokens, sent 3 times 5 seconds apart on each of 4 of the plan's models, read none from the cache with `prompt_cache_key` or without it, and the plan refused `prompt_cache_options`. The sign-in is OpenAI's for open-source apps that run on the person's machine, and not the route of the Codex CLI to `chatgpt.com/backend-api`, which OpenAI's documents rule out for this use; the harness opens no browser, and a Client shows the address to open. A person, a Client or an agent writes these files, and the Daemon reads them again each time it needs them, so a key or a fact written while it runs counts at the next Run, also for a model already in use. A model or a reasoning effort chosen for a Session counts at its next Run. A change of model is told to the new model once, in a notice the Record keeps, which names the model that wrote the replies above it; a Session that has not run yet is told nothing.

`~/.config/gotato/models.json` names the default model and effort, the models the selector shows, and any provider the catalog lacks. A provider named there lays its facts over the catalog's provider of the same ID. One the catalog lacks has only the facts the file states: it takes none from the catalog's model of the same name, since a gateway's model of that name need not be the same model. The table shows every key the file states. Any other key, such as a fact misspelled, is named among the problems that the Settings view and the headless command show, and the rest of the file still counts.

| Of | Key | States |
|---|---|---|
| the file | `default` | the `model`, as `<provider>/<model>`, and the `effort` of a new conversation |
| | `show` | the models the selector offers; none offers the 4 newest of each connected provider |
| | `providers` | the providers, by ID |
| | `soft_ceiling_tokens` | the size past which a conversation is compacted when a Run ends, by `<provider>/<model>`; a model it does not name has the start of its price tier, or 400,000, and a negative size turns it off ([F4.7: A suggested size to compact at](#f47-a-suggested-size-to-compact-at)) |
| a provider | `name` | its name |
| | `wire` | `anthropic-messages`, `openai-responses`, `openai-chat-completions` or `google-gemini` |
| | `endpoint` | the complete URL its requests are posted to |
| | `key`, `env` | the variable that holds its key, and further ones to try |
| | `models` | its models, by ID |
| a model | `name`, `released` | its name, and the day it came out, which orders the newest first |
| | `window`, `output` | its context window and its longest reply, in tokens |
| | `efforts` | the efforts it takes, least first |
| | `rates` | its prices in dollars per million tokens: `input`, `cache_read`, `cache_write` and `output`, and under `tiers` the same past a prompt of `above_tokens` |
| | `inputs` | what it takes: `["text", "image"]` for a model that takes images |
| | `image_edge_pixels`, `image_pixels` | the longest edge and the most pixels of an image it reads in full |
| | `thinking_binding` | `true` when its provider refuses a reply's reasoning that comes back under another request than it was written under; a provider that does and states no such fact refuses each request after a compaction, and the Run that fails says so in the provider's words |
| | `mid_system` | `true` when it takes a system message in the middle of a conversation, which a notice is then sent as on the Anthropic wire |
| | `progress_notes` | `true` when it writes notes for the person between its tool calls, apart from its text, which the Anthropic wire then asks for |
| | `cache_minutes` | how long its provider keeps the prompt cache: on the Anthropic wire, 60 or more asks for the one-hour cache |
| | `wire`, `endpoint` | its own, where they differ from its provider's |

- **Design**:
  - [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)
  - [2. Configuration changes only between Runs](../DESIGNS.md#2-configuration-changes-only-between-runs)

**Stories** (1):

- The person selects a lighter model for a quick question without disrupting an active Run's prefix.

---

## F4.2: Skills

A skill is a `SKILL.md` file holding instructions for a specialized workflow. The Daemon's `Service Registry` discovers skill summaries in the active `CatalogSnapshot` and lets the Agent load the full body on demand via `load_skill`, keeping inactive instructions out of Context until needed.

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

- The person states the constraints of their work once, such as the tone of a report or the rules of a repository, so every Run carries them automatically.

---

## F4.4: Layers

The configuration has 3 layers:

- **Global**: applies to every folder.
- **Workspace**: applies to one folder of work, such as a project or a folder of documents, or to a named Workspace of several.
- **Folder**: applies to a specific subdirectory within a Workspace, or to a folder that a named Workspace binds, whose rules and skills its conversations carry ([F2.14: Named Workspaces](F2-sessions-and-workspaces.md#f214-named-workspaces)).

Rules add up, Global first and Workspace after; a Workspace skill replaces a Global skill of the same name; and a Folder's `AGENTS.md` is listed in the instruction for the model to read before it works there. On a desk, the person's files are in `~/.config/gotato`, and what the Daemon and its Clients write is in `~/.gotato` ([decision 014](../plan/decisions/014-the-configuration-adds-up-by-layer-and-is-compared-when-a-run-is-admitted.md)).

**Stories** (1):

- One folder of work, such as a repository or a folder of contracts, carries its own rules and skills without leaking into unrelated folders.

---

## F4.5: RCU hot reload at the next Run

The `Service Registry` maintains the compiled rules, skills, and MCP server catalog as an immutable `CatalogSnapshot` published via `atomic.Pointer[CatalogSnapshot]`.

- Every active Run calls `Acquire()` at admission, pinning its snapshot from start to settle so provider prompt caches and in-flight MCP tool handles never break mid-Run.
- When a Run is admitted and the files on disk have changed, the Daemon builds a new snapshot by diffing against the current one and atomically swaps the pointer for subsequent Runs.
- The MCP servers are kept beside the snapshot, by the pool of [F3.5: MCP servers](F3-tools.md#f35-mcp-servers), which a Run pins in the same step: an unchanged server keeps its connection, and one that changed closes (`Connection Draining`) only once no Run holds it.
- A rule file that changed since the conversation's last Run, and a skill that changed after the model loaded it, are told to the model in a notice ([specs/events-and-notices.md](../specs/events-and-notices.md#notices)). Tried on 2026-12-08 with `claude-haiku-5-5`: without the notice it followed the earlier text of a changed skill in 5 of 5 conversations, and with it the new text in 5 of 5. It followed a changed rule either way; without the notice it called its earlier replies wrong in 5 of 5, and with it in 1 of 10.

- **Stance**: [2. Who manages memory, configuration, and lifecycle?](../PHILOSOPHY.md#2-who-manages-memory-configuration-and-lifecycle)
- **Design**:
  - [2. Configuration changes only between Runs](../DESIGNS.md#2-configuration-changes-only-between-runs)
- **Why**:
  - [006: Microservice-cluster harness with RCU registry and shared layers](../plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md)

**Stories** (1):

- The person edits a skill or MCP entry while a long Run is active: the active Run finishes cleanly without losing cache or breaking connections, and the very next prompt picks up the update automatically.

---

## F4.7: A suggested size to compact at

A lower soft ceiling makes each request cheaper and compactions more frequent, and each compaction makes the model read some files again. For each model it offers, the Daemon works out the size that best balances the two for the person's own work, and a Client suggests it. Nobody is asked for a number.

1. It reads the stored Events of the newest 500 conversations, apart from the short ones, and keeps counts alone, none of the text.
2. It measures what a compaction makes the model read again: the tool results on files and pages the model had seen before, in the 20 requests after a compaction, beyond the usual.
3. It plays the person's requests again at each size, with the model's prices, its prompt cache and the runtime's own way to compact, the request that writes the Recap with it.
4. Between the size in force and the cheapest one, it takes the size that gets the most of what the cheapest would save for the least of the compactions it would add, each as a share, and rounds it up to a multiple of 50K tokens.

The time spent reading files again grows with the compactions, so it counts through them and is no third term. The two shares weigh the same, which is a choice. In return the size needs neither the price of an hour nor the length of a compaction.

A size is suggested only when all of these hold:

- It rests on at least 20 compactions, of more than one conversation.
- It is known to within 25%.
- It saves at least 5%, and it still saves at both ends of what the measure allows.
- The model has prices, and the person has stated no size for it.

A suggestion changes nothing by itself. The person takes it, and it is written as `soft_ceiling_tokens` in `models.json` and counts at the next Run. `GET /daemon/v1/models/soft-ceilings` answers the size in force for each model, and with `?suggest=true` the suggested one with what it changes in cost, time and compactions, each as a share; `POST` on the same route states a size or takes it away.

Worked out on 2026-12-08 from another agent tool's records of work on this repository, 23 conversations with 91 compactions: a compaction made the model read 24K tokens again, give or take 12K. That suggests 300K for Claude Opus 5.5, at which the work costs 6% less, takes 3% more time and is compacted 32% more often. Across the whole range of what is read again the balance moves only from 270K to 290K, where the cheapest size moves from 140K to 220K. These figures are from before a model wrote the Recap and were not worked out again. Nothing is suggested for Claude Fable 5.2, which would save 3%, nor for Claude Haiku 5.5, whose 100K is already the balance. The time is counted high: it takes each request that reads again to read little. Three things are not known: the same numbers for Gotato's own conversations, which are too few so far; what a task loses in quality when it is compacted more often; and the cost of a pause during which the Daemon ended, since the calculation takes it to stay alive.

- **Why**:
  - [064: Past the soft ceiling, compact when a Run ends](../../runtime/plan/decisions/064-past-the-soft-ceiling-a-session-compacts-when-its-run-ends.md)

**Stories** (1):

- The person works in long conversations for some weeks, is told which size would have served them better and what it changes, and takes it with one click.
