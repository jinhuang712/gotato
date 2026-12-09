# Changelog

What changed in Gotato, from the user's side, newest first. An entry is one sentence, and a breaking one names what was and what is.

## Unreleased

### Layers

- Breaking: Every import path changed, because a path now says which unit a package belongs to; a package keeps its name, apart from `gotato`, now `core`, and `model`, now `wire`.

  | 0.3.0, under `github.com/jinhuang712/gotato/` | Now |
  |---|---|
  | `gotato`: the Session, the Loop, the Events and the options | `core` |
  | `gotato`: the Message, the Model and Tool interfaces, `RuntimeError` and the error codes, `Window`, `ModelRetry` | `models` |
  | `model` | `models/wire` |
  | `ref` | `core/ref` |
  | `record`, `store`, `store/storetest`, `profile`, `host` | the same under `runtime/` |
  | the modules `adapter/http` and `adapter/mcp` | the modules `adapters/http` and `adapters/mcp` |
  | `testkit` | not shipped |

- Breaking: `gotato.CoreLimits` is `core.Limits`, and `model.WireAPI` is `wire.API`.
- Breaking: Compaction and read-back left `runtime/record` for a package of their own, `runtime/compaction`, a layer between `store` and `record`, so the Record no longer knows them. Each name keeps its name: `compaction.Compactor` was `record.Compactor`, and so for `CompactPolicy`, `Compact`, `AutoCompact`, the parts (`Trigger`, `Cutter`, `Builder`, `Picker`) with their defaults, `RecapWriter`, `ModelRecap`, `TruncateRecap`, `SegmentStore`, `EntryLog`, `ReadBack`, `DefaultPageBytes`, `Originals`, `OriginalsOf` and the errors `ErrBadPart`, `ErrBadRecap`, `ErrNoOriginal`, `ErrRemoved`, `ErrNoRecapContext` and `ErrNoRecapModel`. `compaction.SpilledBody(ctx, rec, log, spilled)` was the method `rec.SpilledBody(ctx, log, spilled)`, and the text of an error of compaction starts with `compaction:` where it started with `record:`.
- Breaking: The test kit is no longer shipped, so a test that built `testkit.FakeModel` writes a `models.Model` of its own, or points a `wire.Client` at the fake provider `models/wiretest`, which was `internal/fakemodel`.
- Changed: `examples/larkbot` left the repository, and the tag `v0.3.0` keeps it.
- Added: `Runner.Rewind` takes a Session back to where it stood before an earlier user Message that started a Run, in the same Session and also past a compaction, or, with `After` in place of `Before`, to where it stood once the Run that Message started had ended, so a Session goes on from the end of a part it left. It appends the new Event `session_rewound`, a Checkpoint: a Store that decides by itself which Entries are Checkpoints, and not by `Entry.IsCheckpoint`, must count it.
- Breaking: `Runner.Fork` takes a `host.ForkRequest`: `Fork(ctx, host.ForkRequest{SessionID: id, NewID: newID})` was `Fork(ctx, id, newID)`.
- Added: A fork starts from before an earlier user Message with `ForkRequest.Before`, takes metadata of its own with `Metadata`, and with `Clone` copies the history, so it outlives the Session it was made from and goes back to a Message of that history. `message_dropped` has the new whys `rewound` and `forked`.
- Added: A listed Session says how its last Run ended, in `record.Info.LastRun`, and the start of what the Model wrote last in it, in `LastReply`. Both are empty while a Run goes, and the HTTP API lists them as `last_run` and `last_reply`.
- Added: `Runner.SetMetadata` writes a Session's metadata outside a Run, under the Claim and the refusals of a Run with no prompt; before, metadata was set only at creation and with a Run.

### Context

