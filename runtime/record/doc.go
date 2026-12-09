// Package record is Gotato's Record: what a Session did, as a log of Entries,
// and the Context the Model reads from it. It does not know where a Record is
// saved: that is package store, which imports this one.
//
// To write a Store adapter, read Entry, Loaded, Info and Header here
// first; the rest of the contract is in package store.
//
// A Record holds the Session's identity, the committed Messages, per-Run
// records, usage, a bounded window of its stored Events, compaction history,
// and free-form application metadata. Once it is stored, it is the Session's
// Event log: every Entry is a stored Event, numbered by its position. Facts,
// which rebuild the Session, and log Entries, which record what happened, are
// both Events (see Entry). A Record implements core.Transcript and
// core.Journal, so a live core.Session commits to it directly, takes its
// ID, and keeps its Events in it:
//
//	r := record.New()
//	s, _ := core.NewSession(ctx, core.WithModel(model), core.WithTranscript(r))
//	s.Prompt(ctx, models.UserMessage("hi"))
//
// A compaction can close a stretch of history into a core.Segment: the
// Record writes it once, and a Checkpoint lists the Segments the Context
// starts with by number, so the Messages that render a Segment are stored once
// and never change. Package compaction decides when and how; the Record only
// keeps what it writes. Tasks, projects, roles, and agent hierarchy are
// application semantics and belong in Metadata.
//
// # The Context
//
// A Session is what happened; a Context is the projection of it that one
// Turn sends to the Model. Within a Session the history is append-only and the
// Model always sees all of it, laid out so provider prompt caches hit:
//
//	system  = instruction                   stable across Runs
//	tools   = visible ToolSpecs, sorted      stable across Turns
//	history = every committed Message        append-only prefix
//
// Nothing that changes every Turn is added: such content is never cached,
// so it costs its full price on every Turn. A fact the model needs now, such
// as the current time, comes from a tool the model calls.
//
// History shrinks only through compaction, an explicit and recorded step that
// closes everything since the last Checkpoint into a Segment and keeps a tail
// as it was. The Messages it closes stay in the store, and so does the full
// body of a Tool Result that was spilled, where the Context holds a preview.
package record
