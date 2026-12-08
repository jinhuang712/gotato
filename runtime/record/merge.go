package record

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// MergeReason says why a merge did nothing, or failed, in MergeResult.Reason.
type MergeReason string

const (
	// MergeReasonUnderBudget means the Segments together fit their budget.
	MergeReasonUnderBudget MergeReason = "under_budget"
	// MergeReasonNothingToMerge means fewer than two Segments, so none can be
	// merged.
	MergeReasonNothingToMerge MergeReason = "nothing_to_merge"
	// MergeReasonRecapFailed means the Recap of the merge could not be written,
	// and nothing was merged.
	MergeReasonRecapFailed MergeReason = "recap_failed"
	// MergeReasonWriteFailed means the Record could not be written, and nothing
	// was merged.
	MergeReasonWriteFailed MergeReason = "write_failed"
	// MergeReasonPickFailed means the Compactor's Picker failed, panicked or
	// returned a count the frame refuses (fewer than two Segments, or more than
	// there are), and nothing was merged.
	MergeReasonPickFailed MergeReason = "pick_failed"
)

// minMergeSegments is the fewest Segments a merge replaces.
const minMergeSegments = 2

// mergeDigestName is the Recap name recorded for a merge whose Recap is the
// digest built by code.
const mergeDigestName = "digest"

// MergeResult reports a merge. Merged is true only when the
// Segments were merged; Reason says why not otherwise.
type MergeResult struct {
	Merged bool        `json:"merged"`
	Reason MergeReason `json:"reason,omitempty"`
	// Error says why the Recap or the write failed, in text a client may read:
	// a foreign error is not copied into it.
	Error string `json:"error,omitempty"`
	// BudgetTokens is the Segments' budget in force, in estimated tokens, and
	// SegmentTokens what the Segments held before.
	BudgetTokens  int `json:"budget_tokens"`
	SegmentTokens int `json:"segment_tokens"`
	// Segment is the number of the merged Segment, and Replaced the numbers
	// of the Segments it stands for.
	Segment  int   `json:"segment,omitempty"`
	Replaced []int `json:"replaced,omitempty"`
	// Recap names what wrote the merged Recap: the writer, or "digest".
	Recap      string        `json:"recap,omitempty"`
	RecapUsage *models.Usage `json:"recap_usage,omitempty"`
	// TokensBefore and TokensAfter estimate the whole Context around the
	// merge.
	TokensBefore int `json:"tokens_before,omitempty"`
	TokensAfter  int `json:"tokens_after,omitempty"`
}

// mergeOldest merges the oldest Segments of the Context into one merged
// Segment when the Segments together pass budget, in estimated tokens (0 means
// segmentsBudget of the ceiling in force). The Compactor's Picker says how
// many of the oldest to take, two or more; the merged Segment, which keeps their
// numbers in <segment n="1-3">, holds one Recap and opens the Context. If the
// Context already opens with a merged Segment, it is the first to merge, and its
// Recap goes into the new one. The Segments it replaces stay in the log,
// readable by their own numbers (read_segment). The Segments left, and the
// tail, keep their bytes.
//
// The Recap comes from the Compactor's Recap when it is a MergeRecapWriter
// (ModelRecap asks the model from the Recaps alone, validated by the five-heading
// rules), else from mergeDigest. A Recap that fails, a Picker that fails or
// breaks the rules, or a write that fails, leaves the Segments unmerged: the
// result says so, and the error is nil. Only a Run stopped during the merge
// returns an error. The merge is one Checkpoint, a compaction_started and a
// compaction_ended Event, or a compaction_failed.
//
// It must not run while a Run is using the Session.
func mergeOldest(ctx context.Context, store SegmentStore, c Compactor, budget int, why core.CompactionWhy) (MergeResult, error) {
	if isNilStore(store) {
		return MergeResult{}, errors.New("record: store is nil")
	}
	if budget <= 0 {
		budget = c.effectiveBudget()
	}
	if why == "" {
		why = core.CompactionWhyPastBudget
	}
	segments := store.Segments()
	result := mergeSizes(segments, budget)
	if result.Reason != "" {
		return result, nil
	}
	return merging{store: store, c: c, why: why}.run(ctx, segments, result)
}