- Breaking: A notice reaches the model as `<system:kind>text</system:kind>`, and text that imitates a tag named `system` is escaped; it reached the model as `<notice kind="kind">text</notice>`. `core.TagNotice` is `core.TagSystem`, and the sentence about tags in the system part names `<system:…>` where it named `<notice>`.
- Breaking: A notice's kind holds only ASCII letters, digits, `_` and `-`, since it names the notice's tag, and any other kind is refused with `invalid_argument`; before, any text was a kind.
- Changed: The continue notice says where the reply stopped, in one of two texts: `core.TruncatedContinuationMidText` asks a reply cut in its text to go on exactly where the text stops, and `core.TruncatedContinuationText`, reworded, asks one that held no text for less reasoning; it had one text for both, after which a real model began its answer again.
- Changed: The system part of every request ends with the sentence about tags, so it is the same through a Session; it gained the sentence with the Session's first notice or Segment, and a provider that binds reasoning to the system part then refused every later request.
- Changed: `read_segment` writes a notice under `[system:kind]`, and leaves a line of someone's text that starts with `[notice]` as written; it wrote `[notice]`, and put a backslash before such a line.
- Breaking: A reply cut off after some text is sent to the model as far as it got, followed by a notice of the reserved kind `reply_cut_off` that says why it stops there: an Interrupt or an Abort, a stream error, a deadline, or no cause; before, a Cut-off reply was never sent to a model, so the next request held the prompt alone. A reply whose stream is sent again gets no notice and is still not sent, and neither is one a Record kept before this change.
- Changed: The estimate counts an image by its pixels, width times height over 750 tokens, or 1,600 tokens when its size cannot be read; it counted its bytes, a 500 KB screenshot as 125,000 tokens.
- Breaking: `context_built` and the inspection's Report carry the request part by part, as `parts`, each a `core.ContextPart` of a kind, a name and tokens; they carried five numbers, `estimate_system_tokens`, `estimate_tool_defs_tokens`, `estimate_segments_tokens`, `estimate_history_tokens` and `estimate_tool_results_tokens`, and `core.ContextEstimate` is gone.
- Added: The parts tell apart each tagged Context block of the instruction, each Tool or ToolSet, each Segment, and the calls and results of each Tool, and `ContextPartKind.Group` says whether a part is fixed, mergeable or closable.
- Added: The Report gives `compact_soft_ceiling_tokens` and `window_tokens` beside `compact_ceiling_tokens`.
- Fixed: The estimate of a request counts the bytes the model reads, once; it counted a Tool Result's text twice, a reasoning signature and the JSON around each Message, and a user message a Segment kept word for word as history.
- Changed: What came after the last reply counts at the rate of the provider's count of the request that reply answered, at most a token a byte; it counted 4 bytes a token.

### Compaction

- Added: A Session past the soft ceiling compacts as soon as its Run ends, or before the next Run's first call when a message came first or the host keeps no warm copy. The soft ceiling is `CompactPolicy.SoftCeilingTokens`, which a Runner takes from the model's price tier, `models.ModelFacts.PriceTierTokens`, or sets to 400K tokens for a model priced alike whose ceiling is higher, unless the Agent sets its own; such a compaction's why is `past_soft_ceiling`, and a stored profile sets it as `compact.soft_ceiling_tokens`.
- Changed: A Run whose message canceled the compaction after the Run before goes on with the Recap that was being written; it asked for a new one, and the person waited for all of it.
- Changed: The kept tail and the Segments' budget count at the provider's rate, taken between two of its counts, which a `Cutter` reads as `CutInfo.TokenRate`; they counted 4 bytes a token, so a tail of 20K tokens was up to 48K on a Claude model.
- Added: `host.CompactPolicyFor` gives the compaction policy a Runner runs for a model, with the window and the soft ceiling filled in, so a service can show at which size its Sessions are compacted.
- Breaking: `AutoCompactor.PendingFor` returns why the next Run compacts, with whether it does; it returned only whether.
- Changed: The Segments' budget is an eighth of the room the lower of the ceiling and the soft ceiling leaves beside the kept tail and 32K tokens the model reads again, 4K to 50K tokens; it was half the ceiling. One Segment holds half of it, `SegmentInfo.BudgetTokens`: past it, the newest of what it closes stays word for word, and before them the user's messages and the refs of what is left out. A talk with no tool calls kept every reply in its first Segment, freed nothing and could end `limit_exceeded`.
- Changed: A Segment with a Recap names the tool calls between two messages by one ref, `calls:<segment>.<group>`, which `read_result` lists; it kept a line for each call, as a Segment with no Recap still does.
- Changed: A message past 1K tokens is folded in a Segment to its start and its end, with its ref between them; one past 2K tokens was cut at its end.
- Changed: A merged Segment keeps the user's messages, the newest up to a quarter of the budget, and the refs of what it leaves out, and drops the notices; it kept its Recap alone.
- Added: `read_segment` with `find` searches the Segments and names the ref of each line it finds, and `ref.Calls` and `Ref.Group` are the third kind of ref.
- Changed: The ask for a Recap says that a reply which calls a tool is thrown away, and its output limit is the model's own when that is above 8,192 tokens; a real model called a tool in place of the Recap, or used the limit up with its reasoning.
- Changed: With no `WarmPolicy.TTL` set, an idle Session stays in memory as long as the model's `CacheRetention`, when that is at least twice the idle lead, and is compacted the lead before its end; it stayed 60 minutes, which a retention of 24 hours now makes 24 hours, so a service that wants 60 sets it.

### Go

- Breaking: Every module needs Go 1.27.4; the root module and `adapter/http` needed Go 1.24, and `adapter/mcp` Go 1.25.

### Monorepo

- Added: The harness (`harness`) and Gotato Desktop (`apps/desktop`) join the repository, each a Go module of its own, and nothing is tagged or released from either yet.

### Runs

