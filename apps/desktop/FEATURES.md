# Features

The marks mean: ✅ built · 🚧 partial / built with a gap named beside it · ⬜ planned. A first cut of 28 of the tree's 30 entries is built and checked with fake models and offscreen tests. A live smoke test and a run of the real window, driven by a script while the screen was locked, worked small tasks with one real model on the Anthropic wire. On a lit screen the time between two frames is measured, and nothing else a person sees there is checked. The features of the harness under the window are in [docs/harness/FEATURES.md](../../docs/harness/FEATURES.md).

---

## Summary

```text
Features
├── 🚧 F1: Conversation — a window to work in all day
│   ├── 🚧 F1.1: Streaming replies — Markdown, code and thinking as they arrive; the real window streamed a real model's replies while a script drove it, and no person has watched one on a lit screen since the window moved to the toolkit's retained views
│   ├── 🚧 F1.2: Selection and copy — any text in the conversation; a button under a message or a reply copies it, and a right click copies a message, a reply as text or Markdown, a tool call's command, path or output, and quotes into the composer; the conversation copies and exports as Markdown; a selection stays within one message, since the toolkit's list holds only the rows in view
│   ├── 🚧 F1.3: Composer — floating card with files, and inline model/effort; offscreen-tested only
│   │   ├── 🚧 F1.3.1: Input methods — Chinese and other composed input; simulated input method only
│   │   ├── 🚧 F1.3.2: Several lines — a message longer than one line; offscreen-tested only
│   │   └── 🚧 F1.3.3: Paste an image or a file — pasted, dropped or picked, and named in the text by an icon and a name such as `Image 1`; offscreen-tested only
│   ├── 🚧 F1.4: Long conversations — only the messages in view are drawn, a sent message stands at the top of the view with its reply read from its start, a pill jumps to the end, an outline lists the person's messages and goes to one, a conversation keeps the place it was left at, a long one shows whole once it was read, and Command+F finds text in it; offscreen-tested only
│   ├── 🚧 F1.5: Tool calls — what the Agent did and what came back; a result too long to keep shows its start only
│   ├── 🚧 F1.6: Control a Run in flight — change its course or end it; offscreen-tested only
│   │   ├── 🚧 F1.6.1: Steer — a message taken at the next Turn
│   │   ├── 🚧 F1.6.2: Interrupt — a message taken at once
│   │   ├── 🚧 F1.6.3: Stop — end the Run
│   │   └── 🚧 F1.6.4: FollowUp (Queue) — wait until the current Run settles; a queued message can be edited or removed; offscreen-tested only
│   ├── 🚧 F1.7: Live progress — the Agent's steps as a card over the composer or in the sidebar; offscreen-tested only
│   ├── 🚧 F1.8: Go back and edit — Edit and Rewind under an earlier message, in the same conversation; arrows under a message that was sent anew go between its versions; offscreen-tested only
│   ├── 🚧 F1.9: Fork a conversation — Fork under an earlier message opens a second conversation with the history before it, and Fork on a conversation's card one with all of it; offscreen-tested only
│   └── ⬜ F1.10: References and quotes — what a reply refers to, a message or a reply quoted, an annotation
├── 🚧 F2: Sessions and Workspaces — conversations kept and memory governed automatically
│   ├── ✅ F2.2: Session list — conversations grouped by folder, by date or not at all, sorted and filtered, each a card in three sizes that says what it does, or what it came to until the person looks, and shrinks while the list does not fit; a conversation pins to a group at the top; rename and delete from a row's menu, and a title the person gave is kept
│   ├── ⬜ F2.7: A quick Session for a small job — started in one step
│   ├── 🚧 F2.15: Workspaces in the window — a named Workspace in the sidebar, and a view of its name, folders, rules and skills; offscreen-tested only
│   └── 🚧 F2.17: Search in the window — a conversation found by its title or by what was said in it, sorted and filtered, and opened at the sentence; offscreen-tested only
├── 🚧 F4: Configuration — RCU hot-swapped between Runs with zero reload
│   └── 🚧 F4.6: Settings view — 5 pages in the sidebar's place, grouped by what they change: Models lists the providers over their models: it connects a popular provider or one found in the catalog by its key, or the ChatGPT plan by a sign-in, is where a first start leads, asks the Agent for any other, and in each model's row shows its window and cost, takes the size its conversations compact at, typed or suggested, which a hint over the composer offers too, and picks the models to show and the default; MCP servers shows a card for each server of the person's file, with how it stands and what it takes of the context, turns a server or one of its tools off and on, and asks the Agent for any other change; Appearance, Keymap and About show the window's theme, text size and code wrap, its keys, and the version with the folders the app keeps, which open; the whole window zooms and makes room for the conversation, offscreen-tested only; no page of skills or plugins yet
└── 🚧 F5: Inspection — see what the model sees and what it costs
    ├── 🚧 F5.1: What a request holds — the 5 parts in the card of the Context, with its details, and in the Context view (S7), and a line when the last request could not reuse the cache; no preview of the messages the model sees
    ├── 🚧 F5.2: Compactions — a line in the conversation, which unfolds what the model is sent in place of what was closed, and a list in the Context view, each with its tokens before and after; offscreen-tested only
    ├── 🚧 F5.3: Usage and cost — tokens (incl. cache read and write), time to the first token, the cache rate and, with the catalog's rates and their tiers, money for each request and in total, the request that wrote a Recap among them, with a card of the cost and one of the cache; a compaction that failed after its model call is not counted
    └── 🚧 F5.4: Session overview and progress — Overview is made of cards: the context, the progress, the changed files, the background tasks with Stop, the cost, the cache, and the files, extensions and sources used, in three sizes there or as one line or open over the composer; dragged and resized, which is offscreen-tested only; no MCP servers and no sub-agents
```

---

## Groups

4 groups:

- [F1: Conversation](features/F1-conversation.md)
- [F2: Sessions and Workspaces](features/F2-sessions-and-workspaces.md)
- [F4: Configuration](features/F4-configuration.md)
- [F5: Inspection](features/F5-inspection.md)

---

## Not planned

2 things `apps/desktop` will not build in v0.1:

- **Manual Done / Archived states in the sidebar**: Memory leaves automatically when a conversation's prompt cache ends ([F2.5: Idle Sessions leave memory](../../docs/harness/features/F2-sessions-and-workspaces.md#f25-idle-sessions-leave-memory)); a filter by last activity keeps the list short.
- **A web page in the window**: Every part is native UI by [8. One zero-cgo binary and a native window](DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window).
