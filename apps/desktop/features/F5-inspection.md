# F5: Inspection

```
F5: Inspection
├── F5.1: What a request holds — its parts and their size
├── F5.2: Compactions — what was taken out and what replaced it
└── F5.3: Usage and cost — tokens and money for each Turn
```

Inspection shows the person what the model is given and what it costs. It reads what Gotato already reports about a Session and computes nothing of its own.

---

## F5.1: What a request holds

For a Session, the window shows the 5 parts of the next request with a token estimate for each: the instruction · the tool definitions · the Segments · the history · the tool results.

- **Design**:
  - [1. Gotato through its public API only](../DESIGNS.md#1-gotato-through-its-public-api-only)

**Stories** (1):

- The person looks at what fills a long conversation, to see why its replies got slower.

---

## F5.2: Compactions

When Gotato compacts a Session, the window shows that it happened, what it took out and the Segment that replaced it.

- **Design**:
  - [1. Gotato through its public API only](../DESIGNS.md#1-gotato-through-its-public-api-only)

**Stories** (1):

- The person reads what a compaction kept, to check that a decision made earlier was not lost.

---

## F5.3: Usage and cost

Each Turn shows the tokens it used, with the tokens read from the provider's cache apart. It shows money too once the person has set a price for the model.

- **Design**:
  - [1. Gotato through its public API only](../DESIGNS.md#1-gotato-through-its-public-api-only)

**Stories** (1):

- The person compares the cost of two ways of working, to keep the cheaper one.