- Added: `Runner.Withdraw` takes back a Steer or a FollowUp that still waits for a Run, by the ID `Send` gave, and returns the Message. Its `message_dropped` has the new why `withdrawn`, and a Message that does not wait any more is refused with `invalid_state`.
- Breaking: The first message of a following Run is committed with the source it was queued under, `steer` or `follow_up`; it was `prompt`.
- Fixed: A Run that is asked to stop more than once records one `abort_requested`; it recorded one for each request that came before the Run ended.
- Added: `run_ended` carries `error`, the Message of the error that ended a Run that did not complete, such as a provider's answer to a request it refused; it carried the error's code alone, as `cause`, so a reader of the Events could not tell why a Run failed.
- Fixed: A Tool call that is canceled or past its `ToolCallDeadline` keeps the Content and the Metadata its Tool returns as its context ends, behind a first line that says how the call ended; the core dropped both, and the model read the error alone. A Run waits for it up to half a second, where a canceled Run settled at once.
- Changed: The result of a Tool call that its Run's end cut says what happened in a sentence, in its `SafeError` too: the call was stopped on request, by a time limit or by the end of its caller's context, and may have taken effect in part, or it was not run. It was Go's `context canceled` or `context deadline exceeded`, so match on the result's `Status` and not on that text.

### Streams and the file store

- Added: `text_delta`, `reasoning_delta` and `reply_part_kept` carry `phase`, whether the text is commentary or the answer, when the model's provider says it, and the new delta `tool_call_opened` says the model began to write a tool call.
- Changed: An Instance chooses the warm Session it evicts without reading every one it keeps, which it did after each Run, and a Turn checks and lists its Tools at less cost. A small task takes as long a Turn as in 0.2.0, where it took 1.17 times as long.
- Changed: A Session stream that catches up checks the Record's epoch after each page by the Record's first Entry, and loads the Record only where that Entry does not name the stream's epoch; it loaded the whole Record for each page of 128 Events. A Session of 1,000 Messages in the file store is read to its end in about 0.3 seconds, where it took 2.7.
- Changed: A `FileStore.Log` past the last write its process saw asks for the next write's file alone; it listed the Record's directory, once a second for each idle stream.

## 0.3.0 — 2026-11-29

Gotato 0.3.0 cuts the runtime into one package per layer, with the HTTP API as a module of its own. It needs Go 1.24, and the MCP adapter Go 1.25. A store written by 0.2.0 is not read by 0.3.0, and RUNBOOK.md says how to move. The tag `v0.3.0` keeps the long form of these entries, with the code to move.

### What ships

- **Packages**: `gotato`, `ref`, `record`, `store` with `store/storetest`, `profile`, `model`, `host` and `testkit`.
- **Adapter modules**: `adapter/mcp`, and `adapter/http` for the first time.
- **Outside the promise**: the test CLI (`internal/cmd/gotato`), the workload tools, `examples/larkbot` and `bench/refservice`.

### What was never checked against a real provider

- Everything in the list of 0.2.0 below still holds.
- The live run was not repeated, so the cache hit rate, the token cost, the tool-call success rate and the error rate are from the run of 2026-10-16.
- The scripted benchmarks of 2026-11-27 ran on a machine with other work (load average 4 to 10), so only their allocation counts are exact.
- Against 0.2.0 run beside it, the history tasks took the same time per Turn, and the smallest tasks about 0.01 ms more.
- On 2026-11-28 the final code took 0.96 to 1.02 times as long on the reference tasks as the code those benchmarks measured, with the same allocations to within 5 a task.

### The changes

Package names in the entries are as they were when each change was made, and the first entry under *Library* maps them to the names of the release.

### Runs

- Breaking: `NewSession` refuses a single-valued option given twice with `invalid_argument`, where it took the last one in silence.
- Breaking: `gotato.Transcript` gains `Capabilities() gotato.Capabilities`, which replaces the type assertions for its Journal, `Durable()`, `gotato.SpillKeeper`, `EventSource`, `LoadedToolSource` and `ID()`, and `NewSession` refuses a durable Transcript that lacks a part.
- Changed: A panic in host code (a `Transcript`, `LoadedTools`, `WithRunStart`, an `Advisory`, a subscription filter, `SubscribeUntil`, `EventsAfter`) fails its Run or ends its Subscription, where it ended the process or left the Feed's lock held.
- Fixed: A Run that fails while it commits queued messages no longer loses the other messages it took: they go back to the queue.
- Fixed: A full queue refuses a Steer before `message_queued` is written, where concurrent Steers at the limit could be queued and then rejected.
- Fixed: A Run fails with the write's error when the Journal refuses `model_retried`, `reply_cut_off` or `reply_started`, where the failed write was dropped.

### Sessions

