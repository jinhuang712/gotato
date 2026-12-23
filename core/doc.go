// Package core is the Gotato Core: the live Session, its Loop and the
// contracts it runs against. The values of one agent (a Message, a Model and
// its request, a Tool, a RuntimeError) are declared in package models, and a
// caller names them there.
//
// NewSession builds a Session from an Agent's parts, given as options. Prompt
// runs one Run: the Session commits Messages to a Transcript, asks a
// ContextBuilder for the ModelContext of each Turn, streams the Model, executes
// the requested Tools, and repeats until the Model stops calling Tools or a
// limit, a TurnStopper, or cancellation ends the Run. Extensions hook into the
// stages of a Turn, and every step is an Event: a value of a Go type of its
// own, such as RunStarted or TextDelta, that a caller reads from a Subscription
// (Session.Subscribe, SubscribeRun). A stored Event is written before it is
// sent, and the Session never waits for a subscriber.
//
//	s, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTools(tools...))
//	if err != nil {
//	    return err
//	}
//	defer s.Close(ctx)
//	result, err := s.Prompt(ctx, models.UserMessage("hello"))
//
// Steer and FollowUp add the user's words to a Run in flight. What is not the
// user's words goes in as a notice, a Message of its own kind (RoleNotice):
// Session.Notice queues one, it is committed right before the next model call,
// and it starts no Round and no Run. The model reads it as
// <system:kind>…</system:kind>, the kind being the notice's own.
//
// Session Records and stores, context strategies, Tool registries, providers,
// and the host layer live in sibling packages that build on these
// contracts.
//
// # Where things are
//
// The files stand in four layers, from the bottom up. A file may use what
// its own layer or a lower one declares, never a higher one; TestFileLayers
// (layers_test.go) holds every file to its layer.
//
//  1. Values: what a Session, its Events and its Tools are made of. types.go
//     (RunResult, RunStatus, RunMetrics), id.go and duration.go, contextpart.go
//     (the size of a request by part), model.go (the Sampling a Session sends),
//     tool.go (PublicError), toolschema.go (a Tool's JSON schema), events.go and
//     eventkinds.go (every Event type and its kind, held there by
//     TestEventsAreDeclaredInOneFile), eventheader.go and eventcodec.go (the
//     Header and the JSON form), errors.go (how a failure becomes a RuntimeError,
//     and how a call into host code is made), limits.go, segment.go (Segment and
//     compaction values), tags.go, clone.go and validate.go.
//  2. The Extensions: the interfaces a team implements to extend Gotato, and the
//     values they are given. extensions.go holds them all. Most replace a default
//     (ToolSource, ToolSearcher, ContextBuilder, Transcript, Journal,
//     EventSource, ReadBack), and six wrap the Loop at a fixed stage
//     (TurnPreparer, ContextTransformer, MessageConverter, PreToolUse,
//     PostToolUse, TurnStopper). TestExtensionsAreDeclaredInOneFile
//     (extensions_test.go) fails when an exported interface is declared
//     elsewhere.
//  3. Mechanism that needs no Session: parts a caller can read without it.
//     transcript.go (the Transcript a Session keeps in memory), journal.go
//     (storing Events before they are sent), feed.go, subscription.go and
//     forwarder.go (Feed, Subscription), context.go (the default ContextBuilder),
//     controlqueue.go (the messages that wait), extensionset.go (running the
//     Extensions that wrap the Loop), toolset.go (holding ToolSets),
//     toolintake.go (taking Tools in) and bm25.go (ranking for Tool search).
//  4. The Session and its Loop, and everything that runs on them. session.go
//     (Session, NewSession, Prompt), sessionoptions.go (every SessionOption),
//     sessionconfig.go (what they collect) and sessionlifecycle.go (Close, the
//     command loop). run.go (the Run in flight, Abort), loop.go, turn.go and
//     modelcall.go (its Turns), runend.go (its one end), pause.go (Pause,
//     Resume), queue.go (Steer, FollowUp, and how any message begins to wait),
//     notice.go (Notice), commit.go (how a message gets into the Transcript),
//     inbox.go (what waits for a Run and outlives it) and handoff.go (how a host
//     passes that on). request.go (the Model's request), estimate.go (its size by
//     part), reply.go (reading the Model's reply), history.go and eventwrite.go
//     (what a Turn writes), inspect.go (InspectContext) and spill.go (a long
//     result kept out of the Context). For
//     Tools toolview.go (the Tools at one moment), toolcatalog.go (how a view is
//     made), toolregistry.go and toolrefresh.go (asking the host for them),
//     toolsource.go (what a caller reads of them), pick.go and callthrough.go
//     (finding and running the Tools a request does not declare), toolplan.go,
//     toolbatch.go, toolgroup.go and toolworker.go (the calls of a reply, from
//     their check to their results). hostlink.go has the calls the core hands to
//     its host, see internal/hostlink.
//
// A SessionOption is declared in sessionoptions.go even when it configures a
// part of layer 3, because it names sessionConfig, which belongs to layer 4. A
// file of layer 4 may use any file below it, and the files inside one layer may
// use each other. knownBackEdges in layers_test.go lists the uses that point
// up; it is empty, and it may only shrink.
//
// A Session is built from parts that each do one job, declared in the file of
// their job: def and host (session.go), life (sessionlifecycle.go), run
// (run.go), events (eventwrite.go), history (history.go), tools
// (toolregistry.go) and queue (controlqueue.go). Three have a lock, taken in
// this order: events, run, queue. The lock of the events is held while the
// Journal writes and the Feed sends, so that Events go out in the order of
// their numbers; no other call into host code is made under a lock. A part is
// read and tested alone, and the Session calls them in order.
//
// The names, in the order a reader needs them:
//
//   - Must know: Agent, Session, Run, Model, Tool, Message, Event, Instance.
//   - May need: Runner, Store, Record, Transcript, Context, Turn, Steer,
//     FollowUp, Abort, Continue, Effect, ToolSet, Compaction, Segment, Recap,
//     Limits, Notice, Subscription.
//   - For extenders: Extension and its stages, ContextBuilder, ModelContext,
//     ContextBlock, Journal, EventSource, Feed, ToolSource, ToolSearcher,
//     MergedSegment, CacheAnchor.
//
// The Session, its Events and its Tool registry stay one package because they
// refer to each other: a Session emits Events and runs Tools, and its Events
// carry the Session's own values. The values they share with a program that
// only calls a model (a Message, a Model, a Tool) refer to nothing above them,
// so they live below, in models.
package core
