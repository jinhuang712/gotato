package compaction

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// CompactConfig is what one Compact call changes about the Compactor it runs.
// The numbers it sets (CompactPolicy) replace the Compactor's for this call
// when they are not zero, so an on-demand merge can name a Segment budget of
// its own.
type CompactConfig struct {
	CompactPolicy
	// KeepMessages is the number of most recent Messages to keep in the tail,
	// for this call: it replaces the Compactor's Cutter with
	// TailBudget{KeepMessages: n}. The cut moves forward to a Turn boundary so
	// a tool call keeps its result. 0 leaves the Cutter as it is.
	KeepMessages int
	// MinTokens skips the compaction when the stretch since the last
	// Checkpoint is estimated below it. 0 always compacts.
	MinTokens int
	// Recap replaces the Compactor's RecapWriter for this call; nil leaves it.
	Recap RecapWriter
}

// compactCall is one call of Compact: the Compactor and the things only a
// caller that runs a compaction inside a Run or a Session's life knows.
// AutoCompactor sets all of them; service sets the Recap context and the
// reason through CompactOption.
type compactCall struct {
	Compactor
	// minTokens skips the compaction when the stretch is estimated below it.
	minTokens int
	// context builds the request the next model call would send for the
	// Session as it is now, which a Recap written by a model sends as its
	// prefix. Without it, a ModelRecap fails and the Segment has no Recap.
	context func(context.Context) (models.ModelRequest, error)
	// overflowRequest is the refused ModelRequest of an overflow compaction,
	// so closeOverflow can strip the kept tail (and retreat the cut if needed)
	// to ask for a warm Recap on the cached prefix.
	overflowRequest *models.ModelRequest
	// keepLastTurn keeps at least the latest Turn of run in the tail,
	// whatever the Cutter says: the Run's last reply and everything after it
	// (its tool results, a notice, a steer, an interrupt), or on the Run's first
	// Turn all of its Messages, the prompt among them. A compaction in the
	// middle of a Run needs it, since the model call that follows continues
	// from that Turn.
	keepLastTurn bool
	// run is the Run in flight, whose latest Turn keepLastTurn keeps.
	run models.RunID
	// cacheKey is the key the Session's requests carry, which the request
	// of a merge's Recap carries too; empty, the Recap Context's is taken.
	cacheKey string
	// currentRun is the Run that is starting. Its Messages are not "the latest
	// Run" when the default tail is chosen, so the Run before it stays as it
	// was, and the new Run's Messages follow in the tail.
	currentRun models.RunID
	// why says why the compaction runs, for its Events: on demand (the
	// default), past the ceiling, on an overflow, or before the Session
	// leaves memory.
	why core.CompactionWhy
	// started is when compaction_started was emitted for the current Segment.
	started time.Time
}

// CompactOption sets something about a Compact call that the CompactConfig
// does not hold: what only the caller that knows the Session's life can say.
type CompactOption func(*compactCall)

// WithRecapContext gives Compact the func that builds the request the next
// model call would send for the Session as it is now, which a Recap written
// by a model (ModelRecap) sends as its prefix, so the provider's cache is
// read. host.Runner sets it. Without it, a ModelRecap fails and the
// Segment has no Recap (Compaction.RecapError says so).
func WithRecapContext(build func(context.Context) (models.ModelRequest, error)) CompactOption {
	return func(c *compactCall) { c.context = build }
}

// WithCompactionWhy says why the compaction runs, for its Events: on demand
// (the default), past the ceiling, on an overflow, or before the Session
// leaves memory.
func WithCompactionWhy(why core.CompactionWhy) CompactOption {
	return func(c *compactCall) { c.why = why }
}

// CompactReason says why a compaction closed nothing, in Result.Reason.
type CompactReason string