- Breaking: `runner.Sessions(ctx)`, which returned every `session.RecordInfo`, takes a `session.ListQuery{Limit, Cursor}` and returns a `session.ListPage{Infos, Next}`, 100 Sessions at most when `Limit` is 0; `ListOption` is gone.
- Breaking: `GET /v1/sessions` answered a JSON array, and now takes `limit` and `cursor` and answers `{"sessions": […], "next": "…"}`.
- Breaking: A list item, and the answers of `POST /v1/sessions` and `…/fork`, hold the listing columns only, so `seq`, `running`, `busy`, `notices` and `last_run_end` are read from the Session, and a list item also lost `record_epoch`.
- Changed: The HTTP contract version is `"2"` for these breaks, and `GET /healthz` answers `{"contract":"2","ok":true}`.
- Breaking: A Session metadata key under `gotato.` is the Runner's, so `CreateSession`, `RunRequest.Metadata`, `RunRequest.Update` and `POST /v1/sessions` refuse one with `service.ErrReservedKey` (`invalid_argument`), where they took any key.
- Breaking: `service.MetaAgent`, `MetaInstruction`, `MetaCompactCeiling`, `MetaModel`, `MetaCacheKey` and `MetaToolPrefix` are unexported, and a key is read as `service.ReservedPrefix + "agent"`.
- Breaking: The Runner no longer reads the metadata keys `gotato.instruction` and `gotato.compact_ceiling`, so a Session takes another instruction or ceiling from another Agent named in `RunRequest.Agent`.
- Breaking: `runner.CreateSession(ctx, agent, metadata, opts...)` and `CreateSessionExclusive` are `runner.CreateSession(ctx, service.CreateSessionRequest{Agent, ID, Metadata, Messages})`, which returns a `session.RecordInfo`, and `ErrSessionExists` for a taken ID.
- Breaking: `Fork` returns a `session.RecordInfo` and `Record` a `session.Document`, a copy, where both returned a `*session.Record`.
- Breaking: `Runner.Store()` is removed, so a program reads the Store it gave to `service.New`.

### Agent profiles and tasks

- Breaking: `service.Agent.Options`, a list of `gotato.SessionOption`, is gone, and its uses are the typed fields `ToolSets`, `Extensions`, `Sampling` and `ToolSearcher`, so the Runner builds every option.
- Breaking: `service.Agent` is `profile.AgentProfile`, with the same fields less `Warm` and `TimeAwayAfter`, and `service.ToolSet`, `ToolSetMode` and its three constants moved to `profile` with it.
- Breaking: `service.Config.Agents`, whose first Agent was the default, is removed: the Runner takes `Config.Profiles`, a required `profile.Registry`, and `Config.DefaultAgent`.
- Breaking: `Runner.Agents()` and `Runner.Agent(name)` are `Runner.AgentProfiles()` and `Runner.AgentProfile(ctx, name)`, which returns `service.ErrUnknownAgent` where the old call returned `false`.
- Added: The package `profile` holds `AgentProfile`, `TaskSpec`, which only narrows its AgentProfile (`ErrWidens`), the `Catalog`, and the `Registry`, which registers a definition inline or from a store.
- Added: `service.RunRequest.Task` and `RunRequest.TaskSpec` run a TaskSpec in a new Session, which keeps the TaskSpec in its metadata `gotato.task_spec`, and `service.Admission` gained `Task`.
- Added: `host.CreateSessionRequest` gains `Task` and `TaskSpec`, and `POST /v1/sessions` takes `task`, a registered name, so a Session is opened for a TaskSpec when it is created.
- Added: `Runner.Tasks(ctx)` and `GET /v1/tasks` list the registered TaskSpecs by name and Agent.
- Added: `profile.AgentProfile.ReadBack` lets a hosted Agent replace the read-back tool the Runner installs.
- Fixed: `GET /v1/agents` with no AgentProfiles answers `"agents": []`, where it answered `null`.

### Context

- Breaking: `gotato.AssembleRequest`, `modelctx.EstimateTokens`, `modelctx.ReportOf` and `gotato.NewNotice` are no longer exported: a request is inspected with `Session.InspectContext`, `record.Inspect` or `Runner.Inspect`, and a notice is queued with `Session.Notice` or `Runner.Notice`.
- Breaking: `inspect` always reports `compact_ceiling_tokens`, with 0 when the ceiling trigger is off, where the key was left out of the JSON at 0.
- Added: `context_built` and the inspect Report say what part of the Context is what, in five fields: `estimate_system_tokens`, `estimate_tool_defs_tokens`, `estimate_segments_tokens`, `estimate_history_tokens` and `estimate_tool_results_tokens`.

### Compaction

