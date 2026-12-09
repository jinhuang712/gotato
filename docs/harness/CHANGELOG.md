# Changelog

---

## Unreleased

---

### Sessions and the Daemon

A Run outlives an upgrade: the upgraded program starts a Daemon of its own for new and idle conversations, and the old Daemon finishes the Runs it has and then ends. Through either Daemon a Client sees and drives the Runs of the other, after an upgrade as when the window and `gotato-run` are used side by side: the list shows them as running, a reply arrives as it is written, a message and a Stop reach the Run, and background tasks are listed and stopped. Before, a conversation that ran in another Daemon looked idle, and a prompt for it was refused as busy. The Daemon's status lists the conversations it runs as `running`, and a conversation's stream that has to move ends with a `reconnect` event whose `why` is `moved`.

The package `harness/timeline`, which was the window's, folds a conversation's Events into the state a Client shows. It says of each text of a reply whether it is commentary on the way or the answer: from its first word where the model's provider labels it, and otherwise once the model begins a tool call or the reply ends; an item says which of the two it was. It says of each request when it started, how large it was and how much of it each tool's results took, splits a cost into output, input and cached, and lists the web pages read and the searches made. The notes some of Anthropic's models write between their tool calls are asked for and shown, where they came empty.

A compaction is written by code and the model together: the person's messages and the last replies stay word for word, a reference stands for the tool calls, and the conversation's own model writes what the work found, which costs one more request, read from the cache. A message sent while a conversation past its size to compact at is being compacted goes on with what the model has written of it so far. Before, a line for each tool call stood in its place, and a model in a long task opened the results again. The model is also told which files it changed in the part that was closed, which skills it had loaded there, and which background tasks still ran. A long talk with no tools is compacted too: past its share, the part keeps the last replies word for word and, before them, the person's messages, where it kept every reply, freed nothing and could stop the next message as too long.

The Daemon answers its own routes and 6 of the runtime's, the ones a Client calls: the health check, and the stream, the context, compact, abort and delete of one conversation. Any other path answers 404.

After a Run is stopped, the model of the conversation's next Run is told so in a notice: that the last Run was stopped on request before it finished, and that a tool call running then may have taken effect in part. A Run has one such notice however many times its stop was asked for, also when the Daemon stopped before it wrote the notice, or stopped the Run as it ended: the next Daemon then writes it.

A prompt can take the place of an earlier one: with `before`, the ID of a message that started a Run, the conversation goes back to where it stood before that message and goes on from there, in the same conversation and also past a compaction. With `after` in its place, a prompt goes on from the end of a part that was left: where the conversation stood once the Run of that message had ended. What came after stays in its Record, and the files stay as they are, which the model is told when a tool was called since.

A prompt and a message to a running conversation carry files in `attachments`, each with a label such as `Image #1` that the text names in brackets, and a path, or the bytes of a file that has none. The model is sent the text and, after it, one line for each file with its path, format and size. A title made from the text names a file plainly, such as `Image 1`. A file sent as bytes is kept until the conversation and its forks are deleted.

A message that waits for a Run can be taken back: `DELETE /daemon/v1/sessions/{id}/messages/{message}` answers with its text, and the model never reads it. One the Run took already, or one that interrupts, answers 409. `harness/timeline` drops such a message from the queue without a word, and one dropped for another reason now keeps its files, where it lost them.

`GET /daemon/v1/search?q=` finds the conversations whose title or text holds the words, with no regard to case, most recently updated first. The text is the person's messages and the replies, as a Client shows them, and not a tool's output, a thought or a notice. Each conversation found says how many times it holds the words, and gives the sentence of each of its first 3 messages or replies that do, with the ID of that message in `harness/timeline` and who said it. `by=person` or `by=agent` looks only in what the person or the Agent said.

The list of conversations says of each how its last Run ended, when, and the start of its last reply, in `last`, also after the Daemon that ran it is gone.

A conversation can be forked: `POST /daemon/v1/sessions/{id}/fork` makes a second one with a copy of the history from before a message, also while a Run goes, and either can then be deleted. Both work in the same folder.

A reply that was cut off, by a Stop, by a message that interrupts, or by a failure of the model's stream, is shown to the model as far as it got, with a line right after it that says why it stops there. Before, the model was sent nothing of such a reply.

A notice reaches a model that takes a system message in the middle of a conversation as one, where it follows a prompt or a Tool Result: the notice of a stopped Run and of a change of model among them, on 8 of Anthropic's models. A notice that follows a reply, and every notice to another model, is text in the user turn, as before.

A Client is told that the background tasks changed also when one starts as another ends. Before, only a change in how many ran was told, so such a task did not show until the next change.

