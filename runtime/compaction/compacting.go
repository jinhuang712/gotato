package compaction

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// compacting is one compaction, from its first check to its last write: what
// it works on and by which numbers. It does not change on the way. What it
// closes and what it merges after that each start an attempt of their own.
type compacting struct {
	Compactor

	store SegmentStore
	// limits are the Compactor's numbers in force. After a refusal they hold
	// the limit the provider named.
	limits limits
	// why says why the compaction runs, for its Events.
	why core.CompactionWhy
	// minTokens skips the compaction when the stretch is estimated below it.
	minTokens int
	// context builds the request the next model call would send for the
	// Session as it is now, which a Recap written by a model sends as its
	// prefix. Without it, a ModelRecap fails and the Segment has no Recap.
	context func(context.Context) (models.ModelRequest, error)
	// refused is the request the provider refused as too long. A Recap is then
	// asked for with that request cut to fit (closeRefused).
	refused *models.ModelRequest
	// keepLastTurn keeps at least the latest Turn of inRun in the tail,
	// whatever the Cutter says: the Run's last reply and everything after it
	// (its tool results, a notice, a steer, an interrupt), or on the Run's first
	// Turn all of its Messages, the prompt among them. A compaction in the
	// middle of a Run needs it, since the model call that follows continues
	// from that Turn.
	keepLastTurn bool
	// inRun is the Run in flight, whose latest Turn keepLastTurn keeps.
	inRun models.RunID
	// currentRun is the Run that is starting. Its Messages are not "the latest
	// Run" when the default tail is chosen, so the Run before it stays as it
	// was, and the new Run's Messages follow in the tail.
	currentRun models.RunID
	// cacheKey is the key the Session's requests carry, which the request
	// of a merge's Recap carries too; empty, the Recap Context's is taken.
	cacheKey string
}

// run closes what the Cutter says into a Segment, and merges the oldest
// Segments when they then pass their budget.
func (c compacting) run(ctx context.Context) (Result, error) {
	if isNilStore(c.store) {
		return Result{}, errors.New("compaction: store is nil")
	}
	if err := c.Validate(); err != nil {
		return Result{}, err
	}
	r := read(c.store)
	if c.minTokens > 0 && estimateTokens(r.tail) < c.minTokens {
		return c.skipped(r, CompactReasonBelowMinTokens), nil
	}
	cut, err := c.cutOf(r)
	if err == nil && cut <= 0 {
		return c.skipped(r, CompactReasonNothingToClose), nil
	}
	a := c.begin()
	if err != nil {
		return Result{}, a.fail(err, nil)
	}
	if c.refused != nil && c.Recap != nil {
		return c.closeRefused(ctx, a, r, cut)
	}
	recap, err := a.writeRecap(ctx, r.tail[:cut], c.context)
	if err != nil {
		return Result{}, err
	}
	done, err := a.closeSegment(r, cut, recap)
	if err != nil {
		return Result{}, err
	}
	return c.mergeAfter(ctx, r, done)
}

// skipped is the Result of a Compact that closes nothing, for reason.
func (c compacting) skipped(r reading, reason CompactReason) Result {
	all := r.messages()
	tokens := r.tokens(all)
	return Result{SessionID: c.store.ID(), Reason: reason, MessagesBefore: len(all), MessagesAfter: len(all), TokensBefore: tokens, TokensAfter: tokens}
}

// cutOf asks the Cutter where the tail starts and brings the answer within the
// frame's rules: inside the stretch, at a Turn boundary and, in the middle of a
// Run, no later than the Run's last Turn. It is 0 when nothing is closed.
func (c compacting) cutOf(r reading) (int, error) {
	stretch := r.tail
	info := CutInfo{WindowTokens: c.WindowTokens, CeilingTokens: c.limits.ceiling, TokenRate: max(float64(r.rate), 1), CurrentRun: c.currentRun}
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
		cut = min(cut, lastTurnStart(stretch, c.inRun))
	}
	return cut, nil
}

// closing is a Segment that was closed, and what the merge after it goes by.
type closing struct {
	Result

	// budget is the Segments' budget for this compaction, in estimated tokens:
	// the one in force, or the smaller one the Recap suggested.
	budget int
	// cacheKey is the key of the request that asked for the Recap.
	cacheKey string
}