- Breaking: `modelctx.RecapAsk`, `RecapModelRequest`, `ValidateRecap` and `session.SameRecord` are no longer exported, and a Recap writer of your own implements `record.RecapWriter`.
- Breaking: The ref form moved from `internal/text` to the public package `ref`, and `modelctx.ReadResultID` and `ReadSegmentID` are `ref.ReadResult` and `ref.ReadSegment`.
- Breaking: `Record.CloseSegmentAndCheckpoint(why, segment, earlier, tail, compaction)` is `Record.CloseSegment(why, segment, tail, compaction)`, and the Record lists the earlier Segments itself.
- Breaking: `modelctx.Compact(ctx, record, cfg)` and `AutoCompact(record, policy)` are `Compact(ctx, store, compactor, cfg)` and `AutoCompact(store, compactor)`, over a `SegmentStore` and a `Compactor{CompactPolicy, Trigger, Cut, Builder, Recap, Merge}` whose nil part is its default.
- Breaking: `CompactPolicy` keeps only numbers, so `Recap` moved to `Compactor.Recap`, `SegmentSettings` to `CodeSegments`, `TailTokens` to `TailBudget` and `Validate` to `Compactor.Validate`, and `MergeConfig` is gone.
- Breaking: `modelctx.RecapWriter` had `Name` and `WriteRecap`, and gains `WithAgentModel(gotato.Model) RecapWriter` and `Validate() error`, so a writer of your own adds both.
- Breaking: `service.Agent.Compact` was a `modelctx.CompactPolicy` and is a `modelctx.Compactor`, which `Runner.Compact` runs with the overrides of the call's `CompactConfig`.
- Changed: A newly built Segment names each tool result and each kept message by a ref (`→ ok [result:c1]`, `ref msg:m01`), and its header names `read_result(ref)`, so anything that matches the old Segment text breaks.
- Added: The parts of a `Compactor` are Extensions (`Trigger`, `Cutter`, `Builder`, `RecapWriter`, `MergeRecapWriter`, `Picker`), and a part that fails, panics or breaks a rule drops that compaction with `modelctx.ErrBadPart`, never the Run.
- Fixed: The default Builder escapes tags in the `kind` attribute of a service's notice.
- Fixed: An Agent whose `Compact.Recap` is a `*modelctx.ModelRecap` with no Model gets the Agent's Model, where it failed with `ErrNoRecapModel`.
- Fixed: A compaction in the middle of a Run keeps the prompt whole and the Run's last reply with everything after it, where a notice or a Steer after a Turn's tool results could hide those results from the next model call.
- Fixed: A Turn counts as compacted only when a compaction or a merge started in it, where a merge that found nothing to merge used up the Turn's compaction and an overflow after it ended the Run with `context_overflow`.

### Tools

- Breaking: A Tool from `WithTools` or a `ToolSource` may not take an ID or a `Name` under an installed ToolSet's namespace (`files.read` beside the ToolSet `files`): `NewSession` fails with `invalid_argument`, where such a Tool was accepted and then failed every Run.
- Breaking: An Agent whose `Tools`, `ToolSources`, `read_result` and `read_segment` repeat a Tool ID is refused with `invalid_argument`, where the first Tool with the ID was kept and the other dropped in silence.
- Breaking: `search_tools` is a reserved Tool name that `NewSession` refuses for a Tool of your own, where such a Tool worked until a ToolSet offered a catalog.
- Breaking: The `search_tools` line `Also found, not loaded: a, b.` is `Found but not loaded, so do not call them yet; call search_tools with these names first: a, b.`
- Breaking: A failed Tool Result has a code in `ToolResult.Code` and `ToolEnded.Code`, where the reason was a prefix of `SafeError`, and `ErrorCodes()` lists the new `tool_not_loaded`, the code of a call to a catalog Tool the Model had not loaded.
- Breaking: A Session spills a Tool Result only with a `gotato.ReadBack` installed by `gotato.WithReadBack`, whose `PageBytes` is the one page size; `gotato.SpillPageBytes`, `SpillPreviewBytes`, `ReadResultToolID` and the `PageBytes` of `ReadResultConfig` and `ReadSegmentConfig` are gone.
- Breaking: `modelctx.ReadResultTool`, `ReadSegmentTool`, `ResultTools`, `SegmentTools`, `ReadResultConfig` and `ReadSegmentConfig` are replaced by `modelctx.ReadBack{Originals, PageSize, Location}` over `modelctx.Originals`, whose default is `modelctx.RecordOriginals(record, log)`.
- Breaking: The service installs `modelctx.ReadBack` over its store, and offers `read_result` when the Agent has a Tool, a ToolSource or a ToolSet, or a Segment exists, where it offered it by the tools left after the Effect cap and the Session's switches.
- Changed: While a ToolSet is unavailable, a call to a Tool of it and a `search_tools` for it say that the ToolSet is unavailable now, where they said `unknown tool` and `Not found`, and `search_tools` stays in the tool list.
- Changed: A Tool call ends at its `ToolCallDeadline` with `deadline_exceeded` even when the Tool ignores its `ctx`, and its late result is dropped, where such a Tool held the Run until it returned.
- Changed: A Tool's `Spec` is read once, when the Tool is resolved, and a `Spec` that panics fails its source, where it was read on every rebuild of the Tool list and a panic ended the process.
- Changed: Core owns a `ToolResult`'s `CallID`, `Executed`, `Spilled` and `LoadedTools`, where a Tool or a `PostToolUse` could set `LoadedTools` and `Spilled`.
- Changed: `ToolSource`s are asked at once with no lock held, and `WithToolFilter` is asked when the Tools are resolved, where it ran on every rebuild of the Tool list under the locks.
- Changed: A Tool loads when the Tool Result that loads it commits, in one write with its `tool_loaded`, where loads waited for the end of the batch and a failed `search_tools` call still loaded the Tools it named.
- Added: `CoreLimits.SpillPreviewBytes` sets the size of a spilled result's preview, and `modelctx.DefaultPageBytes` names the default page.
- Added: `read_result` also reads a Tool Result that was never spilled, and a Message a Segment kept, by the refs `result:<call_id>` and `msg:<message_id>`.
- Added: `ToolUse.SessionID` names the Session of a call, for a `PreToolUse` that asks a person.