const (
	// CompactReasonBelowMinTokens means the stretch since the last Checkpoint is
	// below CompactConfig.MinTokens.
	CompactReasonBelowMinTokens CompactReason = "below_min_tokens"
	// CompactReasonNothingToClose means the kept tail covers the whole stretch.
	CompactReasonNothingToClose CompactReason = "nothing_to_close"
)

// Result reports a Compact call. Compaction is present only when a Segment
// was closed (Replaced is true); Reason says why not otherwise.
type Result struct {
	SessionID      string           `json:"session_id"`
	Replaced       bool             `json:"replaced"`
	Reason         CompactReason    `json:"reason,omitempty"`
	MessagesBefore int              `json:"messages_before"`
	MessagesAfter  int              `json:"messages_after"`
	TokensBefore   int              `json:"tokens_before"`
	TokensAfter    int              `json:"tokens_after"`
	Compaction     *core.Compaction `json:"compaction,omitempty"`
	// Merge reports the merge of the oldest Segments that followed the Segment's
	// closing, when the Segments passed their budget: merged, or why not
	// (MergeReasonRecapFailed, MergeReasonWriteFailed). It is absent when the
	// Segments fit their budget.
	Merge *MergeResult `json:"merge,omitempty"`
}

// Compact closes everything since the last Checkpoint, less a kept tail, into
// a Segment built by the Compactor's Builder (by default the user's Messages and
// each Run's final reply word for word, an over-long one folded, and then one
// ref for the tool calls between two of them and the Recap the Compactor's
// writer writes, or a line per tool call with no Recap). It appends the Segment (a
// segment_closed Entry) and the Checkpoint that lists it (the compaction_ended
// Event) in one step, between a compaction_started and, when the write fails,
// a compaction_failed. The Messages it closes stay in the store, and a load
// starts after them. It must not run while a Run is using the Session
// (AutoCompact runs it at the sanctioned point).
//
// The kept tail starts at a Turn boundary, so a tool call is never separated
// from its result (see Compactor). The loaded Tools the Segment called and
// the kept tail calls stay loaded; the others are unloaded, each with a
// tool_unloaded Event (why: compaction).
//
// A Recap that fails leaves the Segment without one (Compaction.Recap is
// "none" and Compaction.RecapError says why; the usage of a model call that
// was made is still recorded). A stretch below cfg.MinTokens, or one the tail
// covers whole, is left as it is and returns a Result with Replaced false and
// a Reason. A Compactor that cannot work as set (Compactor.Validate) is an
// error before anything is compacted. A part that fails or breaks the frame's
// rules (ErrBadPart) drops the compaction, with an error.
func Compact(ctx context.Context, store SegmentStore, c Compactor, cfg CompactConfig, opts ...CompactOption) (Result, error) {
	c.CompactPolicy = c.overriddenBy(cfg.CompactPolicy)
	if cfg.Recap != nil {
		c.Recap = cfg.Recap
	}
	if cfg.KeepMessages > 0 {
		c.Cut = TailBudget{KeepMessages: cfg.KeepMessages}
	}
	call := compactCall{Compactor: c, minTokens: cfg.MinTokens}
	for _, opt := range opts {
		opt(&call)
	}
	return runCompact(ctx, store, call)
}

// cloneAll copies Messages deeply, so a part cannot change what the frame keeps.
func cloneAll(messages []models.Message) []models.Message {
	out := make([]models.Message, len(messages))
	for i, message := range messages {
		out[i] = message.Clone()
	}
	return out
}

// contextOf returns the Messages the Context holds: the Segments' and the tail.
func contextOf(store SegmentStore, segments []core.Segment) []models.Message {
	return slices.Concat(flatten(segments), store.Tail())
}

// failCompaction publishes the compaction_failed Event of a compaction that was
// dropped, and returns err.
func failCompaction(store SegmentStore, why core.CompactionWhy, err error, usage *models.Usage, started time.Time) error {
	store.Emit(core.CompactionFailed{
		Header: sessionHeader(store), Why: why, Cause: causeOf(err), Error: errorText(err),
		RecapUsage: usage, ElapsedMS: elapsedMillis(started),
	})
	return err
}