// closeSegment builds and writes the Segment of the first cut Messages of r's tail,
// with recap.
func (a attempt) closeSegment(r reading, cut int, recap recapOutcome) (closing, error) {
	closed, tail := r.tail[:cut], a.keptTail(r.tail[cut:])
	budget := r.rate.estimated(cmp.Or(recap.suggestedBudgetTokens, a.limits.budget))
	segment, err := a.segmentOf(closed, a.segmentInfo(closed, budget, recap.text))
	if err != nil {
		return closing{}, a.fail(err, recap.usage)
	}
	after := slices.Concat(flatten(r.segments), segment.Messages, tail)
	rec := a.compaction(r, after, recap)
	rec.Segment, rec.ReplacedMessages = segment.Number, len(closed)
	rec.FromMessageID, rec.ToMessageID = closed[0].ID, closed[len(closed)-1].ID
	err = callStore("SegmentStore.CloseSegment", func() error {
		_, err := a.store.CloseSegment(a.why, segment, tail, &rec)
		return err
	})
	if err != nil {
		return closing{}, a.fail(err, recap.usage)
	}
	result := Result{
		SessionID: a.store.ID(), Replaced: true, Compaction: &rec,
		MessagesBefore: len(r.messages()), MessagesAfter: len(after),
		TokensBefore: rec.TokensBefore, TokensAfter: rec.TokensAfter,
	}
	return closing{Result: result, budget: budget, cacheKey: recap.cacheKey}, nil
}

// segmentBudgetDivisor gives one Segment half the Segments' budget, so that a
// merge, which brings the Segments under half of it, leaves the newest whole.
const segmentBudgetDivisor = 2

// segmentInfo is what a Builder is told about the Segment of closed, under
// budget, the Segments' own.
func (c compacting) segmentInfo(closed []models.Message, budget int, recap string) SegmentInfo {
	info := SegmentInfo{
		Number: c.store.NextSegment(), Location: zoneOf(c.Location), Recap: recap, BudgetTokens: max(budget/segmentBudgetDivisor, 1),
		Position: c.store.Position, throughCall: c.ThroughCall,
	}
	if metadata, ok := c.store.(interface {
		Get(key string) (string, bool)
	}); ok {
		info.Get = metadata.Get
	}
	info.From, info.To, _ = stamps(closed, c.store.Position)
	return info
}

// segmentOf asks the Builder for Segment info.Number and makes it the frame's:
// it checks what the Builder returned (checkSegment), appends the Recap
// escaped, and stamps the number, the times, the source and the Message IDs.
func (c compacting) segmentOf(closed []models.Message, info SegmentInfo) (core.Segment, error) {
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
	}, nil
}

// mergeAfter merges the oldest Segments, in a Checkpoint of their own, if the
// Segment just closed took them past their budget. r is the Context as it was
// before that Segment. A merge that fails leaves the Segment just closed in
// place, and the Segments unmerged.
func (c compacting) mergeAfter(ctx context.Context, r reading, done closing) (Result, error) {
	merging := c
	merging.cacheKey = cmp.Or(c.cacheKey, done.cacheKey)
	merge, err := merging.mergeOldest(ctx, r.again(c.store), done.budget)
	if err != nil || !merge.started() {
		return done.Result, err
	}
	done.Merge = &merge
	left := r.again(c.store).messages()
	done.MessagesAfter, done.TokensAfter = len(left), r.tokens(left)
	return done.Result, nil
}

// cloneAll copies Messages deeply, so a part cannot change what the frame keeps.
func cloneAll(messages []models.Message) []models.Message {
	out := make([]models.Message, len(messages))
	for i, message := range messages {
		out[i] = message.Clone()
	}
	return out
}

// keptTail copies the Messages the Context keeps whole after a compaction.
func (c compacting) keptTail(messages []models.Message) []models.Message {
	tail := withoutUsage(messages)
	if c.DropReasoning {
		for i := range tail {
			tail[i] = withoutReasoning(tail[i])
		}
	}
	return tail
}

// withoutUsage copies messages without the usage a reply reported: it counted
// a request the Context no longer is, so it says nothing of the ceiling now.
func withoutUsage(messages []models.Message) []models.Message {
	out := slices.Clone(messages)
	for i := range out {
		out[i].Usage = models.Usage{}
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
