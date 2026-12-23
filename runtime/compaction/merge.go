package compaction

import (
	"cmp"
	"context"
	"fmt"
	"slices"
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

// mergeDigestName is the Recap name recorded for a merge whose Recap is the
// digest built by code.
const mergeDigestName = "digest"

// MergeResult reports a merge. Merged is true only when the
// Segments were merged; Reason says why not otherwise.
type MergeResult struct {
	Merged bool        `json:"merged"`
	Reason MergeReason `json:"reason,omitempty"`
	// Error says why the Picker, the Recap or the write failed, in text a client
	// may read: a foreign error is not copied into it.
	Error string `json:"error,omitempty"`
	// BudgetTokens is the Segments' budget in force and SegmentTokens what the
	// Segments held before, both in estimated tokens (bytes over 4).
	BudgetTokens  int `json:"budget_tokens"`
	SegmentTokens int `json:"segment_tokens"`
	// Segment is the number of the merged Segment, and Replaced the numbers
	// of the Segments it stands for.
	Segment  int   `json:"segment,omitempty"`
	Replaced []int `json:"replaced,omitempty"`
	// Recap names what wrote the merged Recap: the writer, or "digest".
	Recap string `json:"recap,omitempty"`
	// RecapUsage is what the model call that wrote the merged Recap used.
	RecapUsage *models.Usage `json:"recap_usage,omitempty"`
	// TokensBefore and TokensAfter size the whole Context around the merge, in
	// the provider's tokens, as those of a Result do.
	TokensBefore int `json:"tokens_before,omitempty"`
	TokensAfter  int `json:"tokens_after,omitempty"`
}

// started reports whether the merge started an attempt: one that found nothing
// to do did not.
func (m MergeResult) started() bool { return m.Merged || m.Error != "" }

// mergeOldest merges the oldest Segments of r, the Context as it is now, into one
// merged Segment when they together pass budget, in estimated tokens. The
// Compactor's Picker says how many of the oldest to take, two or more; the
// merged Segment, which keeps their numbers in <segment n="1-3">, holds one
// Recap and opens the Context. If the Context already opens with a merged
// Segment, it is the first to merge, and its Recap goes into the new one. The
// Segments it replaces stay in the log, readable by their own numbers
// (read_segment). The Segments left, and the tail, keep their bytes.
//
// The Recap comes from the Compactor's Recap when it is a MergeRecapWriter
// (ModelRecap asks the model from the Recaps alone, validated by the five-heading
// rules), else from mergeDigest. A Recap that fails, a Picker that fails or
// breaks the rules, or a write that fails, leaves the Segments unmerged: the
// result says so, and the error is nil. Only a Run stopped during the merge
// returns an error.
//
// It must not run while a Run is using the Session.
func (c compacting) mergeOldest(ctx context.Context, r reading, budget int) (MergeResult, error) {
	result := MergeResult{BudgetTokens: budget, SegmentTokens: r.segmentTokens()}
	if result.SegmentTokens <= budget {
		result.Reason = MergeReasonUnderBudget
		return result, nil
	}
	if len(r.segments) < minMergeSegments {
		result.Reason = MergeReasonNothingToMerge
		return result, nil
	}
	count, err := c.pick(r.segments, budget)
	if err == nil && count == 0 {
		result.Reason = MergeReasonNothingToMerge
		return result, nil
	}
	a := c.begin()
	if err != nil {
		return result.failed(MergeReasonPickFailed, errorText(a.fail(err, nil))), nil
	}
	recap, err := a.mergeRecap(ctx, cloneSegments(r.segments[:count]))
	if err != nil {
		return result, err
	}
	result.RecapUsage = recap.usage
	if recap.failure != "" {
		a.failed(models.ErrorCode(recap.failure), recap.failureText, recap.usage)
		return result.failed(MergeReasonRecapFailed, recap.failureText), nil
	}
	return a.replaceOldest(r, count, recap, result), nil
}

// failed is m for a merge that reason stopped. text is the public text of the
// error, empty when it has none.
func (m MergeResult) failed(reason MergeReason, text string) MergeResult {
	fallback := map[MergeReason]string{
		MergeReasonPickFailed:  "the Picker failed",
		MergeReasonRecapFailed: "the Recap failed",
		MergeReasonWriteFailed: "the merge could not be written",
	}
	m.Reason, m.Error = reason, cmp.Or(text, fallback[reason])
	return m
}

// pick asks the Compactor's Picker how many of the oldest segments to merge,
// and refuses a count a merge cannot take.
func (c compacting) pick(segments []core.Segment, budget int) (int, error) {
	picker := c.picker()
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

// mergeRecap writes the Recap of the merge that replaces the Segments given:
// the model's when the Compactor's Recap is a MergeRecapWriter, else the
// digest.
func (a attempt) mergeRecap(ctx context.Context, replaced []core.Segment) (recapOutcome, error) {
	writer, ok := a.Recap.(MergeRecapWriter)
	if !ok {
		return recapOutcome{name: mergeDigestName, text: mergeDigest(replaced, a.Location)}, nil
	}
	return a.ask(ctx, writer, func(ctx context.Context) (models.Message, error) {
		message, err := writer.WriteMergeRecap(ctx, MergeRequest{Segments: replaced, Location: a.Location, CacheKey: a.cacheKey})
		if err == nil {
			_, err = validateRecap(models.TextOf(message))
		}
		return message, err
	})
}

// replaceOldest builds the merged Segment from the first count Segments of r
// and writes it with its Checkpoint. A write that fails leaves the Segments
// unmerged and says so in the result.
func (a attempt) replaceOldest(r reading, count int, recap recapOutcome, result MergeResult) MergeResult {
	replaced, left := r.segments[:count], r.segments[count:]
	merged := a.buildMerged(a.store.NextSegment(), replaced, recap.text, result.BudgetTokens/mergedWordsDivisor)
	tail := withoutUsage(r.tail)
	rec := a.compaction(r, slices.Concat(merged.Messages, flatten(left), tail), recap)
	rec.Segment, rec.Merged, rec.ReplacedMessages = merged.Number, merged.Numbers(), len(flatten(replaced))
	numbers := make([]int, count)
	for i, segment := range replaced {
		numbers[i] = segment.Number
	}
	err := callStore("SegmentStore.MergeSegments", func() error {
		_, err := a.store.MergeSegments(a.why, merged, numbers, tail, &rec)
		return err
	})
	if err != nil {
		return result.failed(MergeReasonWriteFailed, errorText(a.fail(err, recap.usage)))
	}
	result.Merged = true
	result.Segment, result.Replaced, result.Recap = merged.Number, merged.Numbers(), recap.name
	result.TokensBefore, result.TokensAfter = rec.TokensBefore, rec.TokensAfter
	return result
}

// mergedWordsDivisor leaves a quarter of the Segments' budget for facts,
// tool call recaps, user messages and references.
const mergedWordsDivisor = 4

// buildMerged renders the merged Segment number for segments: its header, the
// user's Messages with the refs of what is left out between them, the newest
// within most tokens, then the Recap, in tags that carry the range it stands
// for. The Record freezes the Messages when it closes the Segment, so every
// instance sends the same bytes.
func (c Compactor) buildMerged(number int, segments []core.Segment, recap string, most int) core.Segment {
	loc := c.location()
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
	out.add(models.RoleUser, taggedPart(core.TagSegment, attrs, c.mergedHeader(merged.Merged[0].Number, label)))
	out.add(models.RoleUser, mergeParts(segments, most)...)
	out.add(models.RoleUser, taggedPart(core.TagRecap, [][2]string{{"n", label}}, text.EscapeTags(recap)))
	for i := range out.messages {
		out.messages[i].ID = models.MessageID(text.SegmentMessageID(number, i+1))
	}
	merged.Messages = out.messages
	return merged
}

// mergedHeader is the text of the header of a merged Segment that stands for
// the Segments of label, of which first is the oldest.
func (c Compactor) mergedHeader(first int, label string) string {
	if !c.ThroughCall {
		return fmt.Sprintf("Merged segments. read_segment(n) returns each of them in full, for n in %s. read_segment(find=\"text\") searches them. read_result(ref) opens a reference.", label)
	}
	return fmt.Sprintf("Merged segments. %s returns one of them in full, for each segment in %s. %s searches them. %s opens a reference.",
		throughCall(ref.ReadSegment, readSegmentInput{Segment: first}), label,
		throughCall(ref.ReadSegment, readSegmentInput{Find: "text"}), throughCall(ref.ReadResult, readResultInput{Ref: ref.Calls(first, 1).String()}))
}

// absorbSegment adds segment to merged: its range and its times.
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
}