// elapsedMillis returns the milliseconds elapsed since started, or 0 when
// started is zero.
func elapsedMillis(started time.Time) float64 {
	if started.IsZero() {
		return 0
	}
	return float64(time.Since(started)) / float64(time.Millisecond)
}

// cutOf asks the Cutter where the tail starts and brings the answer within the
// frame's rules: inside the stretch, at a Turn boundary and, in the middle of a
// Run, no later than the Run's last Turn. It is 0 when nothing is closed.
func (c compactCall) cutOf(store SegmentStore, stretch []models.Message) (int, error) {
	info := CutInfo{WindowTokens: c.WindowTokens, CeilingTokens: c.EffectiveCeilingTokens(), TokenRate: tokenRateFor(store, stretch), CurrentRun: c.currentRun}
	cutter := c.cutter()
	raw, err := callPart("Cutter", func() (int, error) { return cutter.Cut(cloneAll(stretch), info), nil })
	if err != nil {
		return 0, err
	}
	if raw < 0 || raw > len(stretch) {
		return 0, fmt.Errorf("%w: the Cutter returned %d for a stretch of %d Messages", ErrBadPart, raw, len(stretch))
	}
	cut := turnCut(stretch, raw)
	if c.keepLastTurn {
		cut = min(cut, lastTurnStart(stretch, c.run))
	}
	return cut, nil
}

// segmentOf asks the Builder for Segment info.Number and makes it the frame's:
// it checks what the Builder returned (checkSegment), appends the Recap
// escaped, and stamps the number, the times, the source, the Message IDs and the
// loaded Tools the Segment called.
func (c compactCall) segmentOf(closed []models.Message, info SegmentInfo, loaded []string) (core.Segment, error) {
	builder := c.builder()
	built, err := callPart("Builder", func() (core.Segment, error) { return builder.Build(cloneAll(closed), info) })
	if err != nil {
		return core.Segment{}, err
	}
	built.Number = info.Number
	if err := checkSegment(built, closed); err != nil {
		return core.Segment{}, err
	}
	messages := cloneAll(built.Messages)
	if info.Recap != "" {
		recap := taggedPart(core.TagRecap, numberAttr(info.Number), text.EscapeTags(info.Recap))
		if n := len(messages); n > 0 && messages[n-1].Role == models.RoleUser {
			messages[n-1].Parts = append(messages[n-1].Parts, recap)
		} else {
			messages = append(messages, models.Message{Role: models.RoleUser, Parts: []models.ContentPart{recap}})
		}
	}
	for i := range messages {
		messages[i].ID = models.MessageID(text.SegmentMessageID(info.Number, i+1))
	}
	_, _, source := stamps(closed, info.Position)
	return core.Segment{
		Number: info.Number, From: info.From, To: info.To, Source: source,
		Messages: messages, ToolCalls: slices.Clone(built.ToolCalls), Recap: info.Recap,
		LoadedTools: toolsCalled(closed, loaded),
	}, nil
}

// runCompact is Compact with the caller's options already applied.
func runCompact(ctx context.Context, store SegmentStore, call compactCall) (Result, error) {
	if isNilStore(store) {
		return Result{}, errors.New("compaction: store is nil")
	}
	if err := call.Validate(); err != nil {
		return Result{}, err
	}
	segments := store.Segments()
	stretch := store.Tail()
	all := slices.Concat(flatten(segments), stretch)
	if call.minTokens > 0 && estimateTokens(stretch) < call.minTokens {
		return skippedResult(store, all, CompactReasonBelowMinTokens), nil
	}
	if call.why == "" {
		call.why = core.CompactionWhyOnDemand
	}
	cut, err := call.cutOf(store, stretch)
	if err != nil {
		call.started = time.Now()
		store.Emit(core.CompactionStarted{Header: sessionHeader(store), Why: call.why})
		return Result{}, failCompaction(store, call.why, err, nil, call.started)
	}
	if cut <= 0 {
		return skippedResult(store, all, CompactReasonNothingToClose), nil
	}
	call.started = time.Now()
	store.Emit(core.CompactionStarted{Header: sessionHeader(store), Why: call.why})
	if call.why == core.CompactionWhyOverflow && call.overflowRequest != nil && call.Recap != nil {
		return call.closeOverflow(ctx, store, all, stretch, cut)
	}
	return call.closeStretch(ctx, store, all, stretch, cut)
}

