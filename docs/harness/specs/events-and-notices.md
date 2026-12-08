# Events and notices

Every kind of Event the runtime publishes, every kind of notice a model is sent, and what of each Event reaches the model. How Events are numbered, written and streamed is in the runtime's [specs/events.md](../../runtime/specs/events.md), and how a Context is built in its [specs/context.md](../../runtime/specs/context.md).

## TL;DR

- An **Event** records something that happened, for the readers outside the model: a Client, a service, the Record. There are 48 kinds.
- 33 of them are stored, and they are every kind of line a Record holds: 21 facts, which a rebuild of the Session reads, and 12 log entries, which it does not. 4 are deltas, which are only sent, and 11 belong to an Instance and to no Record.
- A **notice** is a message to the model that says what the user did not say ([F4.4: Notices](../../runtime/FEATURES.md#f44-notices)). An Event triggers it, or a condition that became true with no Event of its own. Once sent, a notice is itself in the Record, as Events of its own.
- The model is sent Messages, Segments, the definitions of tools and the system text, and never an Event as such. So an Event reaches the model only through one of those, and most reach it not at all.
- 9 kinds of notice are built. The harness holds the rule of which notices exist and sends 6; the runtime gives the notice and sends 3 of its own.

## From a fact to the model

The tree shows the one path a fact takes to a model.

```text
A fact happens, or a condition becomes true
└── the runtime writes an Event
    └── the harness reads it, or is handed the condition, and writes a notice by its table of notices
        └── the notice is registered: notice_queued
            └── before the next model call it is delivered: notice_committed
                └── the Context holds it as tagged text, after the Message it follows
```

The part of the harness that writes notices works as a post office does: it takes each letter, registers it and hands it on as written. It does not weigh a letter, merge two, word one, or choose when one arrives. In code it is the package `harness/postoffice`: its table lists the kinds of notice below, and its Office sends the harness's six. The notices of a change of model, of a rule file or of a skill, and of a Session that went back are written where a Run is started, and the notice of a stopped Run when the harness reads the Run's end among the Events of its Sessions, or, when its Daemon stopped first, before the first Run the next Daemon starts in the Session. The notice of a closed Segment is sent at once when a Run is going, and before the Session's next Run otherwise.

## Stored Events that are facts

A rebuild of a Session reads these 21 kinds. The table says when each is published and what of it reaches the model.

| Kind | Published when | What reaches the model |
|---|---|---|
| `session_created` | a Session begins; a load can start here | nothing |
| `session_claimed` | an Instance takes the Session to write it | nothing |
| `session_released` | the Instance lets go | nothing |
| `metadata_changed` | a key of the metadata changes, such as the title or the model | nothing; a change of model is told by the notice `model_changed`, which the harness writes from a comparison and not from this Event |
| `run_started` | a Run begins | nothing |
| `run_ended` | a Run settles as completed, canceled, past its deadline or failed | nothing of its own; a Run that ended as canceled is told to the Session's next Run by the notice `run_stopped` |
| `message_queued` | a message waits for the Loop | nothing until it is committed |
| `message_committed` | a user message enters the Transcript | the message |
| `message_dropped` | a waiting message is dropped | nothing |
| `notice_queued` | a notice is handed in | nothing until it is committed |
| `notice_committed` | a notice enters the Transcript | the notice, as text in a tag named for its kind, such as `<system:run_stopped>` |
| `reply_ended` | a reply finishes | the reply; one cut at the output limit is followed by the notice `continue`, where a Run allows it |
| `reply_cut_off` | a reply's stream breaks, and the text so far is kept | the text so far, followed by the notice `reply_cut_off`, which says why it stops there; a reply whose stream is sent again reaches no model |
| `reply_part_kept` | a part of a reply under way is stored | nothing |
| `tool_started` | a tool call begins | nothing of its own; a call left open when its Instance stopped is answered at the next Run by a fixed text |
| `tool_result_committed` | a Tool Result enters the Transcript | the result |
| `tool_loaded` | a tool's definition is loaded | the definition, among the request's tools |
| `tool_unloaded` | a tool's definition is unloaded | the definition is gone; a later call of the tool is answered by a fixed text |
| `segment_closed` | history is closed into a Segment | the Segment, in place of the Messages it closes; the files, skills and background tasks it took out of sight are told by the notice `segment_closed` |
| `compaction_ended` | a compaction finishes; a load can start here | nothing of its own |
| `session_rewound` | the Session goes back to before an earlier message, or to the end of a part it left; a load can start here | the Messages, the Segments and the loaded tools of that time, and none that came after; when a tool was called since, the notice `session_rewound` |

## Stored Events that are log entries

The Record keeps these 12 kinds, and a rebuild does not read them.

| Kind | Published when | What reaches the model |
|---|---|---|
| `turn_started` | a Turn begins | nothing |
| `turn_ended` | a Turn ends, with its usage | nothing |
| `context_built` | a Context is built, with its parts | nothing |
| `reply_started` | a reply begins | nothing |
| `model_retried` | a model request is sent again | nothing |
| `tool_ended` | a tool call ends, with its status and time | nothing; the result carries the status |
| `tool_result_spilled` | the whole text of a large result is moved out of the Context | the start of the result and a line that says how to read the rest |
| `message_rejected` | a message is refused | nothing |
| `abort_requested` | a stop of the Run is asked for | nothing of its own; a reply the stop cut is told by the notice `reply_cut_off`, and a call the stop cut says so in its result |
| `compaction_started` | a compaction begins | nothing |
| `compaction_failed` | a compaction fails | nothing |
| `extension_failed` | an extension fails | nothing |

## Events that are not stored

A delta is only sent on a stream, and an Instance Event happens where no Claim is held. None of the 15 reaches the model.

| Class | Kinds |
|---|---|
| delta (4) | `text_delta`, `reasoning_delta`, `tool_call_opened`, `tool_progress` |
| Instance, of the agent (2) | `session_unloaded`, `events_skipped` |
| Instance, of the host (9) | `run_requested`, `run_waiting`, `run_rejected`, `session_fenced`, `liveness_lapsed`, `session_deleted`, `session_loaded`, `session_saved`, `store_write_failed` |

## Notices

A notice has a kind, a source and a text. The table lists every kind that is built, with what triggers it.

| Kind | Written by | Triggered by | Text | Status |
|---|---|---|---|---|
| `continue` | the runtime | an Event: a reply cut at the output limit before it acted | one of the two texts below, by where the reply stopped | ✅, off by default |
| `reply_cut_off` | the runtime | an Event: a reply was cut off after some text, and its stream is not sent again (`reply_cut_off`) | one of the four texts below, by what cut the reply | ✅ |
| `time_away` | the runtime | a condition: a message starts a Run after 30 minutes idle | "It has been *how long* since the last message. It is now *the time*." | ✅ |
| `model_changed` | the harness | a condition: the model of the Run about to start is not the one that wrote the replies above ([F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)) | "The model answering this conversation changed from *the first* to *the second*. The replies above were written by *the first*, which was shown the results of its tool calls in full; a result may be shown differently now." | ✅ |
| `rules_changed` | the harness | a condition: a rule file of the Run about to start was added, changed or removed since the Session's last Run ([F4.5: RCU hot reload at the next Run](../features/F4-configuration.md#f45-rcu-hot-reload-at-the-next-run)) | "The rules in *the path* were *added, changed or removed* during this conversation. The replies above were given the earlier rules, which said something else; your instructions hold the current rules." | ✅ |
| `skill_changed` | the harness | a condition: a skill whose text the Context holds was changed or removed since the Session's last Run | "The skill *the name* was *changed or removed* after you loaded it, so its text above is out of date." | ✅ |
| `run_stopped` | the harness | an Event: a Run ended as canceled (`run_ended`), so a Run has one however many times a stop was asked for | "The last Run was stopped on request before it finished. A tool call that was running then may have taken effect in part." | ✅ |
| `session_rewound` | the harness | an Event: the Session went back past a tool call, or was forked from before one (`session_rewound`), so a message stopped at once, changed and sent again brings none | "The conversation went back to this point, and what followed it is not shown. Files and other things that tool calls changed after this point were not changed back." | ✅ |
| `segment_closed` | the harness | an Event: a Segment closed over a changed file or a loaded skill, or while a background task ran (`segment_closed`); a merge brings none | "Segment *n* closed.", then what there is of the files changed in it, 40 at most, the skills loaded in it, and the background tasks that ran when it closed | ✅ |
| a kind of a service's own | a service or an extension | theirs | theirs | ✅ |

Three more facts hold for every notice.

- **Reserved kinds.** `continue`, `reply_cut_off` and `time_away` are the runtime's, and a notice of a service that names one is refused.
- **Sources.** A notice says who wrote it: `gotato` for the runtime's own, `service` for a service's, an extension's and, today, the harness's.
- **Cause.** A notice can name the Event that caused it. Today the runtime fills that for `continue` and `reply_cut_off`, and a service cannot.

The notice of a cut reply goes into the Transcript right after the reply, and the model is sent the reply only with it, so a model never reads half a reply with nothing that says why it is half. The table gives its text by what cut the reply.

| What cut the reply | Text |
|---|---|
| an Interrupt, or a stop of the Run | "The reply above was cut off here due to user interrupt." |
| the model's stream failed, and the Run failed with it | "The reply above was cut off here due to a stream error." |
| a deadline of the model call or of the Run | "The reply above was cut off here due to a time limit." |
| anything else, such as an Instance that stopped while the reply streamed | "The reply above was cut off here." |

A reply of white space alone gets no notice and is not sent, because a provider refuses a request that holds one.

The `continue` notice says where the reply stopped, since a model told only that its reply was cut off begins its answer again. The table gives its text by what the cut reply held.

| What the cut reply held | Text |
|---|---|
| some text | "Your last reply hit the output limit mid-text. Go on exactly where the text stops, and repeat nothing." |
| no text, or white space alone | "Your last reply hit the output limit before any text. Keep your reasoning short this time, then call a tool or write your answer, going on from any part already written above." |

A Daemon that stops between a Run's end and the notice, as one does whose own end stopped the Run, leaves the notice to the next Daemon. The Record says whether it is owed: the last Run ended as canceled, and no such notice waits for the next Run. The notice has two limits. The next Daemon reads the Record from its last Checkpoint, so it does not see a stopped Run that a compaction followed before the first Daemon stopped. And a prompt sent the moment a Run is stopped may reach the model first; the notice then goes in before the next model call of that Run, or of the Run after it.

A Session that goes back keeps the notices that waited at that point, and drops those that came later: a Run that was left behind and had been stopped is told to no model, unless the conversation goes on from that Run. The notices of a change of model, of a rule file and of a skill are written anew, by what the last Messages the Context then holds were written with.

Each rule file and each skill that changed has a notice of its own. A Session keeps a short hash of each rule file and skill of its last Run in its metadata, under `versions`, so a change is told once, also by another Daemon. A skill the model has not loaded is not told, nor one whose text a compaction took out, since the model loads it before it follows it. A change of effort is told to no model: it changes how the provider runs the model, and nothing the model has to know.

## Fixed texts in a Tool Result

Some facts reach the model as the text of a result and not as a notice, because they are about one call. The table lists the fixed ones.

| When | Text |
|---|---|
| the Instance stopped while the call ran | "The instance running this tool stopped before the tool finished. Whether the tool took effect is unknown." |
| the Instance stopped before the call started | "This tool call was not run: the instance stopped before it started." |
| the call named a tool that was not loaded | "*The tool* was not loaded, so this call did not run. It is loaded now; call it again." |
| the result was too large to keep in the Context | "[Result cut: *size*, *n* pages. Read it page by page with read_result(ref=*the ref*, page=1); the preview is only the start of page 1.]" |
| a stop of the Run was asked for while the call ran | "This tool call was stopped on request before it finished. It may have taken effect in part.", and after it what the tool returned, such as what a command had printed |
| a deadline of the Run passed while the call ran | "This tool call was stopped by a time limit before it finished. It may have taken effect in part.", and after it the same |
| the context of the Run's caller ended while the call ran | "This tool call was stopped before it finished. It may have taken effect in part.", and after it the same |
| the Run ended before the call started | "This tool call was not run: the Run ended before it started." |

## What a notice looks like

In the Record a notice is two Entries: `notice_queued` holds its kind, its source and its text, and `notice_committed` holds the Message of the role `notice` and the number of the first. The two notices the runtime commits where they happen, `continue` and `reply_cut_off`, never wait, so each is a `notice_committed` alone. In the Context it is that Message, its text inside a tag named `system`, a colon and the kind, such as `<system:model_changed>`. The Context holds no word "notice": the Record, the Events and the Message's role keep it. A kind names its tag, so it holds only letters, digits, `_` and `-`, and a notice with any other kind is refused. The system text tells the model that text inside `<system:…>`, `<segment>`, `<tool_calls>` and `<recap>` tags is written by the system, and text that imitates one of them in a user's words or a result is escaped, whatever follows `<system`.

Each of the three wire APIs sends a notice as tagged text in a user turn. A model that takes a system message in the middle of a conversation is sent a notice as one on the Anthropic wire, with the same text, where its provider takes one: right after a prompt or a Tool Result, and last or before a reply. So the harness's six, which follow a prompt or a Tool Result, go as a system message, and `reply_cut_off` and `continue`, which follow a reply, stay text in the user turn. The catalog states the fact for 8 of Anthropic's models, and a team states it for a model of its own provider ([F4.1: Model and provider](../features/F4-configuration.md#f41-model-and-provider)).

## A namesake

The harness also names its signals to a Client notices: a line on the Daemon's events route that tells a Client to read something again. Its kinds are `sessions`, `tasks` and `catalog`. It is not a message to a model and is in no Record.

## Keeping this page true

A test of the package `harness/postoffice` holds this page to the code, so a change that leaves one behind fails the checks of the harness. It reads the kinds of Event from the code of the agent and of the host, with the class each type states and the layer the Record gives it, and compares them with the three tables of Events and the counts above. It compares the table of notices with the post office's, kind by kind, with who writes each and what triggers it. And it looks for the two texts of `continue` and the text of five of the harness's and of the call an Instance's stop cut, as the code sends them.

It does not read the column of what reaches the model, the texts of `time_away` and `segment_closed`, which are built from what happened, or the four texts of `reply_cut_off` and the seven other fixed texts of a Tool Result, which the code keeps to itself; those are kept true by hand.