A title the Agent reported is kept when the Daemon stops during the Run that reported it, where the Daemon started next listed the conversation under the first line of its prompt. After a Daemon was killed during such a Run, the title is stored when the conversation is first read.

---

### Tools

An Agent has 5 tools for the folder it works in: `read`, `write`, `edit`, `bash` and `view`. A read returns at most 30 KiB or 2,000 lines, and ends with the offset to read on from. A command can run in the background. The result of a stopped command says that it was stopped on request and may have taken effect in part, and keeps what the command had printed; before, the model read `context canceled` alone. Of an output past 16 KiB or 2,000 lines the Agent is sent the start and the end, around a line that says which lines were left out. What a command leaves beside its result, the log of a background command and the whole of a long output, is kept in a folder of its conversation, the Scratchpad, and deleting the conversation stops its background commands and removes the folder. The Agent keeps its own temporary files there too, under the name `$GOTATO_SCRATCHPAD` in a command and at the start of a path. `read`, `write` and `edit` take a path anywhere, as a command reaches anywhere: no tool is confined. `edit` takes one replacement as two strings, and replaces every place the text is found when asked to. `write` adds text at the end of a file when asked to. The result of an edit that replaced most of a file, or of a write that kept most of one, says so and names the other tool. No tool asks for approval. The Agent reports its progress beside its other tool calls, so a report costs no request of its own. A command's result names, under `changed`, the files of the Workspace it created, changed or deleted, with no line counts.

`view` shows the model an image file: a PNG, JPEG, GIF or WebP, and on macOS a HEIC, TIFF or BMP, converted first. It turns a photo upright, sends none of its metadata, and shrinks it to the largest image its model reads in full. With `region` it shows one part, given in percent of the image from its top-left corner, and a small part enlarged. It finds the fine detail a shrinking loses, such as small print, and sends it in the same call: a few places follow the image enlarged, an image that loses detail all over is sent as up to 4 parts at full detail in its place, and past that the result lists the calls that read it. With `inspect` it sends no image, and answers the image's format and size, what the same call would send, and that call. An image whose file takes more bytes than one result holds, as a photograph saved as a PNG does, is sent as a JPEG. Its result says the image's size and, right before each image sent, what the image is, where a region lies, the scale it was sent at and the sum that turns a point of the image into percent of the file, and its description tells the model to start with the path alone, the rule, the limit of that model and the cost, and shows 2 calls with what each sends. A model of OpenAI that reads an image at its original detail is sent one up to 6,000 pixels and 10 megapixels. A call sends 9 images at most. A conversation that holds more images than the provider takes in one request is compacted and sent again, where every request after that was refused. `read` returns text alone, and names `view` for an image. A model that takes no images is offered a `view` that answers an image's format and size and says that it cannot see it. After a change to such a model, each image of the conversation reaches it as one line with the image's path, and a model that takes images sees the image again.

The Agent looks a thing up on the web with two more tools, and no setup. `web_search` returns up to 8 pages with an excerpt of each, from Parallel, or from Exa when Parallel does not answer; both answer with no key up to a free limit. `web_fetch` reads a page as Markdown, keeps the whole of a long one in the Scratchpad, and saves a file that is no text there; its result gives a Client the page's title, under `title`. `PARALLEL_API_KEY` or `EXA_API_KEY` in `~/.config/gotato/env` raises a limit, and `~/.config/gotato/web.json` lists the services to ask, a command of one's own among them, or turns the search off with an empty list.

Before, a region was 4 numbers in the image's pixels (`{"x": 3000, "y": 2400, "width": 1000, "height": 600}`), and `tiles` and `zoom` were arguments; now a region is 4 edges in percent (`{"left": 75, "top": 80, "right": 100, "bottom": 100}`), `tiles` and `zoom` are gone, and `view` cuts and enlarges by itself.

---

### Configuration

Rules are read from `AGENTS.md` in `~/.config/gotato` and in the conversation's folder, and skills from `skills/<name>/SKILL.md` in `~/.config/gotato` and `.gotato/skills/<name>/SKILL.md` in the folder. A change on disk counts at the next Run, and the model is told which rule file was added, changed or removed, and which skill changed after it loaded it; before, it went on with the earlier text of a skill. Each rule file, the list of Folder rules and the skill list follow the fixed instruction as a tagged block of their own, so the size of each reads apart in the Context's parts.

A named Workspace binds several folders, and each of its conversations works in all of them and carries its rules and skills beside those of the folders. It is a folder under `~/.config/gotato/workspaces` with `workspace.json` (a name and a list of folders), `AGENTS.md` and `.gotato/skills`, which the Agent changes when asked. A Client lists and makes them with `GET` and `POST` on `/daemon/v1/workspaces`, changes or removes one with `POST` or `DELETE` on `/daemon/v1/workspaces/{id}`, and starts a conversation in one by the `dir` it is listed with. Removing one deletes no file.

