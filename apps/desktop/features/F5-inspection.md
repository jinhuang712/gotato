# F5: Inspection

```
F5: Inspection
├── F5.1: What a request holds — its parts and their size
├── F5.2: Compactions — what was taken out and what replaced it
├── F5.3: Usage and cost — tokens and money for each Turn
└── F5.4: Session overview and progress — cards in the right Overview sidebar or over the composer
```

Inspection shows the person what the model is given and what it costs. It speaks in plain words first, such as how full the conversation is and what it has cost, and opens the detail a developer reads, such as the cache and the parts of a request, on demand. It reads what Gotato already reports about a Session and computes nothing of its own ([UI/UX spec](../specs/UIUX.md#3-right-inspector-drawer-cp10--f5), [Architecture](../../../docs/harness/specs/ARCHITECTURE.md)).

---

## F5.1: What a request holds

For a Session, the Overview sidebar and full `Context Profile` (`S7`, `⇧⌘I`, [UIUX.md → Context Profile](../specs/UIUX.md#context-profile-s7)) show the 5 parts of the next request with Gotato's `context_built` token estimates, the 3 cache breakpoints, `Prefix Hash` hit/change status, `Cache Key`, Wire Stack preview, spilled `result:<call_id>` references, Segment Recaps, and per-Turn/Sub-agent cost breakdowns: the instruction · the tool definitions · the Segments · the history · the tool results.

- **Design**:
  - [7. Gotato Runtime through its public API only](../../../docs/harness/DESIGNS.md#7-gotato-runtime-through-its-public-api-only)

**Stories** (1):

- The person looks at what fills a long conversation, to see why its replies got slower.

---

## F5.2: Compactions

When Gotato compacts a Session, the window shows that it happened, what it took out and the Segment that replaced it: a click on its line in the conversation unfolds the text the model is sent from then on, word for word.

- **Design**:
  - [7. Gotato Runtime through its public API only](../../../docs/harness/DESIGNS.md#7-gotato-runtime-through-its-public-api-only)

**Stories** (1):

- The person reads what a compaction kept, to check that a decision made earlier was not lost.

---

## F5.3: Usage and cost

Each Turn shows the tokens it used, with the tokens read from the provider's cache apart, and so does the request a compaction made to have its Recap written. It shows money too once the person has set a price for the model.

- **Design**:
  - [7. Gotato Runtime through its public API only](../../../docs/harness/DESIGNS.md#7-gotato-runtime-through-its-public-api-only)

**Stories** (1):

- The person compares the cost of two ways of working, to keep the cheaper one.

---

## F5.4: Session overview and progress

The right `Overview` sidebar shows live resource and inspection state for the active Session: Context occupancy, Changed files (`+N -M` for a `write` or an `edit`, and new, changed or deleted for a file a command changed, with a count of those past the 100 a command names), the cost and what it was spent on, the prompt cache and how long it lasts, the files read, the extensions and the web sources used, shared MCP server status, application-composed Sub-agents (tracked in `Session.Metadata` while keeping Gotato Runtime's Agent identity flat), and Background tasks. Each is a card. A card stands in the sidebar, in three sizes, or over the composer, as one line or open. It is dragged to another place and resized by its corner, and opens its details on a click, so a person keeps in view what they care about and no more. The progress is a card too, which stands over the composer until the person moves it ([F1.7: Live progress](F1-conversation.md#f17-live-progress)).

- **Design**:
  - [7. Gotato Runtime through its public API only](../../../docs/harness/DESIGNS.md#7-gotato-runtime-through-its-public-api-only)

**Stories** (2):

- The person watches step progress, modified files, and background work in one place without scrolling through raw tool logs.
- A Session spawns helper sub-agents via `Session.Metadata` and the person inspects their status from the same Overview panel.