### Model

- Breaking: `gotato.ModelConfig{Temperature, MaxTokens, ReasoningEffort, ReasoningSummary}` is `gotato.Sampling`, and `gotato.ModelConfig{Name, Facts, Sampling}` now describes one model, with `ModelFacts{Window, CacheRetention, RoundReasoning, ThinkingBinding}`.
- Breaking: `gotato.Model` was `Stream` alone and gains `Config() ModelConfig`, so a Model written by hand adds the method, and the zero value is a valid answer.
- Breaking: `gotato.WithModelConfig` is `gotato.WithSampling`, and `ModelRequest.Config` (`"config"` in JSON) is `ModelRequest.Sampling` (`"sampling"`).
- Breaking: `gateway.Window`, `gateway.WindowTokens` and `gateway.WindowUnknown` are `gotato.Window`, `gotato.WindowTokens` and `gotato.WindowUnknown`.
- Breaking: The capability probes `modelctx.ContextWindower`, `CacheRetainer`, `RoundReasoner`, `Unwrapper`, `WindowOf`, `RetentionOf` and `DropsReasoning`, and the Client methods beside them, are deleted, and a caller reads `Model.Config().Facts`.
- Breaking: `gateway.New(gateway.Config{...})`, one flat struct, is `gateway.New(wire, connection, model, opts...)`: a wire API (`ChatCompletions`, `Responses`, `AnthropicMessages`, or a `WireAPI` of your own), a `Connection`, a `gotato.ModelConfig`, and the options `WithRetry` and `WithClassifier`.
- Breaking: Gotato no longer recognizes a provider from its address or a model from its name, so a team that relied on it sets `ModelFacts.RoundReasoning`, `CacheRetention` and `ThinkingBinding` itself.
- Breaking: `gateway.Config`, `NewWithProfile`, `ModelProfile`, `ProfileSet`, `Provider` and `LoadYAML` are removed, so a service builds its Client in Go with `gateway.New`, and only Gotato's test tools read a YAML file.
- Breaking: `Config.BaseURL` is `Connection.Endpoint`, the complete URL with its path; the timeout fields are `gateway.NewHTTPClient(connect, header)`, and `MaxRetries`, `RetryBackoff` and `MaxRetryWait` are `gateway.WithRetry(gateway.Retry{Max, Backoff, MaxWait})`.
- Breaking: `Config.OverflowPhrases` is gone, and a team's wording for "the request was too long" goes in a function that wraps `gateway.DefaultClassifier`, given to `gateway.WithClassifier`.
- Breaking: The Responses wire sends no credential for an empty `APIKey`, as the other wires do, where it refused to build the Client.
- Breaking: A cut stream is reported as `stream interrupted` on every wire, where the text was worded for its wire.
- Breaking: An error the provider sends mid-stream is `Retryable` when its text says rate limit, overloaded or service unavailable, where only its code or type counted.
- Breaking: The `anthropic-version` is `AnthropicMessages.Version`, else a header the Connection sets, else `2023-06-01`, where it was `2023-06-01` unless a header named it.
- Breaking: The chat wire fills `CacheWriteTokens` from `cache_creation_input_tokens` and reads `cache_read_input_tokens` into `CacheReadTokens`, where those tokens were counted as plain input, so a cost sum over `Usage` changes.
- Fixed: A retry after a request that could not be sent waits at most `Retry.MaxWait`, where it waited the whole backoff.

### Store

