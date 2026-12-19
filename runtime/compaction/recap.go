package compaction

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// DefaultRecapMaxTokens is the least output limit of the model call that writes
// a Recap when none is set: a Model whose own limit is higher keeps it. A Recap
// that is cut off fails, and a model's reasoning counts in the limit, so it is
// high; output not used costs nothing.
const DefaultRecapMaxTokens = 8192

// TruncateRecap is the deterministic writer for tests and for use without a
// Model: it lists the text of the closed Messages by role and truncates to
// MaxChars (default 2000).
type TruncateRecap struct {
	MaxChars int
}

// Name implements RecapWriter.
func (TruncateRecap) Name() string { return "truncate" }

// WithAgentModel implements RecapWriter: TruncateRecap uses no model.
func (t TruncateRecap) WithAgentModel(models.Model) RecapWriter { return t }

// Validate implements RecapWriter.
func (TruncateRecap) Validate() error { return nil }

// WriteRecap implements RecapWriter.
func (t TruncateRecap) WriteRecap(_ context.Context, request RecapRequest) (models.Message, error) {
	messages := request.Closed
	limit := t.MaxChars
	if limit <= 0 {
		limit = 2000
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Summary of earlier conversation (%d messages):\n", len(messages))
	for _, message := range messages {
		if line := truncateLine(message); line != "" {
			fmt.Fprintf(&b, "- %s: %s\n", message.Role, line)
		}
	}
	text := b.String()
	if len(text) > limit {
		// Cut on a rune boundary: text[:limit] can split a multi-byte rune,
		// and json.Marshal would then turn the invalid bytes into U+FFFD.
		text = cutRunes(text, limit) + "…"
	}
	return models.UserMessage(text), nil
}

// truncateLine is the text TruncateRecap lists for message, or "".
func truncateLine(message models.Message) string {
	line := strings.TrimSpace(models.TextOf(message))
	if line == "" && message.ToolResult != nil {
		line = "[tool " + string(message.ToolResult.Status) + "]"
	}
	if len(message.ToolCalls) > 0 {
		names := make([]string, 0, len(message.ToolCalls))
		for _, call := range message.ToolCalls {
			names = append(names, call.ToolID)
		}
		line = strings.TrimSpace(line + " [called " + strings.Join(names, ", ") + "]")
	}
	return line
}

// ModelRecap is the Agent's model writing the Recap. It sends the Context the
// next call would send, so the provider's cache is read, followed by one plain
// user message that asks for the Recap. That message is never stored. The
// reply must follow the frame of a Recap: it starts with one of the five
// headings, uses no other `## ` heading, and has `## What happened`. A Recap
// from a model is a choice a team makes: no default turns it on.
type ModelRecap struct {
	// Model writes the Recap. A Runner fills it with the Agent's model when
	// it is nil.
	Model models.Model
	// MergeModel writes the Recap of a merge when set, leaving Model for
	// regular compactions so a merge (which shares no conversation prefix
	// cache) can run at a lower reasoning effort or on a faster model. Nil
	// means Model.
	MergeModel models.Model
	// MaxTokens is the output limit; 0 means the Model's own, and at least
	// DefaultRecapMaxTokens.
	MaxTokens uint32
	// Label is the writer's name in the compaction's record; the default is
	// "model".
	Label string
	// Timeout bounds the model call. 0 means the model call deadline of a
	// Session (core.DefaultLimits().ModelCallDeadline), two minutes; a Recap
	// that needs longer is the application's call to allow. Negative is
	// refused (CompactPolicy.Validate).
	Timeout time.Duration
}

// WithAgentModel implements RecapWriter: a ModelRecap that names no Model gets
// the Agent's, so an Agent turns the model's Recap on with
// Recap: compaction.ModelRecap{}. The copy leaves the caller's writer as it was.
func (m ModelRecap) WithAgentModel(model models.Model) RecapWriter {
	if m.Model == nil {
		m.Model = model
	}
	return m
}

// Validate implements RecapWriter: a ModelRecap needs a Model, and a negative
// Timeout is refused. Compact and the AutoCompactor call it before they do
// anything.
func (m ModelRecap) Validate() error { return m.validate() }

// validate refuses a ModelRecap that cannot work.
func (m ModelRecap) validate() error {
	if m.Model == nil {
		return ErrNoRecapModel
	}
	if m.Timeout < 0 {
		return models.ErrorOf(models.CodeInvalidArgument, "compaction: ModelRecap.Timeout cannot be negative")
	}
	return nil
}

// timeout is the bound on the model call: Timeout, or the model call deadline
// a Session applies.
func (m ModelRecap) timeout() time.Duration {
	if m.Timeout > 0 {
		return m.Timeout
	}
	return core.DefaultLimits().ModelCallDeadline
}

// overflowRecapKey marks a Context as an overflow Recap attempt so ModelRecap
// tightens its output limit to leave room for the prompt.
type overflowRecapKey struct{}

func withOverflowRecap(ctx context.Context) context.Context {
	return context.WithValue(ctx, overflowRecapKey{}, true)
}

func isOverflowRecap(ctx context.Context) bool {
	ok, _ := ctx.Value(overflowRecapKey{}).(bool)
	return ok
}

// mergeModel is the model that writes a merge's Recap: MergeModel when set,
// else Model.
func (m ModelRecap) mergeModel() models.Model {
	if m.MergeModel != nil {
		return m.MergeModel
	}
	return m.Model
}

// maxTokensOf is the output limit of a Recap call on model.
func (m ModelRecap) maxTokensOf(model models.Model) uint32 {
	if m.MaxTokens > 0 {
		return m.MaxTokens
	}
	return max(model.Config().Sampling.MaxTokens, DefaultRecapMaxTokens)
}

// maxTokensFor is the output limit of a Recap call in ctx: on overflow
// recovery, it caps output to DefaultRecapMaxTokens so large model output
// reserves do not trigger a second overflow.
func (m ModelRecap) maxTokensFor(ctx context.Context) uint32 {
	limit := m.maxTokensOf(m.Model)
	if isOverflowRecap(ctx) {
		return min(limit, DefaultRecapMaxTokens)
	}
	return limit
}

// Name implements RecapWriter.
func (m ModelRecap) Name() string {
	if m.Label != "" {
		return m.Label
	}
	return "model"
}

// recapModelRequest returns the request that asks for a Recap: the Context of
// request, unchanged, and one user message after it. It is a copy; request is
// not modified. Only the output limit differs from the Context, since a Recap
// needs room; the instruction, tools, Messages, cache hints and key are the
// next call's own, byte for byte.
func recapModelRequest(request RecapRequest, maxTokens uint32) (models.ModelRequest, error) {
	if request.Context == nil {
		return models.ModelRequest{}, ErrNoRecapContext
	}
	out := *request.Context
	out.Messages = make([]models.Message, 0, len(request.Context.Messages)+1)
	for _, message := range request.Context.Messages {
		out.Messages = append(out.Messages, message.Clone())
	}
	out.Messages = append(out.Messages, models.UserMessage(recapAsk(request)))
	if maxTokens == 0 {
		maxTokens = DefaultRecapMaxTokens
	}
	out.Sampling.MaxTokens = maxTokens
	return out, nil
}

// The five headings of a Recap, in the order the message asks for them.
var recapHeadings = []string{"What happened", "Key facts", "Decisions", "Open items", "Where it stands"}

// recapAsk is the message that asks for a Recap (FEATURES.md → F5.1.4). It is a
// request for work, so it carries no tag, and it is never stored.
func recapAsk(request RecapRequest) string {
	loc := request.Location
	if loc == nil {
		loc = time.UTC
	}
	span := "the messages after the last segment"
	if !request.From.IsZero() {
		span += ", from " + request.From.In(loc).Format("2006-01-02 15:04")
	}
	number := "this segment"
	if request.Segment > 0 {
		number = fmt.Sprintf("segment %d", request.Segment)
	}
	return fmt.Sprintf(`%s %s
until now. It closes this stretch of the conversation as %s. The
user's messages stay next to it, and your final replies for a while; your
reasoning, your intermediate steps, the tool calls and their results do not. So
it must say what was done and found without them, for you to go on from it.

%s

Write in the conversation's language, as short bullet points, under these
headings. Leave out a heading that has nothing under it.

%s

Begin What happened with a separate index bullet, five words at most.
Put the distinguishing names, IDs or ranges first, before the shared topic.
%sUse further bullets for details.

Leave out the instructions, the tool list and the environment; they are
sent separately. Do not address the user. Start with the first heading.%s`,
		text.RecapAskPrefix, span, number, recapTextOnly, recapHeadingBlock, topicScope(request), historyBudgetAsk(request.SegmentBudgetTokens))
}

// topicScope anchors the index bullet to the closed stretch. The rest of
// the request still includes the kept tail to retain the cached prefix.
func topicScope(request RecapRequest) string {
	first, last := -1, -1
	for i, m := range request.Closed {
		if m.Role == models.RoleUser {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return ""
	}
	start := visibleOpening(request.Closed[first], request.Context.Messages)
	end := visibleOpening(request.Closed[last], request.Context.Messages)
	if start == "" || end == "" {
		return ""
	}
	return fmt.Sprintf("Scope that bullet only to the closed messages from the user text beginning %q through the one beginning %q, inclusive. Exclude later messages from that bullet.\n", start, end)
}

func visibleOpening(user models.Message, messages []models.Message) string {
	const openingBytes = 48
	body := text.EscapeTags(models.TextOf(user))
	// [SECURITY] a custom ContextBuilder may have removed or redacted the original.
	if body != "" && slices.ContainsFunc(messages, func(m models.Message) bool {
		return m.Role == models.RoleUser && models.TextOf(m) == body
	}) {
		return topicStart(topicText(body), openingBytes)
	}
	return ""
}

// recapTextOnly keeps a model in the middle of its work from going on with it:
// the tools are offered, since the request is the next call's own.
const recapTextOnly = `Reply with text only, whatever your instructions say about tools: no tool runs
now, and a reply that calls one is thrown away. Do not go on with the work and
do not report its state; the next message comes after this recap.`

// recapHeadingBlock is the list of the five headings that every ask for a
// Recap carries.
const recapHeadingBlock = `## What happened     what the user asked for, and what was done
## Key facts         what the tools returned that still matters; copy IDs,
                     numbers, names, times and error codes exactly
## Decisions         what the user or you decided, and why; what was tried and
                     did not work
## Open items        what was promised, asked for, or left unfinished
## Where it stands   only while a task is still running: the step it is on
                     and the next one`

// mergeRecapAsk is the message that asks for the Recap of a merge: one Recap of
// the Recaps of the oldest Segments, under the same rules, and which numbers
// read_segment still reads (specs/compaction.md, a merge). The Recaps
// follow it, each with the times it covers. A Segment that has no Recap
// contributes the digest of its conversation and tool calls instead. When the
// first is a merged Segment, its Recap comes first and is the far past. Like
// recapAsk it is a request for work, so it carries no tag, and it is never
// stored.
func mergeRecapAsk(request MergeRequest) string {
	loc := request.Location
	if loc == nil {
		loc = time.UTC
	}
	label := rangeLabel(request.numbers())
	var b strings.Builder
	fmt.Fprintf(&b, `%[3]s the recaps below. They close the oldest stretch of the
conversation, segments %[1]s, and your recap takes their place. Some user
messages may stay next to it. The originals stay in the record, and
read_segment(n) returns segment n in full, for n in %[1]s.
The recaps may carry refs, such as result:call_9a2 for a tool result or msg:m12
for a message; read_result(ref) returns the original of one. Keep a ref next to
what you state from it, exactly as written, and do not invent one. Your recap
must carry what a later question needs.

Write in the conversation's language, as short bullet points, under these
headings. Leave out a heading that has nothing under it.

%[2]s

Give a brief overview. Preserve decisions and constraints still in force.
Combine repeated updates. For each completed action, state the outcome and
keep the exact names or IDs of the items it changed with that action, even
if a later recap only reports success. Omit unrelated inventory and
superseded plans. In Open items, list only unresolved work.
Do not call tools. Do not address the user. Start with the first heading.
`, label, recapHeadingBlock, text.MergeRecapAskPrefix)
	for _, segment := range request.Segments {
		name, recap := mergeRecapOf(segment, loc)
		fmt.Fprintf(&b, "\n--- recap of %s ---\n%s\n--- end ---\n", name, recap)
	}
	return b.String()
}

// mergeRecapOf names a Segment for the ask of a merge and gives what stands
// for it there: its Recap with its refs, or the digest of a Segment that has no
// Recap.
func mergeRecapOf(segment core.Segment, loc *time.Location) (name, recap string) {
	name = "segment " + rangeLabel(segment.Numbers())
	if len(segment.Merged) > 0 {
		name += ", merged earlier, the far past"
	}
	if from, to := digestTimes(segment, loc); from != "" {
		name += ", " + from
		if to != "" {
			name += " to " + to
		}
	}
	recap = strings.TrimSpace(segment.Recap)
	if recap == "" {
		name += ", no recap: its conversation and tool calls"
		recap = mergeDigest([]core.Segment{segment}, loc)
	} else if refs := digestRefs(segment, ""); refs != "" {
		// The refs of what the recap stands for, so the model can keep them
		// next to what it states.
		recap += "\n" + strings.TrimSpace(refs)
	}
	return name, recap
}

func recapHeading(line string) (string, bool) {
	rest, ok := strings.CutPrefix(line, "## ")
	return strings.TrimSpace(rest), ok
}

// validateRecap checks a Recap's text: it starts with one of the five
// headings, uses no other `## ` heading, and has `## What happened`. A heading
// with nothing under it is fine. It returns the text trimmed.
func validateRecap(text string) (string, error) {
	text = strings.TrimSpace(text)
	known := func(name string) bool { return slices.Contains(recapHeadings, name) }
	first, _, _ := strings.Cut(text, "\n")
	if name, ok := recapHeading(first); !ok || !known(name) {
		return "", fmt.Errorf("%w: it does not start with one of the five headings", ErrBadRecap)
	}
	happened := false
	for line := range strings.SplitSeq(text, "\n") {
		name, ok := recapHeading(line)
		if !ok {
			continue
		}
		if !known(name) {
			return "", fmt.Errorf("%w: unknown heading %q", ErrBadRecap, name)
		}
		happened = happened || name == recapHeadings[0]
	}
	if !happened {
		return "", fmt.Errorf("%w: no ## What happened", ErrBadRecap)
	}
	return text, nil
}

// WriteRecap implements RecapWriter. It returns the Recap as an assistant
// Message holding the model call's usage. When the call was made but its reply
// fails the rules, the error comes with a Message that holds the usage only.
func (m ModelRecap) WriteRecap(ctx context.Context, recap RecapRequest) (models.Message, error) {
	if err := m.validate(); err != nil {
		return models.Message{}, err
	}
	request, err := recapModelRequest(recap, m.maxTokensFor(ctx))
	if err != nil {
		return models.Message{}, err
	}
	return recap.separateHistoryBudget(m.complete(ctx, m.Model, request))
}

// mergeRecapModelRequest returns the request that asks for the Recap of a
// merge: one user message, the ask with the Recaps of the Segments merged
// below it, and the Session's cache key. It holds no instruction, tools or
// earlier Messages, so it stays small and cannot be refused as too long when
// the Context was.
func mergeRecapModelRequest(request MergeRequest, maxTokens uint32) models.ModelRequest {
	if maxTokens == 0 {
		maxTokens = DefaultRecapMaxTokens
	}
	return models.ModelRequest{
		Messages: []models.Message{models.UserMessage(mergeRecapAsk(request))},
		Sampling: models.Sampling{MaxTokens: maxTokens},
		CacheKey: request.CacheKey,
	}
}

// WriteMergeRecap implements MergeRecapWriter: MergeModel (or Model when nil)
// writes one Recap from the Recaps of the oldest Segments alone, under the
// same frame.
func (m ModelRecap) WriteMergeRecap(ctx context.Context, request MergeRequest) (models.Message, error) {
	if err := m.validate(); err != nil {
		return models.Message{}, err
	}
	model := m.mergeModel()
	return m.complete(ctx, model, mergeRecapModelRequest(request, m.maxTokensOf(model)))
}

// complete sends request to model and reads the Recap from the reply.
func (m ModelRecap) complete(ctx context.Context, model models.Model, request models.ModelRequest) (models.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, m.timeout())
	defer cancel()
	stream, err := model.Stream(ctx, request)
	if err != nil {
		return models.Message{}, err
	}
	if stream == nil {
		return models.Message{}, errors.New("compaction: Model returned a nil stream")
	}
	defer func() { _ = stream.Close() }()
	reply, err := readRecapReply(ctx, stream)
	if err != nil {
		return models.Message{}, err
	}
	if !reply.completed {
		return models.Message{}, errors.New("compaction: model stream ended before ModelEventKindDone")
	}
	spent := models.Message{Role: models.RoleAssistant, Usage: reply.usage}
	switch {
	case reply.calledTool || reply.stop == models.StopReasonToolCalls:
		return spent, fmt.Errorf("%w: the reply called a tool", ErrBadRecap)
	case reply.stop == models.StopReasonMaxTokens:
		return spent, fmt.Errorf("%w: the reply was cut off at the output limit", ErrBadRecap)
	}
	text, err := validateRecap(reply.text)
	if err != nil {
		return spent, err
	}
	message := models.AssistantMessage(text)
	message.Usage = reply.usage
	return message, nil
}

// recapReply is what the model stream of a Recap said: its text, its usage,
// why it stopped, whether it called a tool and whether it completed.
type recapReply struct {
	text       string
	usage      models.Usage
	stop       models.StopReason
	calledTool bool
	completed  bool
}

// readRecapReply reads stream until it is done or ends.
func readRecapReply(ctx context.Context, stream models.ModelStream) (recapReply, error) {
	var b strings.Builder
	var reply recapReply
	for !reply.completed {
		event, err := stream.Recv(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return recapReply{}, err
		}
		if event.Kind == models.ModelEventKindTextDelta {
			b.WriteString(event.Text)
			continue
		}
		reply.add(event)
	}
	reply.text = b.String()
	return reply, nil
}

// add takes in an event of the stream that is not text.
func (r *recapReply) add(event models.ModelEvent) {
	switch event.Kind {
	case models.ModelEventKindToolCall:
		r.calledTool = true
	case models.ModelEventKindUsage:
		r.usage = event.Usage
	case models.ModelEventKindDone:
		r.completed = true
		r.stop = event.StopReason
		if event.Usage.TotalTokens != 0 || event.Usage.InputTokens != 0 || event.Usage.OutputTokens != 0 {
			r.usage = event.Usage
		}
	}
}

// guardedCall calls a func a host supplied; a panic in it is the error it
// returns, so a faulty writer costs the Segment its Recap and cannot leave the
// compaction open (a compaction_started with no ending).
func guardedCall[R any](ctx context.Context, call func(context.Context) (R, error)) (result R, err error) {
	defer recoverPanic(&err)
	return call(ctx)
}

// guardedCall2 is guardedCall for a func of a context and a request.
func guardedCall2[A, R any](ctx context.Context, call func(context.Context, A) (R, error), arg A) (result R, err error) {
	defer recoverPanic(&err)
	return call(ctx, arg)
}

func recoverPanic(err *error) {
	// [LIVENESS] a panicking Recap writer would end the process instead of failing the Recap.
	if recovered := recover(); recovered != nil {
		*err = fmt.Errorf("compaction: Recap panic: %v\n%s", recovered, debug.Stack())
	}
}

// numbers returns the numbers of the Segments the merge stands for, oldest
// first, which read_segment reads once it is merged.
func (r MergeRequest) numbers() []int { return numbersOf(r.Segments) }

// ModelRecap and TruncateRecap each implement an Extension, which the compiler checks here.
var _ MergeRecapWriter = ModelRecap{}
var _ RecapWriter = TruncateRecap{}
