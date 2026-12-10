# F1: Conversation

```text
F1: Conversation
├── F1.1: Streaming replies — Markdown and code as they arrive
├── F1.2: Selection and copy — any text in the conversation
├── F1.3: Composer — floating card with attachments, inline model/effort
│   ├── F1.3.1: Input methods — Chinese and other composed input
│   ├── F1.3.2: Several lines — a message longer than one line
│   └── F1.3.3: Paste an image or a file — sent with the message
├── F1.4: Long conversations — 1,000 messages and more
├── F1.5: Tool calls — what the Agent did and what came back
├── F1.6: Control a Run in flight — change its course or end it
│   ├── F1.6.1: Steer — a message taken at the next Turn
│   ├── F1.6.2: Interrupt — a message taken at once
│   ├── F1.6.3: Stop — end the Run
│   └── F1.6.4: FollowUp (Queue) — wait until the current Run settles
├── F1.7: Live progress — the Agent's steps as a card over the composer or in the sidebar
├── F1.8: Go back and edit — an earlier message changed and sent again, in the same conversation
├── F1.9: Fork a conversation — a second conversation from an earlier message
└── F1.10: References and quotes — what a reply rests on, and a part of the conversation pointed at
```

The conversation is the window's main view: a centered reading column of one Session from top to bottom, with live step progress and a floating composer card beneath it. The person reads replies as they arrive, selects model and reasoning effort inline, monitors live tool activity and step progress, and steers or stops Runs at any moment. Every part of it is native UI ([UI/UX spec](../specs/UIUX.md), [Architecture](../../../docs/harness/specs/ARCHITECTURE.md)).

---

## F1.1: Streaming replies

A reply streams live as Markdown while code blocks highlight by language (`ThinkingBlock` renders collapsible `reasoning_delta` blocks above the reply when models emit reasoning). Once the Turn settles, the committed `FinalMessage` replaces the preview and renders as selectable ordinary text.