// closeStretch closes the first cut Messages of stretch, the tail that ends
// all, into a Segment, once compaction_started was emitted.
func (call compactCall) closeStretch(ctx context.Context, store SegmentStore, all, stretch []models.Message, cut int) (Result, error) {
	recap, err := writeRecap(ctx, store, call, stretch[:cut], call.why)
	if err != nil {
		return Result{}, err
	}
	result, budget, err := call.closeSegment(store, all, stretch, cut, recap)
	if err != nil {
		return Result{}, err
	}
	return call.mergeAfterClose(ctx, store, budget, result)
}

// closeSegment builds and writes one Segment for stretch[:cut] with recap,
// returning its Result and Segment budget without running a merge yet.
func (call *compactCall) closeSegment(store SegmentStore, all, stretch []models.Message, cut int, recap recapOutcome) (Result, int, error) {
	closed := stretch[:cut]
	tail := call.keptTail(stretch[cut:])
	loaded := store.LoadedTools()
	rate := savedTokenRate(store, stretch)
	budget := atRate(cmp.Or(recap.suggestedBudgetTokens, call.effectiveBudget()), rate)
	info := SegmentInfo{Number: store.NextSegment(), Location: call.location(), Recap: recap.text, BudgetTokens: max(budget/segmentBudgetDivisor, 1), Position: store.Position}
	if metadata, ok := store.(interface{ Get(string) (string, bool) }); ok {
		info.Get = metadata.Get
	}
	info.From, info.To, _ = stamps(closed, store.Position)
	segment, err := call.segmentOf(closed, info, loaded)
	if err != nil {
		return Result{}, 0, failCompaction(store, call.why, err, recap.usage, call.started)
	}
	kept := keptTools(loaded, segment.LoadedTools, tail)

	after := slices.Concat(all[:len(all)-len(stretch)], segment.Messages, tail)
	rec := call.closedCompaction(closed, all, after, recap, segment.Number)
	rec.TokenRate, rec.LoadedTools = rate, kept
	rec.TokensBefore, rec.TokensAfter = scaleTokens(rec.TokensBefore, rate), scaleTokens(rec.TokensAfter, rate)
	rec.ElapsedMS = elapsedMillis(call.started)
	if _, err := callStore("SegmentStore.CloseSegment", func() (core.Segment, error) {
		return store.CloseSegment(call.why, segment, tail, &rec)
	}); err != nil {
		return Result{}, 0, failCompaction(store, call.why, err, recap.usage, call.started)
	}
	emitUnloaded(store, loaded, kept)
	call.cacheKey = cmp.Or(call.cacheKey, recap.cacheKey)
	return Result{
		SessionID: store.ID(), Replaced: true, Compaction: &rec,
		MessagesBefore: len(all), MessagesAfter: len(after),
		TokensBefore: rec.TokensBefore, TokensAfter: rec.TokensAfter,
	}, budget, nil
}

