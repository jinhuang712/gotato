# TODO

Open design discussions and ideas for `harness`. A task with a check lives in [ISSUES.md](ISSUES.md). An item says what exists today where that matters, what is open, and the next step. The design of the window is discussed in [apps/desktop/plan/TODO.md](../../../apps/desktop/plan/TODO.md).

## Open discussions (near-term)

The backend comes first.

### [P2][DISCUSSION] How the Context grows more slowly

- **Today**: a read returns at most 30 KiB or 2,000 lines, a command 16 KiB or 2,000 lines with the whole of a longer output in a file, the runtime keeps the first 8,000 bytes of a result it spills, and compaction shrinks a Context only after it has grown.
- **First reading (2026-12-02)**: 4 recorded Sessions of short tasks, 23 requests with one model, counted by the provider. A request starts near 2,900 tokens, the instruction and the tool specs. The 3 Sessions that used tools grew by 43,194 tokens, and 39,074 of them (90%) came in the requests that followed a `bash` or `read` result, at about 1 token per 2 bytes of result; one `bash` result of 18 KB added 8,692. That rate is the model's for every kind of text, not the output's: on 414 texts of the recorded runs `claude-haiku-5-5` counted 1 token for 2.25 bytes ([F4.7: The Context by part](../../runtime/FEATURES.md#f47-the-context-by-part)). The reasoning of earlier Rounds added nothing the count shows.
- **Second reading (2026-12-03)**: in 3 runs of a task whose test run prints 3,362 lines, the model never read the saved output, neither with the read the cut names nor whole: each time it ran the command again behind a filter, which returned about 550 bytes.
- **Open**: what slows the growth from tool results, whether the same holds in real Sessions, where repeated reads and long Sessions appear, and what the model does with a cut output when the command cannot be run again cheaply.
- **Third reading (2026-12-03)**: one run of a task of 8 prompts, 35 requests with `claude-haiku-5-5`, read as a curve. The prompt grew from 2,648 to 31,271 tokens in a straight line, 842 tokens a request; 95% of the prompt tokens were read from the cache, and no request broke the cache; about a third of the growth came with Tool Results, by an estimate. No compaction came.
- **Fourth reading (2026-12-09)**: the task `long-talk`, a talk of 60 messages under a soft ceiling of 16K tokens and then 22 questions on the whole of it, with `claude-haiku-5-5`. With the runtime's search of the Segments, 10 trials: 8 answered 22 of 22 and 2 answered 15. A search took 0.3 to 25 ms, and a page of its result holds up to 32 KiB whatever the ceiling: of the 5 trials read, one looked nothing up, and the reads of the other four brought back 29 to 185 KB, after which the Context stood at 17K to 55K estimated tokens, past the soft ceiling. In a trial that was not landed, each Message a Segment stands for was a file in the Scratchpad, named in order, the Segment named the folder, and the Agent had no read tool: 4 trials answered 22 of 22 with 4 or 5 commands, after which the Context stood at 11K to 15K tokens. In the two read, the model listed the folder, read two files and drew every answer out of the files with one loop of `grep -o`, 18 and 27 KB of results in all.
- **Direction (2026-12-09)**: the maintainer's: a result that large is given as its start and a path in the Scratchpad, and the form to reach in the harness is every ref as a path, the closed Messages as files that `grep` reads in place of the read tools, in steps, each measured before the next is decided. The runtime keeps refs and pages, since it has no machine. Open before the Messages are files for good: what becomes of them when a Session goes back or is forked, who reads and writes them once a command is confined, and the disk they take beside the Record.
- **Next**: read the curves part by part, which `/eval/` draws since [F4.7: The Context by part](../../runtime/FEATURES.md#f47-the-context-by-part) was built on 2026-12-03, on a task long enough to compact, and on Sessions of daily work once there are some.
- **For**: the first change of the Context, in the harness or in the runtime's CP10: Compaction and the Context; the metric `D3.C6` context bloat & redundant reads of [GOALS.md](GOALS.md#complete-40-metric-catalog).

### [P2][DISCUSSION] What the Scratchpad leaves open

- **Today**: a command finds its Session's Scratchpad in `GOTATO_SCRATCHPAD`, and the instruction names that variable, the same for every Session.
- **First reading (2026-12-03)**: in 3 runs of a task that converts 400 records, the model wrote its helper script into the Scratchpad each time, unasked, through a shell command and never through `write`; no file was left in the workspace. In 2 of 3 runs of another task it kept a second copy of a long output there.
- **Open, the list**: a `write` into the Scratchpad reports its path like any other, so a Client shows the file among the changed ones.
- **Open, the life**: a Session nobody deletes keeps its Scratchpad for good.
- **Open, the size**: nothing bounds what a Scratchpad holds, and a command that prints a saved output whole saves it a second time.
- **Next**: read in real Sessions how large a Scratchpad grows.
- **For**: [CP5: Tools](ROADMAP.md#cp5-tools), [F3.6: Scratchpad](../features/F3-tools.md#f36-scratchpad).

### [P2][DISCUSSION] Which shell the shell tool runs on Windows

- **Today**: the tool runs `bash -c` when it finds `bash` on the PATH, and `sh -c` otherwise. Windows has neither of its own. Git for Windows brings a `bash.exe`, whose folder its installer does not put on the PATH by default (not yet verified here); and where WSL is installed, the `bash.exe` of the system folder is on the PATH and runs the command in Linux, where the person's folder has another path. The tool is named `bash`, and the instruction names `rg`, `fd` and `find` for a search.
- **Open**: which shell runs a command on Windows (Git Bash where it is installed, PowerShell, or `cmd`), what the tool's name and the instruction tell the model then, and what a person without Git gets.
- **Next**: the maintainer chooses; then the tests of the shell tool run on Windows in CI, and one of them ends a command's process tree there.
- **For**: [CP7: Platforms](ROADMAP.md#cp7-platforms), [F3.4: Shell](../features/F3-tools.md#f34-shell).

### [P2][DISCUSSION] What a change of model does to an image

- **Today**: a model that takes no images is offered a `view` that shows none and says so, and after a change to such a model, each image of the Context reaches it as one line with the image's path ([F3.7: View an image](../features/F3-tools.md#f37-view-an-image)). The maintainer's reasoning of 2026-12-04: a change of model loses the cache whole, so the first request to the new model, and no request after it, builds the Context for what that model takes.
- **Tried (2026-12-04)**: one conversation of 4 prompts on Anthropic's wire, `claude-haiku-5-5` and `claude-sonnet-5-5` configured to take text alone. Every Run completed, the second request to the model without images read 2,715 of its 3,009 prompt tokens from the cache, and the first model saw the image again. In each of 4 runs the model without images took the earlier reply about the image for its own guess and said it had made the colors up, under 3 wordings of the line, one of which named the earlier model.
- **Decided (2026-12-04, the maintainer)**: a change of model is an event like a compaction or an interruption, so the model is told of it and the Record keeps it: the new model gets a notice that names the model that wrote the replies above ([F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)).
- **Tried (2026-12-04), with the notice**: in 4 more runs, under 2 wordings of the notice, the model without images still called the earlier reply its own guess, and the first model, back in the conversation, still corrected "its" reply. The notice tells the model what happened; how it reads the earlier replies stays the model's.
- **Open**: the other two wires ([I29: What view has not been tried on](ISSUES.md#i29-what-view-has-not-been-tried-on)); and what the window shows of a viewed image, which waits for the window's turn.
- **For**: [CP5: Tools](ROADMAP.md#cp5-tools), [F3.7: View an image](../features/F3-tools.md#f37-view-an-image).

### [P2][DISCUSSION] How a model finds a detail of an image

- **Seen (2026-12-04)**: with a region in pixels and a zoom of its own choice, a model read 14-pixel print in a corner of a scan of 4,032 by 3,024 pixels in 3 to 8 requests: it read the place off a shrunk overview, and a region cut close missed. Told the tokens of each image, it cut closer still, and missed more.
- **Decided (2026-12-07)**: the tool finds the detail, and the model does not: `view` sends what a shrinking loses in the same call, a region is given in percent, and no call chooses a zoom ([F3.7: View an image](../features/F3-tools.md#f37-view-an-image)). The same print takes 2 requests. `inspect` stays, as the maintainer chose, and its argument alone describes it.
- **Tried (2026-12-07)**: a region in pixels of the file in place of percent, since `claude-haiku-5-5` cut rows out with a command to within 5 pixels. Over 6 runs of the list it missed a row as often, in 3 of the 4 runs that viewed one again, so a region stays in percent.
- **Built (2026-12-07, as the maintainer proposed)**: nothing is drawn on a person's image; where a point lies goes in the text of the result. Each image's line gives the sum from a point of it to percent of the file, and no region missed its row in the 6 runs since ([F3.7: View an image](../features/F3-tools.md#f37-view-an-image)).
- **Not planned (2026-12-07, the maintainer)**: `view` is made good to use, and does not take on every edge case. A place found by a heading that the shrunk image cannot show, such as a column of a wide sheet, is left to the model, which reaches it with regions of its own in 4 to 7 requests ([I29: What view has not been tried on](ISSUES.md#i29-what-view-has-not-been-tried-on)).
- **Built (2026-12-08)**: an image's format and size stand beside its path when a person hands it over, so the model has them at no request ([F2.13: Files handed over with a message](../features/F2-sessions-and-workspaces.md#f213-files-handed-over-with-a-message)).
- **Next**: read the misses on a second long image, one with no row numbers, before anything is built for them.
- **For**: [CP5: Tools](ROADMAP.md#cp5-tools), [F3.7: View an image](../features/F3-tools.md#f37-view-an-image).

### [P2][DISCUSSION] Which events the model is told of

- **Stated (2026-12-04, the maintainer)**: whatever happens outside the model's view, such as a compaction, a change of model or an interruption, is an Event; the Record keeps it, and it is put in the Context where the model needs it, since the model cannot otherwise know that it happened.
- **Today**: the runtime carries such a message as a notice ([F4.4: Notices](../../runtime/FEATURES.md#f44-notices)) and sends 3 of its own, after a reply cut at the output limit, after a reply cut off midway and after the user was away; the harness sends 6, for what a compaction took out of sight, for a change of model, for a Run the person stopped, for a changed rule file, for a changed skill the model had loaded and for a Session that went back past a tool call. A compaction reaches the model as a Segment, a tool call cut by a crash as its result, and a result too large to keep as its start and a line that says how to read the rest. No notice tells a change of effort.
- **Decided (2026-12-04, the maintainer)**: the harness holds the rule. The runtime gives the notice and lists notices for a settings change or an interrupted Run among what it does not plan, which stays as it is; the harness sends its own notices, as it does for a change of model.
- **Measured (2026-12-07), a Run the person stopped**: one run of each case with `claude-haiku-5-5`. Stopped while a tool ran, the call's result is the text `context canceled`, and the model said it could not tell what had canceled the command. Stopped while the reply was written, the next request held the first prompt alone, since a Cut-off reply is never sent to a model; asked whether it had finished the essay, the model wrote the essay again. Two requests to stop one Run before it ended wrote two `abort_requested` Events, and one after it ended wrote none; the window's Stop button sent a request at each press. Since the same day the runtime records one for a Run however many requests come, and the window asks once for a Run.
- **Decided (2026-12-07, the maintainer), the terms**: an Event records what happened, for the readers outside the model. A notice is a message to the model; what triggers it is an Event, or a condition that became true with no Event of its own, such as usage near its limit; and once sent, a notice is itself in the Record as its Events.
- **Decided (2026-12-07, the maintainer), the part that writes notices**: it belongs to the harness and not to the runtime, and it works as a post office does. It takes each letter, registers it and hands it on as written. It does not weigh a letter, merge two, word one or choose when one arrives: the runtime delivers a notice before the next model call.
- **Decided (2026-12-07, the maintainer), a stopped Run**: one stop of a Run is one fact, so its notice is triggered by the Run's end as canceled and not by the request to stop, and a Run has one. Its text says what happened and gives no advice: "The last Run was stopped on request before it finished. A tool call that was running then may have taken effect in part."
- **Built and tried (2026-12-07), a stopped Run**: the harness reads the Run's end among the Events of its Sessions and hands the post office the letter, kind `run_stopped`. One run of each case with `claude-haiku-5-5`: stopped while a tool ran, the model said that the notice says the Run was stopped on request, where before it could not tell what had canceled the command. Stopped while the reply was written, it said it could not see what the stopped Run wrote, and wrote the essay again, since a Cut-off reply is still not sent to it.
- **Compared (2026-12-07), what the model is shown of a cut reply**: 66 runs with `claude-haiku-5-5`, 3 a cell, an essay cut after 2 seconds. With the cut reply left out, the model wrote the essay again in 15 of 15 runs, the notice of a stopped Run or not. Shown the reply, it wrote it again in none, and on "Continue." went on from the cut word. Asked why the reply stopped, it was right in 0 of 6 runs when nothing said why, guessing an output limit; in 4 of 6 with a mark inside the reply's own text, once taking the mark for its own words; and in 6 of 6 with a line after the reply, in the system's place.
- **Read (2026-12-07), four other harnesses**: the Codex CLI, opencode, pi and Claude Code, in their source or their own transcripts. None writes the cause inside the assistant's text. Two tell the model of the interrupt, in a message of its own after the turn; one keeps the cut text and says nothing, and one leaves the cut reply out. All four answer a cut tool call with a result that names the stop.
- **Decided (2026-12-07, the maintainer), a cut reply**: the model is shown the reply as far as it got, followed at once by a line in the system's place that says why it stops there, and every cause is told, a broken stream among them.
- **Built and tried (2026-12-07), a cut reply**: the runtime writes the line as a notice of its own kind, `reply_cut_off`, right after the Cut-off reply, and sends the reply only with it ([F4.4.4: The cut-off notice](../../runtime/FEATURES.md#f444-the-cut-off-notice)); it replaces the runtime's rule that a Cut-off reply is never sent. 12 runs with `claude-haiku-5-5`, 3 a cell: asked whether it had finished, the model said in 3 of 3 that the essay was cut off, and wrote nothing again; on "Continue." it went on from the cut word in 3 of 3; asked why the reply stopped, it named the interrupt in 6 of 6, after a Stop and after an Interrupt.
- **Stated (2026-12-07, the maintainer)**: the Context need not hold the word "notice". The other harnesses write such a line in a tag named for what it says, and the Record alone must keep that it is a notice.
- **Decided (2026-12-07, the maintainer), the tag of a notice**: `system`, a colon and the kind, as in `<system:reply_cut_off>` ([F4.4: Notices](../../runtime/FEATURES.md#f44-notices)). Of 3 forms it is the one that keeps a forged tag escaped with no list of kinds, since one name covers every kind, and the system text names one prefix. A tag of the kind alone needs each Agent to declare its kinds, or leaves a forged one unescaped.
- **Built and tried (2026-12-07), the tag of a notice**: a kind holds only letters, digits, `_` and `-`, and `read_segment` names a notice the same way. The cut-reply cases again, 12 runs a form with `claude-haiku-5-5`: the model answered as wanted in 12 of 12 under `<system:reply_cut_off>`, in 12 of 12 under `<reply_cut_off>` alone, and before in 12 of 12 under `<notice kind="reply_cut_off">`, so the form of the tag changed nothing these cases show.
- **Read by a real model (2026-12-07), every kind under its tag**: one conversation of each. Through the harness, with a reply stopped midway and the model changed, `claude-sonnet-5-5` named `<system:reply_cut_off>`, `<system:run_stopped>` and `<system:model_changed>` and said what each meant. Through the test CLI, `claude-haiku-5-5` named `<system:time_away>` and a service's own `<system:order_update>`. Each request was kept on its way to the provider, the system text and the tools included, and none held the word "notice". The window shows a notice as its text alone, with no tag, in a frame drawn offscreen. The fifth kind, `continue`, reached the model under its tag, and the model wrote its reply again from the start, as it did before the tag changed.
- **Decided and built (2026-12-07), the `continue` notice**: it says where the reply stopped, in one of two texts ([F4.4.2: The continue notice](../../runtime/FEATURES.md#f442-the-continue-notice)). 97 Runs with `claude-haiku-5-5` compared 9 wordings, on an answer of about 900 words cut at 600 tokens and on a question cut while the model reasoned, at 200 tokens. With the one text there was, the long answer was begun again in 11 of 12 continuations and ended whole in 0 of 3 Runs. A text that says to go on from where the reply stops, sent after a reply of reasoning alone, ended 13 of 34 Runs with the provider's stop reason `refusal`, so the Run picks the text by whether the reply it follows held text. The maintainer took the two texts and found them long: of 3 shorter pairs, the 2 shortest ended fewer Runs whole, 5 of 8 and 3 of 8, and the pair that was built did as the long one beside it, 6 Runs a question each: 5 of 6 whole both, and 4 of 6 answered against 3 of 6. On the code as built, the long answer ended whole in 3 of 4 Runs and the question was answered in 3 of 4, with no reply begun again and no refusal.
- **Decided and built (2026-12-08), a call the stop cut**: its result says "This tool call was stopped on request before it finished. It may have taken effect in part.", as the maintainer chose, and the runtime has a sentence for a deadline, for a caller whose context ended and for a call that never started ([specs/events-and-notices.md](../specs/events-and-notices.md#fixed-texts-in-a-tool-result)).
- **Built (2026-12-08), a letter its Daemon did not write**: the next Daemon reads in the Record that the last Run was stopped and that no notice of it waits, and writes the letter before its first Run of the Session. Nothing keeps how far the Events were read, since the Record already says it. A Daemon asked to end while a Run went on lost the letter each time before, as its Runner takes no notice once it drains.
- **Tried (2026-12-08)**: a command stopped with Control+C, and one stopped by the end of its Daemon, one run each with `claude-haiku-5-5` through `gotato-run`. Asked what had happened, the model said both times that the command did not finish and was stopped on request, and quoted the result. The next Run held one notice each time.
- **Kept (2026-12-08)**: a Run stopped in the middle of a reply gets the notice of the cut reply and that of the stopped Run. Each tells a fact of its own, and the post office merges no two letters.
- **Decided and built (2026-12-08), rules and skills**: the maintainer chose a notice for a rule file that changed and for a changed skill the model had loaded, and none for the effort. 41 conversations with `claude-haiku-5-5` compared 5 wordings of the notice for a changed rule by how often the model called its earlier replies wrong: 3 of 5, 2 of 8, 6 of 8, 3 of 10 and 1 of 10, against 5 of 5 with no notice. The fifth was built. It says that the rules changed during the conversation, and not after the replies, since the Agent may have changed the file itself in its last Run.
- **Proposed, not decided**: a notice names the Event that caused it, which the runtime keeps today for its own notices alone; and a notice keeps its data, such as the two models of a change, beside the text the model read.
- **Open**: whether a message from another Session goes through the same part ([CP11: Many agents](ROADMAP.md#cp11-many-agents)). The harness names its signals to a Client notices too (`contract.Notice`), another thing under the same name.
- **Written (2026-12-07)**: every kind of Event and of notice, with what of each Event reaches the model, in one page ([specs/events-and-notices.md](../specs/events-and-notices.md)). A test holds its tables of kinds and 3 of its quoted texts to the code; what reaches the model of each Event is kept true by hand.
- **Built (2026-12-07)**: one place in the code where the kinds of notice and what triggers each are declared together, the package `harness/postoffice`: its table lists the runtime's 2 kinds and the harness's 2, and its Office hands a letter to the runtime as written. The notice of a change of model is built and sent there, its text unchanged.
- **Next**: what is open and proposed above, with the first message between two Sessions.
- **For**: [CP11: Many agents](ROADMAP.md#cp11-many-agents); the rest is built with [CP14: Events and notices](ROADMAP.md#cp14-events-and-notices).

### [P2][DISCUSSION] Which work a sub-agent takes, and how it stays easy to use

- **Asked for (2026-12-09, the maintainer)**: sub-agents that are easy to use in most cases, such as a task that takes long, a long piece of work, a fetch of a page and a web search.
- **Today**: `spawn_agent`, `send_message` and `read_agent` are designed and not built ([F2.9: Multi-agent orchestration](../features/F2-sessions-and-workspaces.md#f29-multi-agent-orchestration)). A long command runs as a background task of the shell ([F3.4: Shell](../features/F3-tools.md#f34-shell)). `web_search` and `web_fetch` return their pages into the Session itself, about 12 KB a search ([F3.12: Search and read the web](../features/F3-tools.md#f312-search-and-read-the-web)). A fork that reads a large file or an image is an idea ([Read a large file or an image in a fork](#p2idea-read-a-large-file-or-an-image-in-a-fork)).
- **Open, the cases**: which work goes to a sub-agent by default and which the Session keeps: a task that takes long, a search with the pages it reads, a sweep of many files, a log.
- **Open, who decides**: the model through the description of `spawn_agent`, a tool that runs in a sub-agent by itself (a search whose pages a sub-agent reads and condenses), or the person.
- **Open, the start**: a fresh sub-agent with a brief, or a fork of the Session that reads its prefix from the cache, chosen by the kind of work.
- **Open, a long sub-agent**: how it reports its progress, whether the Session waits for it or goes on, how its end wakes the Session, and what the window shows of it.
- **Open, the cost**: a sub-agent's cold start and its brief against the Context it saves ([How the Context grows more slowly](#p2discussion-how-the-context-grows-more-slowly)).
- **Next**: settle the cases and how each is measured, before the tests of [CP11: Many agents](ROADMAP.md#cp11-many-agents) are written.
- **For**: [CP11: Many agents](ROADMAP.md#cp11-many-agents), [F2.9: Multi-agent orchestration](../features/F2-sessions-and-workspaces.md#f29-multi-agent-orchestration), [F3.12: Search and read the web](../features/F3-tools.md#f312-search-and-read-the-web).

## Deferred discussions

Each waits for a measurement or for the checkpoint that takes it.

### [P2][DISCUSSION] What bounds the shell tool

- **Today**: no tool is confined. `read`, `write` and `edit` take a path anywhere, and `bash` starts in the Workspace and runs any command, though its service is named Shared Sandbox. On 2026-12-03 the maintainer chose this for now: no sandbox, and as few parts as can be. `write` and `edit` lost their limit to the Workspace and the Scratchpad that day: it stopped nothing a command could not do, and it kept the Agent from configuration outside the Workspace.
- **Open**: what confines the tools, given that no dialog asks for approval and that a detached Run goes on with nobody watching it ([1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)).
- **Moved (2026-12-08)**: a way back after a Run, such as undoing what it changed, has a discussion of its own, [How a person undoes what the Agent changed](#p2discussion-how-a-person-undoes-what-the-agent-changed).
- **Tried (2026-12-03)**: on macOS, a command started under `sandbox-exec` with a profile of one rule wrote inside one folder and could neither write nor delete outside it. Not known: the folders a build or a package manager must write to, and what does the same on Linux.
- **Read (2026-12-04)**: in the source of four agent tools, two confine what a command writes and undo nothing: the Codex CLI starts read-only, and writes to the project and `/tmp` once a project is trusted, under `sandbox-exec` on macOS and bubblewrap on Linux; Anthropic's sandbox-runtime writes nowhere and reaches no network by default, by the same means. opencode confines nothing and undoes the files of each step from a snapshot in a Git repository of its own, for a project in Git alone. pi does neither. None keeps a list of dangerous commands, and with nobody to ask, a command out of bounds fails.
- **Waits for**: [CP8: Servers and remote Sessions](ROADMAP.md#cp8-servers-and-remote-sessions), since a Run there goes on with nobody watching it; on 2026-12-04 the maintainer judged the harness not yet at the stage of a sandbox.
- **For**: [CP8: Servers and remote Sessions](ROADMAP.md#cp8-servers-and-remote-sessions), [F3.4: Shell](../features/F3-tools.md#f34-shell).

### [P2][DISCUSSION] How a person undoes what the Agent changed

- **Today**: nothing is undone. The Record names the files a `write`, an `edit` or a command changed, and keeps nothing of what a file held before ([F3.4: Shell](../features/F3-tools.md#f34-shell)). Going back to an earlier message changes the conversation and no file ([F2.10: Go back to an earlier message](../features/F2-sessions-and-workspaces.md#f210-go-back-to-an-earlier-message)).
- **Put off (2026-12-08, the maintainer)**: it is not built for now, and the release of the window's 0.1 does not wait for it ([F2.11: Undo what the Agent changed](../features/F2-sessions-and-workspaces.md#f211-undo-what-the-agent-changed)).
- **Read (2026-12-08), whether it needs a sandbox**: opencode's does not. For a project in Git, it takes a snapshot of each step into a Git repository of its own, leaves out an untracked file past 2 MB, and puts back files of the project alone. Without a sandbox a way back covers the folder and no more; a sandbox would stop a write outside it before it happens ([What bounds the shell tool](#p2discussion-what-bounds-the-shell-tool)).
- **Read (2026-12-08), the others**: Claude Code keeps the files its edit tools change and none that only a command changed, by its documentation; Gemini CLI takes a snapshot into a Git repository of its own before its two file tools, and is off by default, by its documentation; the Codex CLI removed its undo, by its source.
- **Measured (2026-12-08)**: one run on a Mac, a folder of 11,098 files and 1.6 GB. A clone of the folder, which shares its blocks with the original on APFS, took 1.3 s and 4 MB. A first snapshot into a Git repository of its own took 29.7 s and 1.5 GB, and a second, with nothing changed, 0.04 s. In 6 runs of the task `sort-downloads` the model moved the files with a command and never called `write`, so keeping only what `write` and `edit` change would undo nothing there.
- **Open, what is kept**: a clone of the whole folder, the files that `write` and `edit` change, or snapshots in a Git repository. The clone was proposed and not chosen. A file deleted from the folder frees no disk while a clone holds it, and Linux and Windows need another way where their file system has no clones.
- **Open, what is taken back**: a whole Run, one step of it or one file, and whether the conversation goes back with the files.
- **Open, where it is kept and for how long**: a Session's Scratchpad goes with the Session, and nothing bounds its size ([What the Scratchpad leaves open](#p2discussion-what-the-scratchpad-leaves-open)).
- **Open, what cannot be undone**: a command that reached outside the folder or the machine, which the person is to be told.
- **Next**: the maintainer takes it up again and chooses what is kept.
- **Waits for**: [CP18: A way back](ROADMAP.md#cp18-a-way-back).

### [P2][DISCUSSION] What shape the extension host takes

- **Today**: the harness's services and tools are compiled into the Daemon, and rules and skills swap by snapshot at the next Run ([F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)). The runtime's MCP adapter can hand a Session an MCP server's tools as a ToolSet, but the harness connects no MCP server yet, and nothing starts or stops an extension on demand.
- **Direction under discussion (2026-12-03)**: an extension, an MCP server among them, is a service of the harness like its six, so hot reload, activation and deactivation on demand come from the mechanisms the Daemon already has, with no new one. The table shows each mechanism and what it gives an extension.

  | Mechanism | Today | For an extension |
  |---|---|---|
  | The registry's snapshot | rules and skills swap at the next Run | an extension declared there reloads at the next Run |
  | A start on first use | a Client starts the Daemon when no socket answers | the first Run that uses an extension starts it |
  | The end with the last lease | the Daemon exits when no lease is left | an extension no Run holds stops after a grace period |
  | The old beside the new | an old Daemon finishes its Runs, then ends | an old version serves its Runs to their end, then stops |
  | One contract, any place | the services run in-process on a desk and over the network on a server | an extension of ours compiles in, another's runs as a process of its own, and on a server either is a network service |

- **One process per extension**: every Session shares it, as the MCP Pool shares a server ([F3.5: MCP servers](../features/F3-tools.md#f35-mcp-servers)), so the cost grows with the extensions and not with the Sessions.
- **Why a process for an extension of someone else**: only a process can be stopped with all its memory returned to the system, and fail without the Daemon.
- **Reading (2026-12-03)**: the same small extension loaded 10 times in four ways, on one Mac with Go 1.27.4, one run each. The table shows what each costs.

  | Way | The first | Each more | Once all are stopped |
  |---|---|---|---|
  | A Go process over stdio | 5.3 MB; 2.7 ms to its first reply | 5.3 MB | all returned to the system |
  | WebAssembly under `wazero` v1.12.0, the guest built by Go (1.8 MB) | 34 MB; 299 ms to compile | 2.3 MB | 57 MB still held, against 9.5 MB idle |
  | Go source under the `yaegi` v0.16.3 interpreter | 3.9 MB; 2.8 ms | 1.8 MB | 38.9 MB still held, and a goroutine it started still runs |
  | Go's `plugin` package | not measured: a plugin "is only initialized once, and cannot be closed", and it must be built with the program's exact toolchain and dependencies | | |

- **Beside it**: an idle Node process holds 42 to 44 MB and an idle Bun process 12 MB, the cost of one process per extension in a harness written in TypeScript; the two such harnesses read on 2026-12-03 load their extensions into their own process instead. A WebAssembly guest built by a smaller compiler such as TinyGo may cost much less, not yet measured, and the worth of WebAssembly is its sandbox, an extension reaching only what the host gives it, more than its memory.
- **The hooks of the runtime**: the table shows which of the runtime's Extensions a process could serve, by how the Loop calls them.

  | Extension | Called | From a process |
  |---|---|---|
  | `ToolSource` | per tool call | as MCP already does |
  | an `EventSource` subscriber | per Event, without waiting | as the Events' stream already does |
  | `PreToolUse`, `PostToolUse` | per tool call, waited on | one more round trip per call, its time not yet measured |
  | `ContextBuilder`, `ContextTransformer` | every Turn, waited on | possible, though a change to the prompt's prefix breaks the cache |

- **Open**: the contract of a hook the Loop waits on, since tools have MCP and Events have their stream and nothing yet carries `PreToolUse` between processes; and whether extensions in Go and declarative UI components take this shape.
- **Waits for**: [CP9: MCP servers](ROADMAP.md#cp9-mcp-servers) for an MCP server, and [CP10: Extensions](ROADMAP.md#cp10-extensions) for an extension; it blocks [F7.2: Extensions in Go and UI boundaries](../features/F7-remote-and-extensions.md#f72-extensions-in-go-and-ui-boundaries), and the MCP Pool of [F3.5: MCP servers](../features/F3-tools.md#f35-mcp-servers) takes the start on first use and the end with the last lease when it is built.

### [P2][DISCUSSION] When the file store gives way to SQLite

- **Today**: the Daemon keeps its Sessions in the runtime's file store, one file for each write ([F2.4: Local storage and crash recording](../features/F2-sessions-and-workspaces.md#f24-local-storage-and-crash-recording)). A conversation of 2 Turns left 19 files and 34 Entries, and the Header each file repeats was 37% of their bytes.
- **Decided (2026-12-07, the maintainer), the direction**: SQLite holds the truth. One table holds the Entries and only grows: its key is the Session and the position, and triggers refuse an update and a delete. Every other table is derived and can be dropped and built again from it: the list of Sessions, the references between Sessions, and the text to search. The file store stays in the runtime, for a library user and for tests. The reason is what comes with many agents: a message between Sessions and a reference to a Session need queries, and a log and its index written in one transaction are never out of step, where files and an index beside them are two stores to reconcile. A binary about 7 MB larger is accepted.
- **Measured (2026-12-07)**: on one Mac, with `modernc.org/sqlite` v1.64.0, which needs no cgo. A write of 1.2 KB that survives a power cut took 4.04 ms as a file and 3.97 ms in SQLite, over 200 writes each. 10,000 writes were read back in 171 ms from files and in 33 ms from SQLite, the system's cache likely warm. 10 MB of content took 40 MB on disk as files and 13.5 MB in SQLite. The smallest program grew from 2.4 MB to 9.3 MB, with 10 more modules. In a smallest program a second write to a position was refused by the key, an update and a delete by the triggers, two Sessions were written in one transaction, and a search of text found its row.
- **Costs that stay**: one damaged file reaches every Session; a copy of the data directory taken under a running Daemon may not be whole; a person reads a Record through a tool and not by opening a file; and SQLite's own defects are followed as they are fixed.
- **Open**: how a Session is deleted from a table that only grows; which driver; how an old and a new Daemon share the derived tables during an upgrade; how the Records of the file store move in. Sessions on two machines share no transaction, so a message between Sessions must still bear a second delivery.
- **Waits for**: [CP8: Servers and remote Sessions](ROADMAP.md#cp8-servers-and-remote-sessions), which holds it and comes before [CP11: Many agents](ROADMAP.md#cp11-many-agents).

## Ideas

### [P2][IDEA] The harness as a public Go SDK

- The harness is a Go module of its own with no promise about its API ([013](decisions/013-the-harness-is-a-module-of-its-own.md)); once its interfaces settle through the window, the headless command and a server, give it a versioned contract.

### [P2][IDEA] Tasks that run on a schedule or on an event

- The Daemon's lease model leaves a slot for cron and event listeners, once a person or a team asks for an agent that runs unattended.

### [P2][IDEA] Move a conversation between the desk and a server

- A desk Daemon and a server Daemon share the Record's format and the HTTP and SSE API, so a Session could move between a laptop and a remote node.

### [P2][IDEA] Agents that watch a conversation in the background

- An idle helper Session costs a goroutine and its metadata, so a watcher Agent could audit the Context's growth, check assumptions or summarize a long background task.

### [P2][IDEA] Read a large file or an image in a fork

- **Why (the maintainer, 2026-12-04)**: an image is mostly read for what it tells and used once, and the whole of it carries little the Session needs later. A fork shares the Session's prefix, so it reads the image with the Context from the cache, and hands back a conclusion; the Session keeps a line and goes on, its Context unfilled and its cache whole.
- **Today**: `view` returns an image into the Session itself, and a compaction turns an old image into a line of text ([F3.7: View an image](../features/F3-tools.md#f37-view-an-image)); `spawn_agent` is not built.
- **Open**: what tells the model that a fork is worth it, since the model chooses; an image that is the work itself, such as a screenshot to compare or a page to rebuild, stays in the Session. A lighter way, a `read` that asks the model a question with the prefix and returns text alone, would make a tool call a model, and is not preferred.
- **For**: [CP11: Many agents](ROADMAP.md#cp11-many-agents), [F3.3: Protocol tools](../features/F3-tools.md#f33-protocol-tools).