// mergeSizes is the MergeResult of segments before a merge: their size against
// budget, with the reason no merge is needed, if none is.
func mergeSizes(segments []core.Segment, budget int) MergeResult {
	result := MergeResult{BudgetTokens: budget}
	for _, segment := range segments {
		result.SegmentTokens += estimateTokens(segment.Messages)
	}
	switch {
	case result.SegmentTokens <= budget:
		result.Reason = MergeReasonUnderBudget
	case len(segments) < minMergeSegments:
		result.Reason = MergeReasonNothingToMerge
	}
	return result
}

// run merges the oldest of segments, which pass result's budget: it asks the
// Picker how many, writes their Recap and commits the merge.
func (m merging) run(ctx context.Context, segments []core.Segment, result MergeResult) (MergeResult, error) {
	store, why := m.store, m.why
	count, err := m.pick(segments, result.BudgetTokens)
	if err != nil {
		store.Emit(core.CompactionStarted{Header: sessionHeader(store), Why: why})
		return m.fail(result, MergeReasonPickFailed, causeOf(err), err), nil
	}
	if count == 0 {
		result.Reason = MergeReasonNothingToMerge
		return result, nil
	}
	replaced := segments[:count]

	store.Emit(core.CompactionStarted{Header: sessionHeader(store), Why: why})

	recapName, recap, recapErr, err := m.recap(ctx, cloneSegments(replaced), &result)
	if err != nil {
		return result, err
	}
	if recapErr != nil {
		cause := models.CodeModelFailure
		if errors.Is(recapErr, ErrBadRecap) {
			cause = models.CodeModelProtocolFailure
		}
		return m.fail(result, MergeReasonRecapFailed, cause, recapErr), nil
	}
	return m.commit(result, segments, count, recapName, recap), nil
}

// pick asks the Compactor's Picker how many of the oldest segments to merge,
// and refuses a count a merge cannot take.
func (m merging) pick(segments []core.Segment, budget int) (int, error) {
	picker := m.c.picker()
	count, err := callPart("Picker", func() (int, error) { return picker.Pick(cloneSegments(segments), budget), nil })
	if err == nil && (count < 0 || count == 1 || count > len(segments)) {
		err = fmt.Errorf("%w: the Picker returned %d for %d Segments; a merge replaces two or more of the first", ErrBadPart, count, len(segments))
	}
	return count, err
}

// cloneSegments copies Segments deeply, so a part cannot change what the frame
// keeps.
func cloneSegments(segments []core.Segment) []core.Segment {
	out := make([]core.Segment, len(segments))
	for i, segment := range segments {
		out[i] = segment.Clone()
	}
	return out
}

// merging is one merge of the oldest Segments: the store it writes, the
// Compactor it runs and why it runs.
type merging struct {
	store SegmentStore
	c     Compactor
	why   core.CompactionWhy
}

// recap writes the Recap of the merge: the model's when the Compactor's
// Recap is a MergeRecapWriter, else the digest. It records the model call's
// usage in result. recapErr is a Recap that failed or broke the rules, which
// leaves the Segments unmerged; err is a canceled ctx, after a
// compaction_failed Event.
func (m merging) recap(ctx context.Context, replaced []core.Segment, result *MergeResult) (name, recap string, recapErr, err error) {
	store, c, why := m.store, m.c, m.why
	writer, ok := c.Recap.(MergeRecapWriter)
	if !ok {
		return mergeDigestName, mergeDigest(replaced, c.Location), nil, nil
	}
	message, writeErr := guardedCall2(ctx, writer.WriteMergeRecap, MergeRequest{Segments: replaced, Location: c.Location})
	if ctxErr := ctx.Err(); ctxErr != nil {
		store.Emit(core.CompactionFailed{Header: sessionHeader(store), Why: why, Cause: causeOf(ctxErr)})
		return "", "", nil, ctxErr
	}
	if message.Usage != (models.Usage{}) {
		usage := message.Usage
		result.RecapUsage = &usage
	}
	if writeErr == nil {
		recap, writeErr = validateRecap(models.TextOf(message))
	}
	if writeErr != nil {
		return "", "", writeErr, nil
	}
	return writer.Name(), recap, nil, nil
}