- Breaking: `session.WithGuard`, `WithHolderCheck`, `WithPublisher`, `WithWaited`, `Writer.SetPublisher`, `Writer.Resume` and `session.WriteTimeout` are no longer exported, and a program without a Runner opens a Record with `store.CreateWriter` or `store.OpenWriter`.
- Breaking: `storetest.Run` and `storetest.Check`, which ran every check against one `session.Store`, are `RunRecords`, `RunLiveness` and `RunLister`, one for each Extension with its own backing.
- Added: `session.NewMemoryStore` and `NewFileStore` take `session.WithClock`, and `RunLiveness` takes `storetest.WithAdvance`, so a Liveness test moves a clock where it slept.
- Breaking: Every stored Event kind is listed once with its Layer, and a kind with no Layer fails the write with `internal_invariant`, where it was silently a log Entry.
- Breaking: `Create` and `Append` take a `session.Header{Epoch, Info}` where they took a `RecordInfo`, which keeps the listing columns only and loses `RecordEpoch`, `Seq`, `Running`, `Busy`, `LastRunEnd` and `Notices`.
- Breaking: `Load` returns `Loaded{Entries, Segments, Seq, Header}` where it returned `Loaded{Facts, Segments, Head, Info}`, and opening a Writer is that one read, with no `Log` and no `ErrConflict`.
- Breaking: The `FileStore` writes `{"entries", "header"}` in each batch file where it wrote `{"entries", "info"}`, so a directory written by an earlier build is not read.
- Breaking: `session.Store` was an interface of eight methods and is `struct{ Records Records; Liveness Liveness }`, with listing in the optional `session.Lister`, so `service.Config{Store: store}` is `service.Config{Store: session.Store{Records: store, Liveness: store}}`.
- Breaking: A store's checks are exported as `session.CheckID` and `session.CheckBatch`, and `session.MaxNameBytes` is gone: only `FileStore` refuses a file name over 200 bytes, where every store did.
- Added: `session.Definitions` is a store of documents by kind and name, with a memory store, a file store and the suite `storetest.RunDefinitions`.
- Fixed: `session.Writer.Write` numbers and stores its Events in one step, where a `Flush` from another goroutine could write them in between and `Write` returned no Events.

### Many instances

- Breaking: `service.Liveness` and `Config.Liveness` are `service.Heartbeat` and `Config.Heartbeat`, with the same fields.
- Breaking: `service.Admission{MaxActiveRuns, MaxActiveSessions, MaxWarmSessions, Queue}` is `service.Bounds` without `MaxActiveRuns`, which is `Config.Admitter: service.Limits{MaxActiveRuns}`, and `service.Admission` now names the Run an `Admitter` is asked about.
- Added: `service.Admitter` is an Extension, `Admit(ctx, Admission, Load) (release func(), err error)`, so a limit per tenant is a few lines of the service's own.
- Breaking: `gotato.CodeNotWriter`, `CodeDraining`, `CodeOverloaded`, `CodeCannotResume` and `CodeAlreadyExists` are `service.Code…` with the same strings, and `service.ErrorCodes()` lists them.
- Breaking: `service.Agent.Warm` and `Agent.TimeAwayAfter` are `service.Config.Warm` and `Config.TimeAwayAfter`, set once for the Runner.
- Fixed: `Runner.Notice` on a draining Runner returns `host.ErrDraining`, where it returned an error that `errors.Is` did not match.
- Fixed: A 5xx answer of the HTTP API names its own status, where every 5xx said "Internal Server Error".

### Events

- Breaking: An Event's Run is stamped when the Event is numbered, so a `message_queued`, `notice_queued`, `message_dropped` or `message_rejected` written outside a Run has no `run_id`, where it took the Run's ID when the call was made.
- Breaking: `Events`, `StreamRun`, `StreamRunAdmitted` and `StreamSession` lost their options tail, and the types `EventsOption`, `StreamRunOption` and `SessionStreamOption`, which held no option, are gone.
- Breaking: Nine Instance Events moved from `gotato` to `service` with their kinds (`RunRequested`, `RunWaiting`, `RunRejected`, `SessionFenced`, `LivenessLapsed`, `SessionDeleted`, `SessionLoaded`, `SessionSaved`, `StoreWriteFailed`), and `gotato.UnmarshalEvent` reads their JSON as an `UnknownEvent`.
- Breaking: A stored Event is sent by the Writer that wrote it, so the publisher given to a `store.Writer` gets every Event the Writer writes, where a live Session sent its stored Events to its Feed itself.
- Added: `message_dropped` has the why `commit_failed`, for the one message a Run took and could not commit.

### MCP adapter

- Breaking: `mcp.WithClientInfo` and `mcp.WithoutNotifications` are removed, and the client behaves as it did when neither was given.
- Added: `WithDefaultEffect(effect)` sets the Effect of a tool whose server sent no annotations, which is `destructive` without it.
- Added: `WithToolFilter(keep)` leaves a tool out, and `WithToolRename(rename)` changes the name the Model sees.
- Added: `WithSequentialWrites()` marks every tool above `read` as `Sequential`.
- Fixed: With `WithListCache`, a tool listing that fails no longer loses the server's `list_changed`, so the next resolution lists again.

