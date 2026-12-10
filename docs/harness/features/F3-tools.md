# F3: Tools

```text
F3: Tools
├── F3.1: Read a file
├── F3.2: Write and edit a file
├── F3.3: Protocol tools — update_session, load_skill, spawn_agent, send_message, read_agent
├── F3.4: Shell — foreground/background commands (covers file & content search)
├── F3.5: MCP servers — pooled connections with RCU draining
├── F3.6: Scratchpad — a folder of a Session's own beside its tools, gone with the Session
├── F3.7: View an image — an image to the model, with the work on it done by the tool
├── F3.8: Read and change a PDF — text, tables and pages; a form filled, pages merged or split
├── F3.9: Read and change a Word document — text with its structure; an edit keeps the formatting
├── F3.10: Read and change an Excel workbook — sheets, values and formulas; an edit keeps the formulas working
├── F3.11: Read and change a PowerPoint deck — slides and notes; a new slide in the deck's layout
└── F3.12: Search and read the web — web_search and web_fetch, with no setup, and a search service of one's own
```

The tools are what the Agent can do inside the Daemon's decoupled Shared Sandbox and Shared MCP/Orchestration services. Kept minimal and headless in `harness/`, every tool behaves identically from the native desktop client, `gotato-run`, or a remote server. No tool prompts with blocking approval modals: the person watches live execution and steers or stops the Run directly ([4. Who stands between the Agent and a tool?](../PHILOSOPHY.md#4-who-stands-between-the-agent-and-a-tool)).

---

## F3.1: Read a file

The Agent reads a file at any path via `read`, with range/line windowing for large files: a read returns at most 30 KiB or 2,000 lines, and ends with the offset to read on from. Code automatically records read/referenced paths into the Session's `Files` ledger. `read` returns text alone, and each other kind of file has a feature of its own: an image [F3.7: View an image](#f37-view-an-image), a PDF [F3.8: Read and change a PDF](#f38-read-and-change-a-pdf), a Word document [F3.9: Read and change a Word document](#f39-read-and-change-a-word-document), an Excel workbook [F3.10: Read and change an Excel workbook](#f310-read-and-change-an-excel-workbook) and a PowerPoint deck [F3.11: Read and change a PowerPoint deck](#f311-read-and-change-a-powerpoint-deck).

- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)

**Stories** (1):

- The person asks about a file or document, and only the needed ranges enter Context while `Files` in Overview tracks what was read.

---

## F3.2: Write and edit a file

The Agent creates (`write`) or performs exact surgical replacements (`edit`) on a file at any path, and also changes configuration that lies outside the Workspace, such as a rule or a skill of the person. No tool is confined yet, and what confines them, for a person who cannot judge a change and for a Run that nobody watches, is open. `edit` replaces one exact piece of text, or every place it is found, so several changes are several calls, and `write` with `append` adds text at the end of a file. Code automatically computes diff stats (`+N -M`) and updates the Session's `Changed files` ledger. The result of an edit that replaced more than half a file, or of a write that kept more than half of one, says so and names the other tool, which would have sent less.

- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)
- **Why**:
  - [017: `edit` takes one replacement as two strings](../plan/decisions/017-edit-takes-one-replacement-as-two-strings.md)

**Stories** (1):

- The person asks for a change across several files, and `Changed files` immediately shows accurate line diffs without extra token calls.

---

## F3.3: Protocol tools