// closedCompaction builds the Compaction record for one closed Segment.
func (call compactCall) closedCompaction(closed, all, after []models.Message, recap recapOutcome, segment int) core.Compaction {
	before, _ := json.Marshal(all)
	encoded, _ := json.Marshal(after)
	return core.Compaction{
		At:                    time.Now().UTC(),
		ReplacedMessages:      len(closed),
		FromMessageID:         closed[0].ID,
		ToMessageID:           closed[len(closed)-1].ID,
		Recap:                 recap.name,
		RecapError:            recap.failure,
		RecapErrorText:        recap.failureText,
		RecapUsage:            recap.usage,
		Segment:               segment,
		TokensBefore:          estimateTokens(all),
		TokensAfter:           estimateTokens(after),
		BytesBefore:           len(before),
		BytesAfter:            len(encoded),
		CeilingTokens:         call.EffectiveCeilingTokens(),
		SoftCeilingTokens:     max(call.SoftCeilingTokens, 0),
		SuggestedBudgetTokens: recap.suggestedBudgetTokens,
		RecapElapsedMS:        recap.elapsedMS,
	}
}

// segmentBudgetDivisor gives one Segment half the Segments' budget, so that a
// merge, which brings the Segments under half of it, leaves the newest whole.
const segmentBudgetDivisor = 2

// emitUnloaded emits a tool_unloaded Event for each loaded Tool not kept.
func emitUnloaded(store SegmentStore, loaded, kept []string) {
	for _, id := range loaded {
		if !slices.Contains(kept, id) {
			store.Emit(core.ToolUnloaded{Header: sessionHeader(store), ToolID: id, Why: core.ToolUnloadedWhyCompaction})
		}
	}
}

// mergeAfterClose merges the oldest Segments, in a Checkpoint of their own,
// if the Segment just closed took them past budget. A merge that fails
// leaves the Segment just closed in place, and the Segments unmerged.
func (call compactCall) mergeAfterClose(ctx context.Context, store SegmentStore, budget int, result Result) (Result, error) {
	merge, err := merging{store: store, c: call.Compactor, why: call.why, cacheKey: call.cacheKey}.oldest(ctx, budget)
	if err != nil {
		return result, err
	}
	if merge.Merged || merge.Error != "" {
		result.Merge = &merge
		merged := contextOf(store, store.Segments())
		result.MessagesAfter, result.TokensAfter = len(merged), scaleTokens(estimateTokens(merged), tokenRateFor(store, nil))
	}
	return result, nil
}

// skippedResult is the Result of a Compact that closes nothing, for reason.
func skippedResult(store SegmentStore, all []models.Message, reason CompactReason) Result {
	tokens := estimateTokens(all)
	return Result{SessionID: store.ID(), Reason: reason, MessagesBefore: len(all), MessagesAfter: len(all), TokensBefore: tokens, TokensAfter: tokens}
}

// recapSkippedOverflow is the Compaction.RecapError of a compaction that ran
// because the provider refused a request as too long, and whose Recap needs the
// Context: that request would be refused again, so the writer is not asked.
const recapSkippedOverflow = "skipped_overflow"

// recapEmpty is the Compaction.RecapError of a writer that returned no text.
const recapEmpty = "empty_recap"

// recapOutcome is what writeRecap found: the writer's name and the text,
// "none" and empty when there is no Recap, the usage of the model call if one
// was made, and failure, the reason a Recap that was asked for is missing
// (empty when there is no writer). failureText holds any public error message.
type recapOutcome struct {
	name, text, failure, failureText string
	suggestedBudgetTokens            int
	usage                            *models.Usage
	// cacheKey is the key of the Context the Recap was asked after.
	cacheKey  string
	elapsedMS float64
}