### Library

- Breaking: Each package is one layer named for its job, so `session`, `modelctx`, `gateway` and `service` are gone, and every import path changes by this table.

  | Old | New |
  |---|---|
  | `session`: the Record, its Entries, `Header`, `Loaded`, `Claim`, `Document`, `EntryLog`, `ErrNotFound` | `record` |
  | `session.RecordInfo`, `session.RecordOption` | `record.Info`, `record.Option` |
  | `modelctx`, and `modelctx.RecordOriginals` | `record`, and `record.OriginalsOf` |
  | `session`: the Store contract, the stores, the Writer, `CheckID`, `CheckBatch`, the other errors | `store` |
  | `session.StoreOption`, `session/storetest` | `store.Option`, `store/storetest` |
  | `gateway` | `model` |
  | `service` | `host` |
  | `service/httpapi` | `adapter/http`, a Go module of its own, package `http` |

- Changed: The text of an error changes with its package (`session:` is `record:` or `store:`, `gateway:` is `model:`, `service:` is `host:`), and the codes and the stored JSON do not.
- Breaking: The calls only a host makes left the core's API for `internal/hostlink`: `WithFeed`, `WithRunStart`, `WithQueueHandoff`, `WithRequestID`, `Session.TakeQueued`, `Requeue`, `DropQueued`, `Published` and `QueueNotice`, `NewFeed`, `NewInstanceFeed`, every `Feed` method but `Subscribe` and `Close`, `SubscribeVerify`, `SubscribeLabelFilter`, `WithNumber`, `WithSession` and `WithoutBody`.
- Breaking: Exported names that nothing called are gone: `Session.WaitForIdle`, `ModelContext.Clone`, `Queued.Number`, `StopReasonCanceled`, `modelctx.InspectSession`, `modelctx.AutoCompactor.Pending`, `session.FindSpilled`, `Record.FindSpilled`, `modelctx.MergeRequest.Numbers`, `session.CommittedMessages`, `session.NewID` and `gateway.RequestHeaders`.
- Fixed: The binary is 1.6 MB smaller (the reference service builds at 9.0 MB, from 10.6 MB), because the hook-signature check of `WithExtension` names each hook as a constant.

### Examples

- Added: `examples/larkbot` has a streaming card, and takes the Lark `message_id` as the `RequestID`.

## 0.2.0 — 2026-10-29

Gotato 0.2.0 is the first release: a minimal, synchronous, Go-native agent runtime that runs on its own in a small `main` and embeds into running, multi-instance Go services. It needs Go 1.24, and the MCP adapter Go 1.25. Versions 0.1.0 and 0.1.1 of the module path were published by mistake, hold other code, and are retracted.

### What ships

- **Packages**: `gotato`, `session` with `session/storetest`, `modelctx`, `gateway`, `service` with `service/httpapi`, and `testkit`.
- **Adapter module**: `adapter/mcp`.
- **Outside the promise**: the test CLI (`internal/cmd/gotato`), the workload tools, `examples/larkbot` and `bench/refservice`.

### What it promises from now on

- A breaking change to the Go API, the HTTP contract or the Event kinds has a CHANGELOG entry with a before and after.
- Where the cost is low, the old symbol stays for at least one release with a `// Deprecated:` comment.

### What was never checked against a real provider

Gotato runs no tests against real providers: a fake gateway plays one, built from the providers' public wire formats. One live run exists (2026-10-16, one model). The list is for a team to check on its own gateway.

- **The wire APIs**: `openai-chat-completions`, `openai-responses` and `anthropic-messages` are tested on request bytes and against the fake gateway, whose quirks follow the documented shapes, not a provider's live answers.
- **The wording of a refusal as too long**: the wordings are the ones the providers are reported to return, and a team adds another with `overflow_phrases`.
- **Native tool search**: how a provider expands a `tool_reference`, and whether it takes a `cache_control` mark on a tool list that ends in deferred tools.
- **Runtime notices**: whether a provider answers a user turn that holds only a notice.
- **Compaction**: how a model reads a `<tool_calls>` block between a user message and the reply, what a provider needs of the reasoning in a tail kept mid-Run, whether the Segments are read from the cache, and how long a model-written Recap takes.
- **The Recap's quality**: no gateway has run the payments check, so the model-written Recap is off by default.
- **Cache and cost numbers**: the cost per Turn by the Session's age, the first request after an idle return, and the cost and time of a compaction need a provider's cache and prices.
- **MCP servers**: the tests use the MCP SDK's own server, and no other server was tried.
- **Time to a first agent**: not measured, since it needs developers new to Gotato.
