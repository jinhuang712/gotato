# Changelog

---

## Unreleased

---

### Conversation

A window (`gotato-desktop`) shows the list of conversations and the one that is open. You type a message and press Enter, and the reply streams in as Markdown, with the model's thinking as a line that unfolds. Shift+Enter breaks the line, and Enter sends nothing while an input method is composing.

A message takes images, files and folders: paste them, drop them on the conversation, or pick them with the `+` button or Command+O. Each stands in the text where the caret was, as an icon and a name such as `Image 1`, and as a small picture over it; deleting one deletes the other. Once sent, images show over the message in their own shape and a document as its first page, and a click opens them. Edit and Fork bring them back. The composer opens smoothly for the first file, the files beside one you remove close the gap, and the message fades in as it is sent.

Each tool call shows where it happened as one line, an icon of what was done and what it was done to, such as a pencil and `window/chat.go +42 −118`, that unfolds to what came back. The work between two messages is one run: while it goes, its running line pulses and counts its time, and once it is over it is one line, such as `Worked for 41s`, that a click unfolds, then a hairline and the final reply. What the model said on the way is in the fold too. A task that was stopped, interrupted or cut off keeps the last thing the model said as its reply. A web search shows as a magnifier and its query, and a page read as a globe and its address. While a Run goes, Enter sends a message at the next step, Command+Enter when the task ends, Option+period interrupts, and Escape or the Stop button ends the Run; a Run is asked to stop once, and a further press while it stops does nothing. The Agent's steps show in a card over the composer as a checklist, each as the Agent last reported it and only once its report was accepted, until the Agent clears them. Of more than 6 steps the card shows 6, with the one under way in the middle, and the others are a scroll away; a click opens them all with their whole text. Queued messages show in a block of their own and are sent in the order they were written; with the pointer on one, or by a right click, Edit takes it back into the composer, with its files and above what is being typed, and Remove takes it back for good. A message sent right after another, before the window shows that a Run goes, is queued too; before, it was refused. A message the Daemon refuses goes back into the composer above what is being typed, where it was lost before.

While the model writes a tool call, the conversation says `Working`, and a thought says how long it took as soon as something follows it; before, the text over the call looked unfinished until the call was written.

A message you send glides to the top of the conversation, with room under it for what comes. The view follows the work once it outgrows that room. When the model speaks, the work folds, your message is at the top again and the text is written under it; a text longer than the view runs on below it, so that you read it from its start. Once you scroll, nothing moves until you come back or send a message. Before, the view followed the end of a reply, and at times stopped following after a send.

An outline stands at the left of a conversation with two messages or more: a short line for each message you sent, the one you are at darker and longer. The pointer on the lines opens the list of the messages, and a click goes to one. Two buttons under the lines go to the message before and to the next, one message a press, and put it at the top of the view. A window too narrow for the outline shows none.

Motion answers what the person does: a fold opens and closes over a fifth of a second, a panel comes out of its button, the sidebar slides, and the composer glides from the middle of a new conversation to the foot. A reply's words show the moment they arrive. Text fades at the upper and lower edge of the conversation instead of being cut. Every button has a pressed state, the composer keeps the focus after a send, and Command+Down jumps to the end.

Under a reply that was cut off, by a Stop, an interrupt or a failure of the stream, the conversation shows the line the model is told after it: that the reply stops there, and why.

A Run that failed shows, under its cause, what its error said, such as a provider's answer to a request it refused. Before, it showed the cause alone.

With the pointer on a message or a reply, its time and a Copy button show under it. A message you sent also has Edit, which puts it in the composer to be changed and sent in its place, and Rewind, which goes back to before it. The conversation goes back only as you send the next message: until then what it leaves behind is faint, and Cancel or Escape takes the choice back. A message that was sent anew has arrows under it, `‹ 2 / 2 ›`, which show the conversation with its other version; Back to current version returns to where you were, and a message sent there goes on with that version. Files the Agent changed stay as they are. A conversation that went back shows what leads to where it stands, and no longer what came after. Fork, beside them, opens a second conversation with what stood before the message and the message in the composer, also while the Agent works; the first stays as it is, and either can be deleted.

Command+F finds text in the conversation: a field at the upper right counts the matches, Enter and Shift+Enter move between them, and work that holds a match unfolds. Your words in your messages and on the tools' lines are marked in a soft amber, the current match a shade darker; in a reply, the current match's row is marked. Every entry of a right-click menu and of the More menu shows a letter, which runs it while the menu is open, such as R for Rename. A right click on a message copies it, and has Edit, Rewind and Fork too; on a reply it copies the text or the Markdown, or quotes it into the composer; on a tool call it copies the command, the path or the output. A tool result too long to keep says how much of it is shown. A click on the line of a compaction unfolds what the model is sent in place of what was closed. A wide table wraps its cells to fit the column, and scrolls sideways only when it has too many columns to fit.