// recapCause names a Recap writer's failure for Compaction.RecapError: its
// code, or model_failure for an error that has none.
func recapCause(err error) string {
	var runtime *models.RuntimeError
	var overflow interface{ ContextOverflow() bool }
	switch {
	case errors.As(err, &runtime) && runtime != nil:
		return string(runtime.Code)
	case errors.As(err, &overflow) && overflow.ContextOverflow():
		return string(models.CodeContextOverflow)
	case errors.Is(err, context.DeadlineExceeded):
		return string(models.CodeDeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return string(models.CodeCanceled)
	}
	return string(models.CodeModelFailure)
}

// writeRecap asks the Recap writer for the Recap of the closed Messages. A
// Recap that fails costs the Segment its Recap, not the compaction, and the
// outcome says why; only a canceled ctx is an error, after a
// compaction_failed Event.
func writeRecap(ctx context.Context, store SegmentStore, call compactCall, closed []models.Message, why core.CompactionWhy) (recapOutcome, error) {
	out := recapOutcome{name: "none"}
	if call.Recap == nil {
		return out, nil
	}
	recapStart := time.Now()
	request := RecapRequest{Segment: store.NextSegment(), Closed: cloneAll(closed), From: stretchStart(closed, store.Position), Location: call.Location}
	if why != core.CompactionWhyOverflow {
		request.SegmentBudgetTokens = call.adviceLimit()
	}
	built, contextErr := recapContext(ctx, call.context)
	request.Context = built
	if built != nil {
		out.cacheKey = built.CacheKey
	}
	var message models.Message
	var writeErr error
	if contextErr == nil {
		message, writeErr = guardedCall2(ctx, call.Recap.WriteRecap, request)
	}
	out.elapsedMS = elapsedMillis(recapStart)
	out.usage = usagePtr(message.Usage)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return recapOutcome{}, failCompaction(store, why, ctxErr, out.usage, call.started)
	}
	text := strings.TrimSpace(models.TextOf(message))
	switch {
	case contextErr != nil:
		out.failure = recapCause(contextErr)
		out.failureText = errorText(contextErr)
	case errors.Is(writeErr, ErrNoRecapContext) && why == core.CompactionWhyOverflow:
		out.failure = recapSkippedOverflow
	case writeErr != nil:
		out.failure = recapCause(writeErr)
		out.failureText = errorText(writeErr)
	case text == "":
		out.failure = recapEmpty
	default:
		out.name, out.text = call.Recap.Name(), text
		out.suggestedBudgetTokens = historyBudget(message, request.SegmentBudgetTokens)
	}
	return out, nil
}

func recapContext(ctx context.Context, build func(context.Context) (models.ModelRequest, error)) (*models.ModelRequest, error) {
	if build == nil {
		return nil, nil
	}
	request, err := guardedCall(ctx, build)
	return &request, err
}

func usagePtr(u models.Usage) *models.Usage {
	if u == (models.Usage{}) {
		return nil
	}
	return &u
}

// keptTail copies the Messages the Context keeps whole after a compaction.
func (call compactCall) keptTail(messages []models.Message) []models.Message {
	tail := make([]models.Message, 0, len(messages))
	for _, message := range messages {
		if call.DropReasoning {
			message = withoutReasoning(message)
		}
		// The usage a reply reported was for the request that Context no
		// longer is, so it no longer counts toward the ceiling.
		message.Usage = models.Usage{}
		tail = append(tail, message)
	}
	return tail
}

// keptTools returns the loaded Tools the closed Segment called or the kept
// tail calls, in the order they were loaded. A Tool of a ToolSet the Agent
// installed active is not among the Record's, and stays visible whatever this
// returns.
func keptTools(loaded, used []string, tail []models.Message) []string {
	out := []string{}
	for _, id := range loaded {
		if slices.Contains(used, id) || len(toolsCalled(tail, []string{id})) > 0 {
			out = append(out, id)
		}
	}
	return out
}

// withoutReasoning returns message without its reasoning Parts.
func withoutReasoning(message models.Message) models.Message {
	reasoning := func(part models.ContentPart) bool { return part.Kind == models.ContentKindReasoning }
	if !slices.ContainsFunc(message.Parts, reasoning) {
		return message
	}
	message = message.Clone()
	message.Parts = slices.DeleteFunc(message.Parts, reasoning)
	return message
}