// commit builds the merged Segment from the first count segments and
// writes it with its Checkpoint. A write that fails leaves the Segments
// unmerged and says so in the result.
func (m merging) commit(result MergeResult, segments []core.Segment, count int, recapName, recap string) MergeResult {
	store, c, why := m.store, m.c, m.why
	replaced := segments[:count]
	tail := store.Tail()
	before := slices.Concat(flatten(segments), tail)
	merged := buildMerged(store.NextSegment(), replaced, recap, c.Location, result.BudgetTokens/mergedWordsDivisor)
	for i := range tail {
		// The usage a reply reported was for a request that is no more.
		tail[i].Usage = models.Usage{}
	}
	after := append(append(slices.Clone(merged.Messages), flatten(segments[count:])...), tail...)
	beforeBytes, _ := json.Marshal(before)
	afterBytes, _ := json.Marshal(after)
	rendered := 0
	for _, segment := range replaced {
		rendered += len(segment.Messages)
	}
	rec := core.Compaction{
		At:               time.Now().UTC(),
		ReplacedMessages: rendered,
		Recap:            recapName,
		RecapUsage:       result.RecapUsage,
		Segment:          merged.Number,
		Merged:           merged.Numbers(),
		TokensBefore:     estimateTokens(before),
		TokensAfter:      estimateTokens(after),
		BytesBefore:      len(beforeBytes),
		BytesAfter:       len(afterBytes),
		CeilingTokens:    c.EffectiveCeilingTokens(),
		LoadedTools:      store.LoadedTools(),
	}
	numbers := make([]int, count)
	for i, segment := range replaced {
		numbers[i] = segment.Number
	}
	if _, err := callStore("SegmentStore.MergeSegments", func() (core.Segment, error) {
		return store.MergeSegments(why, merged, numbers, tail, &rec)
	}); err != nil {
		return m.fail(result, MergeReasonWriteFailed, causeOf(err), err)
	}
	result.Merged, result.Reason = true, ""
	result.Segment, result.Replaced = merged.Number, merged.Numbers()
	result.Recap = recapName
	result.TokensBefore, result.TokensAfter = rec.TokensBefore, rec.TokensAfter
	return result
}

// fail emits the compaction_failed Event of a merge and returns result
// with the reason and the error text.
func (m merging) fail(result MergeResult, reason MergeReason, cause models.ErrorCode, err error) MergeResult {
	m.store.Emit(core.CompactionFailed{Header: sessionHeader(m.store), Why: m.why, Cause: cause})
	result.Reason, result.Error = reason, publicMergeError(reason, err)
	return result
}

// publicMergeError is the text of a failed merge that MergeResult carries to
// a caller, and from there to a client. A Recap writer and a Store are
// foreign, and their errors may hold a host, a query or a secret, so only what
// the error chooses to make public is kept: its PublicError text, or a
// RuntimeError, whose Message is written to be read. Any other error is a
// fixed text for its reason; the error itself is not kept.
// [SECURITY] a Recap writer's or Store's error can carry a host, a query or a secret that a client must not read.
func publicMergeError(reason MergeReason, err error) string {
	fallback := "the merge could not be written"
	switch reason {
	case MergeReasonRecapFailed:
		fallback = "the Recap failed"
	case MergeReasonPickFailed:
		fallback = "the Picker failed"
	}
	var runtime *models.RuntimeError
	if errors.As(err, &runtime) && runtime != nil {
		fallback = runtime.Error()
	}
	return core.PublicText(err, fallback)
}

// flatten returns the rendered Messages of segments, in order.
func flatten(segments []core.Segment) []models.Message {
	var out []models.Message
	for _, segment := range segments {
		out = append(out, segment.Messages...)
	}
	return out
}

// mergedWordsDivisor makes the user's Messages a merged Segment keeps at most a
// quarter of the Segments' budget, so a merge always brings them under it.
const mergedWordsDivisor = 4

