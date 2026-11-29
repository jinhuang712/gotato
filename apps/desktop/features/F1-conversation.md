# F1: Conversation

```
F1: Conversation
├── F1.1: Streaming replies — Markdown and code as they arrive
├── F1.2: Selection and copy — any text in the conversation
├── F1.3: Composer — where the person writes
│   ├── F1.3.1: Input methods — Chinese and other composed input
│   ├── F1.3.2: Several lines — a message longer than one line
│   └── F1.3.3: Paste an image or a file — sent with the message
├── F1.4: Long conversations — 1,000 messages and more
├── F1.5: Tool calls — what the Agent did and what came back
└── F1.6: Control a Run in flight — change its course or end it
    ├── F1.6.1: Steer — a message taken at the next Turn
    ├── F1.6.2: Interrupt — a message taken at once
    └── F1.6.3: Stop — end the Run
```

The conversation is the window's main view: the messages of one Session from top to bottom, with a composer under them. The person reads replies as they arrive, writes the next message and watches what the Agent does. Every part of it is native UI.

---

## F1.1: Streaming replies

A reply appears while the model writes it. Markdown is laid out as it streams, and a code block is highlighted by its language. The reply is ordinary text once it ends: it can be selected and copied like any other.

- **Design**:
  - [2. One binary and a native window](../DESIGNS.md#2-one-binary-and-a-native-window)
- **Why**:
  - [002: The window is native UI with no webview to fall back on](../specs/decisions/002-the-window-is-native-ui-with-no-webview-to-fall-back-on.md)

**Stories** (1):

- The person reads a long answer while it is being written, to stop it early when it goes wrong.

---

## F1.2: Selection and copy

The person selects any text in the conversation with the pointer and copies it. A selection can run across paragraphs.

- **Design**:
  - [2. One binary and a native window](../DESIGNS.md#2-one-binary-and-a-native-window)

**Stories** (1):

- The person copies a command out of a reply, to run it in a terminal.

---

## F1.3: Composer

The composer is the text box under the conversation. The person writes a message in it and sends it. While a Run goes, what they send becomes a Steer or an Interrupt ([F1.6: Control a Run in flight](#f16-control-a-run-in-flight)).

- **Design**:
  - [2. One binary and a native window](../DESIGNS.md#2-one-binary-and-a-native-window)

**Stories** (1):

- The person writes the next request in their own language, to ask for what they need without switching tools.

---

### F1.3.1: Input methods

The composer takes composed input, such as Chinese typed through pinyin. Text that is still being composed stays in the composer, and the key that picks a candidate never sends the message.

---

### F1.3.2: Several lines

A message can hold several lines. The composer grows with the text and moves the caret by line.

---

### F1.3.3: Paste an image or a file

The person pastes an image or a file into the composer, and it goes to the model with the message.

---

## F1.4: Long conversations

A conversation of 1,000 messages or more scrolls without stutter, because the window draws only the messages in view. While a reply streams, the view follows its end. It stops following when the person scrolls up and follows again when they return to the end.

- **Design**:
  - [2. One binary and a native window](../DESIGNS.md#2-one-binary-and-a-native-window)

**Stories** (1):

- The person scrolls back through a day of work in one conversation, to find what was decided in the morning.

---

## F1.5: Tool calls

Each tool call of the Agent shows in the conversation where it happened: the tool, what it was given and what came back. A call under way is marked as running, and a failed one shows its error.

- **Stance**: [Who stands between the Agent and a tool?](../PHILOSOPHY.md#who-stands-between-the-agent-and-a-tool)

**Stories** (1):

- The person watches which files the Agent changes, to stop it before it goes further in the wrong place.

---

## F1.6: Control a Run in flight

While a Run goes, the person can change its course or end it. Nothing they do waits for the Run to finish first.

- **Stance**: [Who stands between the Agent and a tool?](../PHILOSOPHY.md#who-stands-between-the-agent-and-a-tool)

**Stories** (2):

- The person adds a fact the Agent is missing, to correct its course without starting over.
- The person ends a Run that is doing harm, to keep the damage small.

---

### F1.6.1: Steer

A message sent while a Run goes is taken at the next Turn. Up to 8 messages can wait, which is Gotato's limit.

---

### F1.6.2: Interrupt

An Interrupt is taken at once. The model call under way is cut short and the text it already wrote is kept. A tool under way finishes first, so a write is never cut in half.

---

### F1.6.3: Stop

Stop ends the whole Run. What was saved up to that point stays in the conversation.