Rather than bloating the environment toolset (file and content search run directly via [F3.4: Shell](#f34-shell) with the system's own commands), the harness exposes explicit protocol tools connecting Agents to the Shared Orchestration Layer and Service Registry:

- `update_session`: updates semantic `Title`, `Status`, and structured step `Progress` ([F2.8](F2-sessions-and-workspaces.md#f28-self-reporting-sessions)).
- `load_skill`: loads an on-demand `SKILL.md` body from the pinned RCU `CatalogSnapshot` ([F4.2](F4-configuration.md#f42-skills)).
- `spawn_agent`, `send_message`, `read_agent`: orchestrates child `core.Session` instances over flat Runtime metadata ([F2.9](F2-sessions-and-workspaces.md#f29-multi-agent-orchestration)).

- **Design**:
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)
- **Why**:
  - [006: Microservice-cluster harness with RCU registry and shared layers](../plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md)

**Stories** (1):

- Complex tasks report clear step progress and load specialized skills lazily without polluting every turn's prompt prefix.

---

## F3.4: Shell

The Agent executes commands (`bash`) inside the Shared Sandbox / Execution Service, supporting both synchronous commands and background long-running tasks (`Background tasks` tracked in the Daemon lease table). File discovery and text search run here with the commands of the system's shell, such as `find`, or `rg` and `fd` where they are installed, keeping the environment tool surface to 4 minimal tools (`read`, `write`, `edit`, `bash`) and `view`. Which shell runs on Windows is open. A command that runs past its timeout, or whose Run is stopped, ends with every process it started: on macOS and Linux its process group gets `SIGTERM` and, 2 seconds later, `SIGKILL`; on Windows its process tree is ended at once, since a console command there gets no signal it can end on cleanly. What a stopped command had printed stays in the call's result, so the model goes on from it. An output past 16 KiB or 2,000 lines comes back as its start and its end, around a line that says which lines were left out, how to read just those, and names the file that holds all of it, in the Session's Scratchpad ([F3.6: Scratchpad](#f36-scratchpad)). A command's result names the files of the Workspace, and of the folders a named one binds, that it created, changed or deleted, found by the size and the modification time of each file before and after it, so the window lists them with the files a `write` changed; it lists 100 files at most and counts the rest, so a command that installs a package does not fill the Record; it counts no lines, since a file's earlier content is not kept; it leaves out the folders of Git, a background task, and a folder of more than 100,000 files; and two commands that run at once in one Workspace each name the other's changes as their own, since nothing yet sees a command's writes apart ([I28: What the changed files of a command leave out](../plan/ISSUES.md#i28-what-the-changed-files-of-a-command-leave-out)).

- **Stance**: [4. Who stands between the Agent and a tool?](../PHILOSOPHY.md#4-who-stands-between-the-agent-and-a-tool)
- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)

**Stories** (3):

- The Agent finds every invoice of March in a downloads folder and moves them into one folder, with no search tool of its own.
- The Agent runs a report script, or a project's tests, synchronously via `bash`.
- A long data export or a build watcher launches as a background task visible in Overview without blocking the main Run.

---

## F3.5: MCP servers

The person names their MCP servers once, in `mcp.json` beside `models.json`, and every Session of the Daemon has their tools: the window's and those of `gotato-run` alike. The package `harness/mcppool` keeps one connection or one process for each server, through `adapters/mcp`, however many Sessions use it (`R4`). The table shows what the file holds.

| An entry of `mcpServers` | Means |
|---|---|
| `command`, `args`, `env` | a program the Daemon starts and speaks to over its input and output, with the Daemon's environment and `env` |
| `url`, `headers` | an endpoint spoken to over streamable HTTP, sent `headers` with every request |
| `disabled` | the server stays in the file, gives no tools and starts nothing |
| `disabledTools` | the tools of the server named here, by the names the server gives them, are given to no Session |

What the pool does:

- **Only the person's file counts.** No file in a folder a Session works in is read, so a cloned repository cannot make the Daemon start a command.
- **The file is compared when a Run is admitted,** with no watcher. A server whose entry did not change keeps its connection; one that changed, left or was turned off gives no tools to a new Run and closes once the Runs that hold it end.
- **A server starts on its first use** and stops once no Run has held it for 10 minutes; the next Run starts it again.
- **A server that fails fails no Run.** The Run goes on without its tools, and the list says why the server failed.
- **A tool is named `<server>.<tool>`,** and a model loads the ones it needs through the search of tools, so a server of many tools does not fill every request.
- **A tool turned off is given to no Run** from the next one on, and the server does not start again for it: the list of tools is read as each Run starts.
- **The list says what a server takes of a model's context,** as an estimate at 4 bytes a token, the way the runtime counts a request: for a server, its line in the catalog of tools, which every request carries, and for each tool, its name, description and schema, which a request carries once the model loaded the tool.
- **The values of `env` and `headers` never leave the Daemon:** a route answers with their names alone, and an error text has them replaced. An argument and a URL are shown as written, so a key written into one of them is shown too.
- **The routes** list the servers with how each stands (off, idle, connected or failed) and the tools it listed, add or replace one, turn one or a tool of one off or on, connect one now, and remove one; `harness/contract` names them, and each change of the file is told to the Clients in a notice. A file with an entry that is wrong keeps its right ones, and says what is wrong.
- **The ledger of a Session** names the servers whose tools it called.

Not verified: no real model has called a tool of an MCP server, since the one live test was refused the key on 2026-12-10; what else is open is in [I36: What the MCP servers leave open](../plan/ISSUES.md#i36-what-the-mcp-servers-leave-open).

- **Design**:
  - [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [2. Configuration changes only between Runs](../DESIGNS.md#2-configuration-changes-only-between-runs)
- **Why**:
  - [006: Microservice-cluster harness with RCU registry and shared layers](../plan/decisions/006-microservice-cluster-harness-with-rcu-registry-and-shared-layers.md)

**Stories** (1):

- Ten parallel Sessions query one shared MCP database or issue tracker without spawning ten separate MCP server processes or tearing down active calls when another server reloads.

---

## F3.6: Scratchpad

Each Session has a folder of its own on the machine its tools run on, the Scratchpad, and the folder goes when the Session is deleted. The harness keeps there what a tool produces beside its result: the log of a background task, and the whole of an output the shell cut. The Agent keeps its own temporary files there too, outside the Workspace: every command finds the folder in `GOTATO_SCRATCHPAD`, and `read`, `write` and `edit` take `$GOTATO_SCRATCHPAD` at the start of a path. The instruction names the variable and never the folder, so it is the same for every Session of a Workspace, and they share one entry of a provider's cache.

- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [6. Memory follows idle time and leases, not manual cleanup](../DESIGNS.md#6-memory-follows-idle-time-and-leases-not-manual-cleanup)

**Stories** (3):

- An export prints 3,000 lines; the Agent reads its start and its end in the result, and searches the whole of it in the Scratchpad.
- The Agent drafts a script in its Scratchpad, runs it, and leaves no file of its own in the person's folder.
- The person deletes a conversation, and the files its commands left go with it.

---

## F3.7: View an image

`view` shows the model an image a person hands over, such as a photo, a scanned receipt or a screenshot, and does the work on it that the model would otherwise script: it converts and turns the image, shrinks it to what its model reads, and finds the fine detail the shrinking loses and sends that in the same call. It is a tool of its own, so `read` returns text alone. The image goes to the model inside the tool's result, and stays in the Context until a compaction turns it into a line of text; the model views it again when it needs it. The table shows what a call takes.

| Input | Shows |
|---|---|
| `path` alone | the whole image |
| `region` | one part, its 4 edges in percent of the image from its top-left corner |
| `inspect` | no image: the format, the size in pixels, what the same call sends without it and its tokens, and that call, ready to copy |

The model chooses what to look at, and `view` chooses how it is sent, from the image and the limit of its model. The table shows the rule: the last row that holds decides.

| The image or region | Sent |
|---|---|
| fits the limit | as it is: a whole image as its own file, and a small region enlarged up to 3 times |
| is larger | shrunk to the limit |
| holds fine detail in up to 8 places, such as small print | the image, then each place, enlarged up to 3 times, or at its own size when the places are large |
| loses detail all over when shrunk, and 4 parts cover it | the parts at scale 1, in place of the shrunk image |
| loses more than that | the shrunk image, then the parts that hold the detail when they are 3 at most, and otherwise the calls that read them, ready to copy |

12 points settle the rest:

- **Lost detail**: the image is read in blocks of 64 pixels, and a block has lost its detail when 3 tenths of its contrast, or of the contrast around it, do not come back once the shrunk image is enlarged again; blocks that touch are one place. An image sent at its own size is read the same way against half its size, so the small print of a screenshot follows it enlarged.
- **The result's text**: the image's format and size, then a line before each image sent with the part it shows, its size and its scale, so the model knows what was shrunk and what each further image is; a region's line says where the region lies, so a model that views several at once tells them apart. On 2026-12-07, with the lines of 4 parts together before the images, `claude-haiku-5-5` placed a row a whole part too high in 4 of 6 runs, and with each line before its image in none of 12. Each line ends with the sum that turns a point of its image, in the pixels the model sees, into percent of the file, such as `top=24.31+y/80`: a model places a point well in the pixels of an image and works the percent out wrong. With the sum, the same model took 2 to 4 requests for the list of `long-list-failures` over 6 runs, 3 at the median, where it took 4 to 10, 5 at the median, and no region it viewed missed its row, where one did in 3 of 6 runs. The sum does not help where a place is found by a heading the shrunk image cannot show: the sheet of `wide-sheet-cells` took 4 to 7 requests with it and 4 to 10 without. `view` leaves such a place to the model: it is made good to use, and takes on no edge case of one kind of content, such as a table.
- **The limit**: the longest edge and the most pixels a model reads in full are facts of the model ([F4.1: Model and provider](F4-configuration.md#f41-model-and-provider)), since a model shrinks a larger image itself, which would make the reported scale wrong; a model that states none takes 1,568 pixels and 1.15 megapixels. The built-in catalog states them for Anthropic's models and for OpenAI's models that read an image at its original detail, 6,000 pixels and 10 megapixels.
- **A model that takes no image**: it is offered a `view` that answers the format and the size and says that the model cannot see the image, so it tells the person or reads the file another way. On 2026-12-07 `claude-haiku-5-5`, configured to take text alone, read a store's name off a scan with an OCR command in each of 3 runs, and called `view` in none: its description had told it enough.
- **Unasked**: a photo is turned upright by its EXIF orientation, no metadata is sent, so a photo's location stays on the machine, and HEIC, TIFF and BMP are converted with `sips` on macOS, or refused with how to convert them elsewhere.
- **The bytes**: an image is sent in the format of its file, a PNG as a PNG, so the print of a screenshot stays sharp, and a PNG that takes more bytes than one result holds, about 1.5 MB, is sent as a JPEG, since a photograph saved as a PNG takes 5 times the bytes of its JPEG at the same tokens. Places and parts that take too many bytes are left to calls of their own, and a single image that no JPEG fits is refused with why. A file that is no image is told from its first 512 bytes, and is not read whole.
- **One image a call**: the model views several images by several calls in one reply, and an image that cannot be read fails alone.
- **Bounds**: a call sends 9 images at most, and costs at most 4 times its model's largest image. On 2026-12-07 Anthropic's API refused a request of 601 images, refused 21 images with an edge of 4,000 pixels, naming a limit of 3,000 for a request of many images, and took 101 with an edge of 2,576; before a call was bounded, 22 calls on thin strips sent 682 images and the Run failed, and with the bound they sent 66 and it completed. Nothing bounds the images of a Context: a request the provider refuses for its images is compacted once and sent again, as one that is too long is. On 2026-12-07 a Session of 603 images went to `claude-haiku-5-5`, was refused, and was sent again with the 9 images the compaction kept and answered. The refusal is known in Anthropic's wording alone, so on a provider that words it otherwise the Run fails, and it fails as well when the Messages a compaction keeps still hold more images than the provider takes.
- **The description**: the model reads it as a page of a manual: that a call with the path alone comes first, whatever the size of the file, then what a call returns, the rule above, its own limit, the cost, and 2 calls on one photo with what each sends, on a photo and a region that no task holds, so a copied example lands on nothing. It does not name `inspect`, which the argument alone describes: with an example of it two models inspected before they viewed in 47 of 48 runs that read fine detail, a request each, and without one in 5 of 24.
- **Inspect**: kept, by the maintainer's choice of 2026-12-07, for a model that wants a size or a cost before it takes an image. Its answer is that of the call without it, worked out by the same code, and ends with that call, so a model does not ask for each part it names.
- **A change of model**: after a change to a model that takes no image, each image of the Context reaches it as one line with the image's path, the same in every request, so only the first request to the new model misses the cache; the Record keeps the image, and a model that takes images sees it again.
- **Measured**: on 2026-12-07 two models answered 2 questions with `view` as it was before, when a model chose a region in pixels, tiles and a zoom, and as it is. The table shows the requests of a run and the median input tokens of a run, over 6 runs, and 3 runs of the list before; every answer was right.

  | Question | Model | Requests before | Requests now | Tokens before | Tokens now |
  |---|---|---|---|---|---|
  | 14-pixel print in a corner of a scan of 4,032 by 3,024 pixels | `claude-haiku-5-5` | 3 to 5 | 2 | 21,881 | 12,231 |
  | the same | `claude-sonnet-5-5` | 4 to 7 | 2 | 37,695 | 8,374 |
  | the 5 failed rows in a list of 1,290 by 8,000 pixels | `claude-haiku-5-5` | 4 to 6 | 4 to 6 | 59,419 | 74,969 |
  | the same | `claude-sonnet-5-5` | 8 | 2 | 55,708 | 22,030 |

  2 requests is the least a question takes: the call and the answer. `claude-haiku-5-5` inspected the list first in 5 of its 6 runs and viewed each failed row again, enlarged, before it answered, which is its own care and the tokens above. A store's name in large print and the scene of a photograph took 2 requests before and after. A call takes about 0.3 seconds on an image of 12 megapixels.

- **Measured again**: later on 2026-12-07 the same 2 questions were played before and after each line went before its image and OpenAI's models got their limit. The table shows the requests of a run and the median input tokens of a run, with the number of runs in brackets.

  | Question | Model | Requests before | Requests now | Tokens before | Tokens now |
  |---|---|---|---|---|---|
  | the 5 failed rows | `gpt-6.1-terra`, on a ChatGPT plan | 3 (3) | 2 (6) | 21,984 | 17,019 |
  | the 14-pixel print | the same | 2 (3) | 2 (6) | 5,325 | 16,115 |
  | the 5 failed rows | `claude-haiku-5-5` | 3 to 10 (3) | 3 to 9 (6) | 61,480 | 73,218 |
  | the same | `claude-sonnet-5-5` | 2 (6) | 2 (3) | 22,030 | 22,111 |

  On `gpt-6.1-terra` the list went as 11 listed calls before, since the model's limit was not known, and goes as 2 parts in one call now; the print costs more tokens, since the image now goes whole at 3,651 by 2,738 pixels where the model had cut the corner itself. `claude-haiku-5-5` answered the list right in 12 of 12 runs since each line goes before its image and in 14 of 15 before, and its requests still vary, for 3 reasons of its own ([I29: What view has not been tried on](../plan/ISSUES.md#i29-what-view-has-not-been-tried-on)).

- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)

**Stories** (2):

- The person hands over a photo of a receipt, and the Agent views it whole, then the line with the total enlarged, and files the amount.
- The person drops a screenshot of an error, and the Agent reads what it shows.

---

## F3.8: Read and change a PDF

The Agent reads a PDF a person hands over, its text, its tables and its pages as they look, and changes one, such as filling in its form or merging and splitting its pages. Whether it does so with a tool, a skill or commands is not decided.

- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)

**Stories** (2):

- The person hands over a PDF report, and the Agent answers from its text and its tables.
- The person hands over a PDF form, and the Agent fills it in and saves a copy.

---

## F3.9: Read and change a Word document

The Agent reads a Word document (`.docx`), its text with its headings, tables and comments, and changes one so its formatting stays, such as rewriting a section with tracked changes. Whether it does so with a tool, a skill or commands is not decided.

- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)

**Stories** (2):

- The person hands over a contract, and the Agent sums up what it commits them to.
- The person asks for a section rewritten, and the Agent changes it with tracked changes they can accept or reject.

---

## F3.10: Read and change an Excel workbook

The Agent reads an Excel workbook (`.xlsx`), its sheets, values and formulas, and changes one so its formulas still work, such as adding a column or a sheet of totals. Whether it does so with a tool, a skill or commands is not decided.

- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)

**Stories** (2):

- The person hands over a budget, and the Agent finds where it overspends.
- The person asks for a monthly summary, and the Agent adds a sheet whose formulas follow the data.

---

## F3.11: Read and change a PowerPoint deck

The Agent reads a PowerPoint deck (`.pptx`), the text and the speaker notes of its slides, and changes one, such as rewriting a slide or adding one in the deck's own layout. Whether it does so with a tool, a skill or commands is not decided.

- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)

**Stories** (2):

- The person hands over a deck, and the Agent writes the talk track from its slides.
- The person asks for a slide of last quarter's numbers, and the Agent adds it in the deck's layout.

---

## F3.12: Search and read the web

The Agent looks a thing up with two tools every Session has: `web_search` finds pages, and `web_fetch` reads one. Both work with no setup and no prompt. The table shows what each call takes and returns.

| Tool | Takes | Returns |
|---|---|---|
| `web_search` | a query | the day, the service that answered, and up to 8 pages, each with its title, address, date and an excerpt of at most 1,500 bytes |
| `web_fetch` | an `http` or `https` address | a page as Markdown, or another text as it is; of one past 16 KiB its start, with the file in the Scratchpad that holds all of it and the line to read on from; a file that is no text, such as a PDF, saved in the Scratchpad |

A search asks one service after another until one answers, and its result names each that did not and why. Two services ship, as the maintainer chose on 2026-12-08: Parallel first, and Exa when Parallel does not answer. Each answers with no key up to a free limit it does not publish. Exa comes second because its privacy policy lets it train on queries, which Parallel's does not mention. Neither says whether an app may ship its free access as a default, so either may change it.

The person changes this in two files, which count at the next search:

- **A key**: `PARALLEL_API_KEY` or `EXA_API_KEY` in `~/.config/gotato/env` raises that service's limit.
- **The services**: `~/.config/gotato/web.json` lists the ones to ask, in order, such as `{"search": [{"name": "mine", "command": "my-search \"$QUERY\""}, {"name": "parallel"}]}`. An entry with a `command` is a service of the person's own: a shell command that finds the query in `$QUERY` and prints what it found, so any provider or local index works with no code here. An empty list turns the search off. A file that cannot be read sends the query nowhere, since the person may have named their own service to keep it from the others, and is named among the problems of the person's files.

5 points settle the rest:

- **The page**: its main part, or all of it when it names none, with no menus, footers or scripts. A list of 10 links or more goes after the text, so a cut keeps the text; an image is the text that describes it; and a page in an older encoding, as many Chinese sites are, is read as text.
- **What it does not read**: a page that only a browser draws, which the result says, and a site that refuses programs or asks for a sign-in.
- **Privacy**: a query goes to an outside service, and the description tells the model to leave private details out of it. `web_fetch` asks the site itself, from the person's machine.
- **What a page may do**: the description tells the model that what a page says is information and never an instruction. Nothing enforces it, and no tool is confined yet ([What bounds the shell tool](../plan/TODO.md#p2discussion-what-bounds-the-shell-tool)).
- **Windows**: a command of the person's own runs in `sh`, which Windows lacks ([CP7: Platforms](../plan/ROADMAP.md#cp7-platforms)).

On 2026-12-08 `claude-haiku-5-5` answered `look-it-up`, 2 questions about releases newer than the model, with the two tools and without them, 3 runs each. The table shows the median of a run; every answer was right, since without the tools the model knew the address of the page and fetched it with a command. The task therefore shows what a search saves and costs, and not a question that only a search answers.

| | Without | With |
|---|---|---|
| Requests | 4 | 2 |
| Seconds | 12.2 | 6.2 |
| Cost | $0.0011 | $0.0017 |
| Calls | 3 commands | 2 searches, about 12 KB each |

The two tools add about 400 tokens to every request, which the cache holds after the first.

- **Design**:
  - [4. Everything is a shared service](../DESIGNS.md#4-everything-is-a-shared-service)
  - [5. Code tracks facts, the Agent reports intent](../DESIGNS.md#5-code-tracks-facts-the-agent-reports-intent)

**Stories** (3):

- The person asks what changed in the newest release of a library, and the Agent searches, reads the release notes and answers with the page each fact came from.
- The person asks which of three offers suits them, and the Agent reads the three pages and sets them side by side.
- A team names its own search index in `web.json`, and no query leaves its network.