// buildMerged renders the merged Segment number for segments: its header, the
// user's Messages with the refs of what is left out between them, the newest
// within most tokens, then the Recap, in tags that carry the range it stands
// for. The Record freezes the Messages when it closes the Segment, so every
// instance sends the same bytes.
func buildMerged(number int, segments []core.Segment, recap string, loc *time.Location, most int) core.Segment {
	if loc == nil {
		loc = time.UTC
	}
	merged := core.Segment{Number: number, Recap: recap}
	for _, segment := range segments {
		absorbSegment(&merged, segment)
	}
	first, last := merged.Merged[0].Source, merged.Merged[len(merged.Merged)-1].Source
	// [DATA-LOSS] a stretch that spans two Records, or two epochs of one, cannot be read back as one source.
	if first.RecordRef == last.RecordRef {
		merged.Source = core.SegmentSource{RecordRef: first.RecordRef, FromNumber: first.FromNumber, ToNumber: last.ToNumber}
	}

	label := rangeLabel(merged.Numbers())
	attrs := [][2]string{{"n", label}}
	if !merged.From.IsZero() {
		attrs = append(attrs, [2]string{"from", merged.From.In(loc).Format(time.RFC3339)})
	}
	if !merged.To.IsZero() {
		attrs = append(attrs, [2]string{"to", merged.To.In(loc).Format(time.RFC3339)})
	}
	var out messageList
	out.add(models.RoleUser, taggedPart(core.TagSegment, attrs,
		fmt.Sprintf("Segments %s, merged. The user's messages are kept, the newest when they are many; the recap stands for\neverything else. read_segment(n) returns each of them in full, for n in %s; read_result(ref) returns\nwhat a ref stands for: a reply of yours, or a list of tool calls. read_segment(find=\"text\") searches them.", label, label)))
	out.add(models.RoleUser, newestWords(mergedWords(segments), most)...)
	out.add(models.RoleUser, taggedPart(core.TagRecap, [][2]string{{"n", label}}, text.EscapeTags(recap)))
	for i := range out.messages {
		out.messages[i].ID = models.MessageID(text.SegmentMessageID(number, i+1))
	}
	merged.Messages = out.messages
	return merged
}

// mergedWords lists what a merge keeps of the Messages that render segments: the
// user's Messages and a service's notices as they are, with the line of one that
// was folded, and one line with the refs of the replies and the groups of tool
// calls between two of them.
func mergedWords(segments []core.Segment) []models.ContentPart {
	var out []models.ContentPart
	for _, segment := range segments {
		for _, message := range segment.Messages {
			if message.Role == models.RoleAssistant {
				out = append(out, leftOut(segment.Number, message)...)
			} else {
				out = append(out, saidIn(message)...)
			}
		}
	}
	return out
}

// saidIn returns the Parts of a Segment's user Message that a merge keeps: the
// user's words and the lines that hold a ref. A notice told a fact of its
// moment, which is past.
func saidIn(message models.Message) []models.ContentPart {
	var out []models.ContentPart
	for _, part := range message.Parts {
		tag, about := part.Metadata[core.MetaTag], part.Metadata[metaRef]
		if tag == "" || tag == core.TagSegment && about != "" {
			out = append(out, part)
		}
	}
	return out
}

// leftOut is the line that stands for an assistant Message of the Segment
// numbered number: the refs of its replies and its groups of tool calls.
func leftOut(number int, message models.Message) []models.ContentPart {
	var refs []string
	for _, part := range message.Parts {
		about := part.Metadata[metaRef]
		if about != "" && part.Metadata[core.MetaTag] != core.TagSegment {
			refs = append(refs, about)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	last, _ := ref.Parse(refs[len(refs)-1])
	return []models.ContentPart{withRef(taggedPart(core.TagSegment, numberAttr(number), "left out: "+strings.Join(refs, " ")), last)}
}

// newestWords returns the last of parts that fit in most tokens.
func newestWords(parts []models.ContentPart, most int) []models.ContentPart {
	left := most * bytesPerToken
	from := len(parts)
	for from > 0 && len(parts[from-1].Text) <= left {
		from--
		left -= len(parts[from].Text)
	}
	return parts[from:]
}

// absorbSegment adds segment to merged: its range, its times and the loaded
// Tools it called.
func absorbSegment(merged *core.Segment, segment core.Segment) {
	if len(segment.Merged) > 0 {
		merged.Merged = append(merged.Merged, segment.Merged...)
	} else {
		merged.Merged = append(merged.Merged, core.MergedSegment{Number: segment.Number, From: segment.From, To: segment.To, Source: segment.Source})
	}
	if merged.From.IsZero() || (!segment.From.IsZero() && segment.From.Before(merged.From)) {
		merged.From = segment.From
	}
	if segment.To.After(merged.To) {
		merged.To = segment.To
	}
	for _, id := range segment.LoadedTools {
		if !slices.Contains(merged.LoadedTools, id) {
			merged.LoadedTools = append(merged.LoadedTools, id)
		}
	}
}