- **Design**:
  - [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
- **Why**:
  - [002: The window is native UI with no webview to fall back on](../plan/decisions/002-the-window-is-native-ui-with-no-webview-to-fall-back-on.md)

**Stories** (1):

- The person reads a long answer while it is being written, to stop it early when it goes wrong.

---

## F1.2: Selection and copy

The person selects any text in the conversation with the pointer and copies it. With the pointer on a message or a reply, its time and a Copy button show under it. A selection can run across the paragraphs of a message and ends with it: the list holds only the messages in view, so a selection across messages would copy a text with holes. A longer stretch is copied with the conversation as Markdown. Code blocks offer quick copy actions, and a web address in a reply opens in the browser.

- **Design**:
  - [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)

**Stories** (2):

- The person copies a paragraph of a report out of a reply, to paste it into a document.
- The person copies a command out of a reply, to run it in a terminal.

---

## F1.3: Composer

The composer is a floating rounded card anchored beneath the reading column (`UIUX.md`). Its footer holds the button that attaches files (`+`), the inline `ModelSelector` (the model after its provider, applied on the next Run), the `EffortSelector` beside it (the reasoning effort, among those the model takes, applied on the next Run), and Send / in-flight Run controls. While a Run goes, sending a message becomes a Steer ([F1.6: Control a Run in flight](#f16-control-a-run-in-flight)). A message the Daemon refuses goes back into the composer with its files, above what the person is typing, and the reason shows over it.

- **Design**:
  - [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)
  - [2. Configuration changes only between Runs](../../../docs/harness/DESIGNS.md#2-configuration-changes-only-between-runs)

**Stories** (1):

- The person switches model or effort right in the composer footer without hunting through headers or losing an active Run's prefix.

---

### F1.3.1: Input methods

The composer takes composed input, such as Chinese typed through pinyin. Text that is still being composed stays in the composer, and the key that picks a candidate never sends the message.

---

### F1.3.2: Several lines

A message can hold several lines. The composer grows smoothly with the text (up to 8 lines before scrolling) and moves the caret by line.

---

### F1.3.3: Paste an image or a file

The person hands over an image, a file or a folder with a message ([F2.13: Files handed over with a message](../../../docs/harness/features/F2-sessions-and-workspaces.md#f213-files-handed-over-with-a-message)). They paste it, drop it anywhere on the conversation, or pick files with `+` or Command+O. A mark then stands in the text where the caret was, so a sentence can say which image is which: a small box with an icon and a name, such as `Image 1`, `File 2` or `Folder 3`. The maintainer chose the mark and its look on 2026-12-08. The model reads it as `[Image #1]`.

- **In the composer** each file is a small square over the text: an image or the first page of a document, and otherwise its name. With several files each square has the number of its mark, and the pointer on a square lights that mark.
- **The text decides** what the message carries. Deleting a mark takes its file out, undo puts it back, and the button on a square deletes the mark. Backspace and the arrows treat a mark as one character.
- **Once sent**, the images stand over the message in their own shape, and a message that is a mark alone shows no text. A click opens an image or a document, and shows any other file in Finder. Edit and Fork bring the files back with the text.
- **The motion** is small: the composer opens for the first file, and a sent message with files fades in where it stands. The maintainer chose this on 2026-12-08 over pictures that fly from the composer into the message.
- **The numbers** run on through a conversation, over images, files and folders together.

Text copied with a picture of itself, as from a spreadsheet, is pasted as text. 6 limits are known:

- A click can put the caret inside a mark, and typing there breaks it.
- An image dragged straight out of a browser, which is no file, is not taken.
- Nothing says in the composer that the chosen model takes no images; the model says so in its reply.
- A pasted image opens on a click only once it was sent.
- A draft taken along to another conversation keeps its numbers, which a file there may have too.
- A reply that names a file by its mark shows `[Image #1]`, as the model wrote it.

**Stories** (1):

- The person pastes a bank statement, drops a receipt beside it, and asks whether one payment is in both.

---

## F1.4: Long conversations

A conversation of 1,000 messages or more scrolls without stutter, because the window draws only the messages in view (`ui.List`). It shows once its history was read, whole and at its end, instead of filling in. A conversation left scrolled up is where it was left when the person comes back to it, with the work they had unfolded, though the window lets its history go once it neither shows nor runs. Command+F finds text in the open conversation, counts the matches, moves between them and unfolds the work that holds one. In the person's messages and on the tools' lines each match is marked in a soft amber, the current one a shade darker, which shows on the gray of a message as on the canvas. A reply marks the row of its current match whole, since the toolkit draws its Markdown with no way to mark a word ([I30: A match in a reply is marked by its row](../plan/ISSUES.md#i30-a-match-in-a-reply-is-marked-by-its-row)).

The maintainer described on 2026-12-08 how a conversation is read, from the top of the screen:

1. A message that is sent glides to the top of the view, with room under it for what comes.
2. The work shows under it, and the view follows the work once it outgrows the room.
3. When the model speaks, the work folds to one line, the message is at the top again, and the text is written under it. A text longer than the view runs on below it, with the pill "Jump to latest".
4. When the model works on after a text, the view goes on with the work.

Once the person scrolls, nothing moves until they come back to the end or to the message at the top, or send another one. A message that arrives while they read elsewhere, such as a queued one, leaves them there.

An outline at the left of the column maps the conversation once the person sent two messages. The maintainer picked its look and its size on sheets on 2026-12-08: small short lines, quiet beside the text.

- **The lines**: one for each message of the person, the one in view darker and longer. They never crowd: a long conversation shows those around the message in view, which fade toward an end with more.
- **The list**: the pointer on the lines, or the keyboard, opens a list of all the messages beside them. A click in the list, or on a line, goes to the message. The first message is reached here.
- **The two buttons** under the lines go to the message before and to the next, one message a press, and quick presses add up. Within a long reply, up goes to the message it answers first.

Each way puts the message at the top of the view, and work that goes on does not take the person away from it. Where the margin beside the column is too narrow, as with both side panes open in a window of the default size, the outline and its buttons are not shown.

- **Design**:
  - [8. One zero-cgo binary and a native window](../DESIGNS.md#8-one-zero-cgo-binary-and-a-native-window)

**Stories** (1):

- The person scrolls back through a day of work in one conversation, to find what was decided in the morning.

---

## F1.5: Tool calls

Each tool call of the Agent shows in the conversation where it happened: collapsed by default to one scannable line (an icon of what was done, a brief path or command summary, and the lines a change added and removed, a command's exit code, the files a command changed, or the elapsed time) and expandable on click to inspect full input arguments and outputs or errors.

What a Run leaves is one line, `Worked for 41s`, a hairline, and the final reply, as the maintainer asked on 2026-12-08. The line unfolds every tool call, every thought and all the model said on the way. 4 cases have a rule of their own:

- **While the Run goes**, most models do not say whether a text is the answer, which is known only once a tool call follows or the Run ends. So each text stands as it is written, with the work before it folded. When the model works on, the text stays with the new work under it, and both fold once the model speaks again. A text its provider labels as a note stays among the work and folds nothing.
- **A Run that ended with no answer**, by a Stop or a failure, keeps the last thing the model said as its reply, under all of the work.
- **A message taken in the middle of a Run** folds the work before it. A reply that the message cut off stands.
- **A thought alone** before the reply keeps its own line, `Thought for 4s`.

The line starts with an icon in place of a word since 2026-12-10, as the maintainer asked on 2026-12-09: a command run, a file read, a file written, a file edited, an image looked at, a web search, a page read and a skill loaded have one each, and a read of a file and a fetch of a page have two. The word (`Ran`, `Running`) is the icon's tooltip and its label for a screen reader, and stays in what is text: a conversation copied or exported, and a card of the sidebar. A tool with no icon of its own, such as one of an MCP server, shows a plug and its ID. The find field looks in what the line draws, so it no longer finds the word. The icons are drawn offscreen alone: no person has read them on a lit screen, nor seen the tooltip.

- **Stance**: [4. Who stands between the Agent and a tool?](../../../docs/harness/PHILOSOPHY.md#4-who-stands-between-the-agent-and-a-tool)

**Stories** (1):

- The person watches which files or commands the Agent runs, to stop it before it goes further in the wrong place.

---

## F1.6: Control a Run in flight

While a Run goes, the person can change its course or end it. Nothing they do waits for the Run to finish first.

- **Stance**: [4. Who stands between the Agent and a tool?](../../../docs/harness/PHILOSOPHY.md#4-who-stands-between-the-agent-and-a-tool)

**Stories** (2):

- The person adds a fact the Agent is missing, to correct its course without starting over.
- The person ends a Run that is doing harm, to keep the damage small.

---

### F1.6.1: Steer

A message sent while a Run goes is taken at the next Turn (`QueueBar`). Up to 8 messages can wait, which is Gotato's limit. One sent before the window has read that the Run goes waits like the others, in the order they were sent. When a Run ends with messages still waiting, a Run follows with them, and a message sent in the milliseconds between the two is taken one Run late: it starts a Run of its own once the following one has ended. On 2026-12-07 the maintainer chose to leave this as it is, since no message is lost and it was never met in use.

---

### F1.6.2: Interrupt

An Interrupt is taken at once (`Alt+.`). The model call under way is cut short and the text it already wrote stays in the conversation as a `Cut-off reply`. The model reads it too, with a notice that an interrupt cut it. A tool under way finishes first, so a write is never cut in half.

---

### F1.6.3: Stop

Stop ends the whole Run (`Abort`). What was saved up to that point stays in the conversation, a reply the Stop cut among it, which the model of the next Run reads with a notice of the cut. Any pending queued messages drop with explicit reason `run_ended`. One stop of a Run is one request: a further press while the Run stops asks for nothing, unless the first was refused.

---

### F1.6.4: FollowUp (Queue)

A message sent via `Cmd/Ctrl+Enter` or `SendModeMenu` while a Run is active queues as a `FollowUp` (up to 4 messages matching Gotato Runtime's bound). Unlike `Steer`, a `FollowUp` waits without interrupting active Turns until the Run would settle, allowing queued follow-up prompts to execute cleanly in order.

`QueueBar` lists every message that waits, one line each. With the pointer on a line, or the keyboard in it, 2 buttons show at its end, which the maintainer picked on a sheet on 2026-12-08 over buttons that always show. A right click on the line has them too:

- **Edit** takes the message out of the queue and puts its text and its files in the composer, above what the person is typing.
- **Remove** takes it out of the queue, and the model never reads it.

Sent again, an edited message goes to the end of its queue, and the person chooses anew when it is taken, so no button moves a message. A message sent from another window has both buttons too. One that interrupts has neither, since it takes effect as it is sent. When the model takes a message just before the press, the message shows in the conversation as sent, and the composer stays as it is.

---

## F1.7: Live progress

The progress is a card over the composer, which shows once the Agent reported a step. It renders Agent-reported semantic steps (`pending`, `in_progress`, `done`, `blocked` from `update_session`) paired with code-computed step percentages, live objective `Activity` (e.g., `waiting_model`, `running_tool`, `compacting`, `waiting_subagents`), elapsed duration, and tool-call count. A step shows the state the Agent last reported, and a report counts once `update_session` accepted it. Keeping the list true and clearing it are the Agent's own job: the window changes no step, and neither shrinks nor removes the list, when a Run settles or fails. The Agent clears it by reporting an empty list.

The card has the sizes and places of every card ([F5.4: Session overview and progress](F5-inspection.md#f54-session-overview-and-progress)): the count of the steps done, the step under way, or every step. The maintainer picked the step under way for the medium size on a sheet on 2026-12-09, over a bar with a piece for each step, which says no more than the count. A click opens every step with its whole text, and the sizes took the place of the fold.

A long list takes no more room than 6 steps: it scrolls, the step under way stands in the middle and the list glides on with it, and it fades toward an end with more. The maintainer picked this on a sheet on 2026-12-08 over folding what is done and what is far ahead into a line each.

- **Design**:
  - [5. Code tracks facts, the Agent reports intent](../../../docs/harness/DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)
- **Specs**:
  - [UIUX.md](../specs/UIUX.md#component-inventory)

**Stories** (1):

- On a multi-step task, the person checks overall step progress right inside the conversation pane without opening side panels or reading raw logs.

---

## F1.8: Go back and edit

The person takes the conversation back to a message they sent earlier, and the same conversation goes on from there ([F2.10: Go back to an earlier message](../../../docs/harness/features/F2-sessions-and-workspaces.md#f210-go-back-to-an-earlier-message)). With the pointer on the message, its buttons show under it, beside its time, and a right click on it has them too:

- **Edit** puts the message's text in the composer, to be changed and sent in its place. What the composer held comes back after it.
- **Rewind** leaves the composer as it is, and the next message takes the place of the one picked.

Nothing changes until the next message is sent. Until then the part it leaves behind is faint, and a line in the composer says what happens, with Cancel, which Escape does too. After it the conversation shows what leads to where it stands, with the Agent's steps as they were then, while the cost and the changed files count all that happened. A message that a Run took while it went has neither button, and while a Run goes both are off and say to stop the task first.

The maintainer chose the buttons under the person's message on 2026-12-08, and no key for them: the window serves people who are not developers, and a double Escape is a habit of terminals.

**Versions.** A message that was sent anew has arrows under it, such as `‹ 2 / 2 ›`, which always show. An arrow shows the conversation as it last stood with the other version, its replies and the Agent's steps among it, and the message stays where it is in the view. Looking changes nothing.

- The current version is the one the last message was sent in. While the person looks at another, the pill "Back to current version" floats over the composer, beside "Jump to latest" when both show, and takes them back to where they left.
- A message sent in another version goes on from its end, and that version is the current one from then on.
- While a Run goes the conversation shows as it stands, and the arrows are off and say to stop the task first.
- The files the Agent changed stay as they are in every version.

The maintainer picked the arrows on 2026-12-08 over a line that unfolds the earlier version, asked for the way back, and picked the pill for it over a line in the composer.

**Stories** (1):

- The person rewords a request that went the wrong way and sends it again, without typing it anew and without losing what the first attempt wrote.

---

## F1.9: Fork a conversation

Fork stands beside Edit and Rewind. It opens a second conversation with the history before that message, and the first stays as it is ([F2.12: Fork a conversation](../../../docs/harness/features/F2-sessions-and-workspaces.md#f212-fork-a-conversation)). The message itself is put in the composer, to be changed or sent again, unless the person was typing; nothing is sent for them. The list shows the fork under the first one's title with "(fork)" after it.

Unlike Edit and Rewind it works while a Run goes, since it changes nothing in the first conversation. The maintainer decided on 2026-12-08 that the history is copied, so either conversation can be deleted, and that the window says Fork and nothing of how it is done.

Fork in the right-click menu of a conversation's card copies all of it. It is off while the conversation runs, since the history then has no end to copy to.

**Stories** (1):

- The person tries a second way from the middle of a long conversation, and keeps both to compare.

---

## F1.10: References and quotes

A reply names what it rests on, such as a file or a web page, and the person opens it from there. The other way round, the person points the Agent at a part of the conversation: they quote a message of their own or a reply, or annotate one. All of them share one look. The maintainer made them one feature on 2026-12-08, which lands as one piece.

Not built. Until then a reply shows a path and the mark of a file as plain text, and a quoted reply is plain text in the composer.

**Stories** (2):

- The person opens the report the Agent says it wrote, from the sentence that names it.
- The person points at one paragraph of a long reply and asks for that part alone to be changed.