The window names things as the person does: a model by its name and an effort as a word, never a model ID, a process ID or a code of the runtime. A new conversation opens on one line and the composer under it, and the line is another each time, out of 100, typed letter by letter. Every color is soft, with one green, one amber and one red for the whole window, each still readable as small text. The sidebar groups the conversations by the folder they work in, and a group folds and then says whether one of them failed, is done or runs; a panel beside New conversation groups them by date or not at all, sorts them by last activity, creation or name, shows only those that run or those of the last 7 or 30 days, and sets how much each says. A conversation is a card: one that runs says what it does and how far it is, and one that finished or failed says what it came to until the person looks at it. A failure is said in words, in the conversation too, where its code was shown. The sidebar, the conversation and the Overview share one neutral ground parted by hairlines, and the conversation is a narrow column.

---

### Sessions and the Daemon

The window is a Client. A background process, the Daemon (`gotato-desktop daemon`), owns every conversation, and the window finds it or starts it. Closing the window ends no Run, and a window opened later shows the conversation where it stands. A right click on a conversation in the sidebar renames it, forks all of it, copies its ID or deletes it, and a title the person gave is kept over the Agent's later ones, which the Agent is told when it reports one. The header's menu also renames, copies the conversation as Markdown, exports it to a file, opens Context, compacts and deletes. Conversations are kept in `~/.gotato/sessions`. The Daemon ends by itself once no window, Run or background task holds it.

`Search`, under New conversation, or Shift+Command+F finds a conversation by its title or by what you or the Agent said in it. It lists each one found with the sentences that hold your words, marked, and a click on a sentence opens the conversation there, with Find holding the words. The search keeps your words and what it found, so `Search` takes you back to the list. Under the field, four buttons sort what was found by the last update, the most matches or when it was made, and keep what was updated in the past week or month, what you or the Agent said, and one Workspace or folder; each says what it is set to.

Updating the app ends no Run: the new window shows what the old Daemon still works on, and steers and stops it. A Run started with `gotato-run` shows in the window the same way.

When the Daemon dies without warning, the window finds or starts another within seconds and goes on with it, and what was typed stays in the composer. A tool call the dead Daemon left without a result is shown as interrupted and gets no stored result: nothing runs it again, and at the next message the Agent is told that the call stopped and that its effect is unknown.

`gotato-desktop` with an argument it does not know prints its usage and opens no window.

A named Workspace stands in the sidebar over the plain folders. A click on it opens its view, where the person changes its name, its folders and its rules, sees its skills, and deletes it, which leaves the folders and the conversations. The rules save by themselves, and a text the Agent changed meanwhile is not written over. Once Context, Settings or a Workspace closes, what is typed goes into the composer; after Context it went nowhere before.

A conversation works in the Workspace or the folder picked for it before its first message, from a panel under the composer that lists the Workspaces and the last folders, and makes a new Workspace. From then on it stands under the title, and a click opens the view of a Workspace or shows a folder in the Finder; before, it took a line under the composer and a click did nothing. A conversation left scrolled up is where it was left when the person comes back to it. A long conversation shows at once, when all of it was read, and one that neither shows nor runs leaves the window's memory.

---

### Configuration

A window that starts with no model connected opens on Settings → Models, where the person continues with ChatGPT in their browser or adds a provider's key, and goes on to a conversation. Until then a line over the composer leads there; before, it named a file to edit. The words "Using ChatGPT plan" stand by the model selector while the model is the plan's.

The Settings view opens the key file, the models file, and the folders of the conversations, the logs and the configuration.