A person with a ChatGPT Plus or Pro plan signs in with ChatGPT instead of saving a key: the plan is the provider `chatgpt`, whose tokens are kept in `~/.config/gotato/chatgpt.json` and renewed when a Run needs them, and whose cost reads at the API's rates of the OpenAI model of the same name. A Client starts a sign-in with `POST /daemon/v1/providers/chatgpt/sign-in`, which answers the address to open, and reads how it went with `GET` on the same route.

---

### Headless command

`gotato-run "<prompt>"` runs one prompt in the current directory with no window, with the same tools, rules and skills, and prints the final answer. The prompt is the words of its arguments, or what it reads from standard input; `--prompts <file>` sends the prompts of a JSON array of strings to one conversation in order. `--model` and `--effort` choose the model of the Run, and `--json` prints each event as a line of JSON in place of the answer. The command is a Client of the Daemon: its conversation is kept where the window's are, `--continue` goes on with the newest conversation of the current directory and `--session <id>` with the one named, and it starts a Daemon, `gotato-run daemon`, when none of its build runs. `--temporary` runs a conversation that is not kept, in the command's own process. Control+C stops the Run. The command exits with 0 when every Run completed, 1 when one did not, 2 for a wrong use and 130 after Control+C. These flags, the output and the exit codes are its contract.

Before, the command had no flags: it read the model from `GOTATO_MODEL`, the effort from `GOTATO_EFFORT` and a file of prompts from `GOTATO_PROMPTS`, always printed each event as a line of JSON, ran in its own process, and kept no conversation. Now `GOTATO_MODEL=<model> gotato-run "<prompt>"` is `gotato-run --temporary --json --model <model> "<prompt>"`, and the three variables are no longer read.

`GOTATO_SIGN_IN=chatgpt gotato-run` starts a sign-in with ChatGPT, prints the address to open with a word that a refusal shows only in the browser, and ends with one line of JSON that says how it went.

A Run that does not complete says why: the event that ends it carries what its error said, as `error`, and the command's own error repeats it, so a request a provider refused shows the provider's answer. Before, both gave the code `model_failure` alone.

---

### Model

A built-in catalog names the providers and their models: each model's name, context window, efforts and rates, whether it takes images, and for Anthropic's models the largest image it reads in full. A provider is connected when its key is in `~/.config/gotato/env`, a file of `NAME=value` lines, or in the environment, under the provider's own variable such as `ANTHROPIC_API_KEY` or `DEEPSEEK_API_KEY`. The Daemon reads the file again for each prompt, so a key written while it runs serves the next one.

`~/.config/gotato/models.json` is optional: it names the default model and effort, the models a Client offers, and any provider the catalog lacks, with its endpoint, wire and models. Without it, a connected provider offers its 4 newest models and the cheapest one is the default. A model is named `<provider>/<model>`. The composer lists the models by provider, offers only the efforts a model takes, and switches both for the next Run. After a change of model, the new model is told once which model wrote the replies before it, in a notice kept with the conversation. Cost follows the catalog's rates, with the higher rate past a model's context tier, and a conversation that has grown past that tier, or past 400,000 tokens on a model priced alike at every size, is compacted as soon as its prompt is answered; `soft_ceiling_tokens` in `models.json` states another size for a model. A reply may be as long as the catalog says its model allows.

Anthropic's models are asked to keep the prompt cache for an hour, where it was 5 minutes: a pause of up to an hour no longer sends the conversation again at the full price, and a write to that cache costs twice the input's rate, where it was 1.25 times. An idle conversation stays in memory as long as its cache, 60 minutes for Anthropic's models and 30 for OpenAI's from GPT-5.6 on, and 60 for any other, and is compacted 5 minutes before; it was 30 minutes for every model.

Once a person's conversations have been compacted often enough, the Daemon works out, for each model, the size that best balances what their own work would have cost and how often it would have been compacted, and suggests it when it would save 5% or more: `GET /daemon/v1/models/soft-ceilings` answers the size in force for each model, and with `?suggest=true` the suggested one with what it changes in cost, time and compactions, each as a share. `POST` on the same route states a size in `models.json` or takes it away. Nothing changes until the person takes a suggestion.

A fact stated in `models.json` for a model while the Daemon runs counts at the next Run: that it takes images, the size of an image it reads, its longest reply, or that its provider binds reasoning. Before, a model already in use kept what it was first built on until the Daemon started again, apart from its window and how it is reached.

A key of `models.json` that names nothing the file states, such as a fact misspelled, is named among the problems of the person's files, and the rest of the file still counts; before, it was left out with nothing to say so. A model given a wire of its own that is none of the three is a problem too. `gotato-run` prints the problems of the person's files on standard error, which only the window showed.