Settings shows how the window looks: the theme (the system's, light or dark), the text size of the conversation, and whether long code lines wrap, which they do at first. The choices are kept across launches. Keymap lists every key.

Settings take the sidebar's place: their pages stand there, each beside its icon, under `‹ Settings`, which goes back to the conversations, and the page is centered as the conversation is. On Appearance each choice is a row of marks with their names: a half-filled circle, a sun and a moon for the theme, an `A` at three sizes for the text, and two marks of lines for long code lines, which scroll or wrap. Before, Settings stood as a third column beside the sidebar, and every choice was a word.

Settings has 4 pages, grouped by what they change: Models, with past which size each model's conversations are compacted; Appearance; Keymap; and About, with the version and the folders the app keeps. The Daemon's process ID, its socket and what keeps it alive are no longer shown. A page of several parts shows each under its icon and name, and every page holds its rows in filled blocks, with no line between two rows. The rule files and the skills of a folder are not in Settings: the Agent reads and changes them when asked, and a named Workspace shows its own in its view. Before, these were 7 pages side by side.

Command+= and Command+− zoom the whole window a step, from 80% to 200%, and Command+0 brings it back to its size; the View menu has the same three, and the zoom is kept across launches. The window makes room as it zooms or narrows. The sidebar folds while the conversation beside it and the Overview would be narrower than 560 points, and shows again with the room or once you ask for it. The cards over the composer stand as one line while the window is lower than 600 points. Before, a narrow window squeezed the conversation beside the sidebar.

Settings shows past which size the conversations of each model are compacted, in the model's row, where another size is typed and an empty box gives the default back. Once your conversations have been compacted often enough, the window suggests the size that best balances what they would have cost and how often they would have been compacted, in a small hint over the composer, with what it changes in cost, time and compactions, each in percent, and in green in the model's row. One click takes it, and `Suggest sizes` in the page's menu turns the suggestions off.

---

### Inspection

The Overview pane is made of cards. The card of the context shows how full the model's context is, as one figure, with a bar of the parts of the last request, each in its color, or with every part, and a click on it opens them; it takes the place of the ring in the composer. Drag it to another place in the pane or over the composer, pull its corner for another size, or do both from a right click, and the window keeps the choice. The card of the progress has the same sizes and places: the count of the steps done, the step under way, or every step. The card of the changed files counts the new, the changed and the deleted ones, adds the lines added and removed, or lists every file with its folder; a click opens an image or a document and shows any other file in the Finder. The card of the background tasks counts those that run, are done, were stopped or failed, lists the ones that run with their time, or lists them all; a click on one opens its log, and Stop shows on a running one under the pointer. Over the composer a card is one line, or open. The card of the cost splits the total into output, input and cached, and says what it was spent on. The card of the cache says how much of the input was read from the prompt cache and how long the cache still lasts, splits the input, and draws the latest requests as curves. The cards of files, extensions and sources count what the conversation read, the skills it loaded and the web pages and searches it used, and list them; a click opens a file or a page. A time of an hour or more is written as `3h 05m`, where it was in minutes and seconds.

The Context view (Shift+Command+I) lists every request of the conversation: input, cache read, cache write and output tokens, the time to the first token and the cost, with totals and the share of the input read from the cache. The request a compaction made to have its Recap written has a row of its own. The view lists the compactions, copies everything as JSON, and compacts on demand. Cost shows for a model whose rates the catalog or `models.json` gives.

---

### Model

Settings has a Models page: the providers over the models, with no line between two rows. The providers connected come first, each with how it connects or what went wrong, then the popular ones: the ChatGPT plan with `Sign in`, and Anthropic, OpenAI, Google and OpenRouter with `Add key`, whose masked field opens in the provider's row and saves the key to `env`. `Find another provider` searches the catalog, and `Something else? Ask the agent` opens a conversation that asks the Agent for a provider the page does not offer. The models of every connected provider stand under its name with how many of them the composer offers, each with its window, its cost as one to four `$` with the rates in its tooltip, where it compacts, `Default` and a switch that shows it in the composer; a provider of more than 10 models lists those turned on, and the rest on asking. The page's menu opens the two plain files every change is written to and refreshes the catalog. Models that could not be read while the Daemon was away are read again once it answers. Before, the page showed one provider at a time beside the list of providers, and took a provider of one's own in a form.

The composer names the model after its provider, such as `Anthropic / Sonnet 5.5`, and the effort has a button of its own beside it, such as `High`. Its menu lists only the efforts the model takes and closes as one is picked; a model that takes one effort shows it as a word with no menu, and one that takes none shows no effort. The effort fades in and out as such a model is picked, where it came and went at once. The effort is muted and leans a little, so that it reads apart from the model's name. Neither button has a chevron. Before, one button named both, and the efforts were a segmented control under the models.

---

### Toolkit

The window is drawn with MyGo `v1.0.0-beta.9`, whose views are made once and follow what changes; its notches of a mouse wheel glide again, and offscreen a frame of a conversation that scrolls takes 0.24 ms at the 95th percentile, where `v1.0.0-beta.4` took 0.52 ms. An idle window with no conversation running and without the keyboard draws nothing, and with the keyboard a blink of the caret paints the caret alone, where each blink built the whole view. The fade at the conversation's edges no longer works out its size again at every frame. A row of the conversation takes its width from the list, so a reply that streams is laid out and not measured again for its width at each piece.
