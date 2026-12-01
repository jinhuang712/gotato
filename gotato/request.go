package gotato

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"sort"

	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// assembleRequest lays out one ModelRequest from a built Context and the
// visible Tools, in cache-friendly order, and reports the prefix hash. It is
// what the Session sends; package record's Inspect reaches it through
// internal/hostlink, so inspection shows exactly the same bytes.
//
//   - Messages are reduced to what a provider needs (ForModel).
//   - When a Message holds a Part marked MetaTag, the system part ends with
//     TagsSentence; a request without one is unchanged.
//   - Cache breakpoints are placed after the system prompt, after the tools,
//     and on the last Message, so the whole request is cached for the next
//     Turn; a provider finds the previous Turn's entry by looking back from
//     there.
//   - PrefixHash covers system + tools + every Message but the last: two
//     consecutive Turns with the same PrefixHash present an identical cacheable
//     prefix to the provider.
//
// The hash covers what the arguments hold. A Session whose Tools include a
// catalog adds the lists of loaded and unloaded Tools to the request after
// this call (ModelRequest.LoadedTools, UnloadedTools), and its PrefixHash,
// the one in ContextBuilt and in ContextInspection, covers them too, so it
// differs from this one for such a Session. Without a catalog the two are the
// same. To compare with a Session, use its own inspection (Session.InspectContext).
func assembleRequest(built ModelContext, tools []models.ToolSpec) (models.ModelRequest, string) {
	messages := ForModel(built.Messages)
	system := built.renderSystem()
	if hasTagMeta(built.Messages) {
		if system != "" {
			system += "\n\n"
		}
		system += TagsSentence
	}
	request := models.ModelRequest{
		SystemInstructions: system,
		Messages:           messages,
		Tools:              cloneToolSpecs(tools),
	}
	sort.Slice(request.Tools, func(i, j int) bool { return request.Tools[i].ID < request.Tools[j].ID })
	if request.SystemInstructions != "" {
		request.CacheBreakpoints = append(request.CacheBreakpoints, models.CacheBreakpoint{After: models.CacheAnchorAfterSystem})
	}
	if len(request.Tools) > 0 {
		request.CacheBreakpoints = append(request.CacheBreakpoints, models.CacheBreakpoint{After: models.CacheAnchorAfterTools})
	}
	if len(messages) > 0 {
		request.CacheBreakpoints = append(request.CacheBreakpoints, models.CacheBreakpoint{After: models.CacheAnchorAfterMessage, Index: len(messages) - 1})
	}
	return request, prefixHash(request)
}

// ForModel reduces Messages to the fields a provider needs: role, parts
// (without runtime metadata), tool calls, and tool results. Runtime fields
// (IDs, usage, stop reasons) are dropped so they can never perturb the prompt
// bytes between Turns. A reply cut off mid-stream (StopReasonCutOff) is left
// out: the Model sees what it saw before that reply started.
//
// Text that imitates one of Gotato's four tags (see EscapeTags) is escaped in
// user and assistant text, json Parts (with the JSON escape for "<", so the
// value stays), Tool Result content and SafeError, so neither a
// user, outside data nor the model's own words can speak as the system. A Part
// marked MetaTag is Gotato's own tagged text and is left as it is.
func ForModel(messages []models.Message) []models.Message {
	out := make([]models.Message, 0, len(messages))
	for _, message := range messages {
		if message.StopReason == models.StopReasonCutOff {
			continue
		}
		if message.Role == models.RoleNotice {
			// A notice reaches the model as tagged text the system wrote.
			out = append(out, models.Message{Role: models.RoleNotice, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: renderNotice(message)}}})
			continue
		}
		out = append(out, messageForModel(message))
	}
	return out
}

// messageForModel is message reduced to the fields a provider needs, with its
// text escaped as ForModel says.
func messageForModel(message models.Message) models.Message {
	m := models.Message{Role: message.Role, ToolCalls: cloneToolCalls(message.ToolCalls)}
	m.Parts = make([]models.ContentPart, 0, len(message.Parts))
	for _, part := range message.Parts {
		if _, tagged := part.Metadata[MetaTag]; !tagged {
			part.Text = escapePartText(part)
		}
		part.Metadata = nil
		part.Data = slices.Clone(part.Data)
		part.Signature = slices.Clone(part.Signature)
		m.Parts = append(m.Parts, part)
	}
	if message.ToolResult != nil {
		m.ToolResult = toolResultForModel(message.ToolResult)
	}
	return m
}

// toolResultForModel is a copy of source reduced to the fields a provider
// needs, with its text escaped as ForModel says.
func toolResultForModel(source *models.ToolResult) *models.ToolResult {
	result := models.ToolResult{CallID: source.CallID, Status: source.Status, SafeError: text.EscapeTags(source.SafeError), LoadedTools: slices.Clone(source.LoadedTools)}
	result.Content = cloneParts(source.Content)
	for j := range result.Content {
		if _, tagged := result.Content[j].Metadata[MetaTag]; !tagged {
			result.Content[j].Text = escapePartText(result.Content[j])
		}
		result.Content[j].Metadata = nil
	}
	return &result
}

// escapePartText escapes the text of a text or json Part. A json Part is sent
// to the model as text, so it is escaped too, with the JSON escape for "<"
// (backslash, u, 0, 0, 3, c) in place of "&lt;" so the JSON keeps its value.
func escapePartText(part models.ContentPart) string {
	switch part.Kind {
	case models.ContentKindText:
		return text.EscapeTags(part.Text)
	case models.ContentKindJSON:
		return text.EscapeTagsAs(part.Text, jsonLessThan)
	}
	return part.Text
}

// prefixHash hashes system + tools + messages[:len-1].
func prefixHash(request models.ModelRequest) string {
	h := sha256.New()
	h.Write([]byte(request.SystemInstructions))
	h.Write([]byte{0})
	if encoded, err := json.Marshal(request.Tools); err == nil {
		h.Write(encoded)
	}
	h.Write([]byte{0})
	if len(request.LoadedTools) > 0 || len(request.UnloadedTools) > 0 {
		if encoded, err := json.Marshal([]any{request.LoadedTools, request.UnloadedTools}); err == nil {
			h.Write(encoded)
		}
		h.Write([]byte{0})
	}
	if len(request.Messages) > 1 {
		if encoded, err := json.Marshal(request.Messages[:len(request.Messages)-1]); err == nil {
			h.Write(encoded)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// buildContext runs the ContextBuilder under the same panic guard as an
// Extension and falls back to the snapshot's system instructions when the
// builder leaves them empty.
func (a *Session) buildContext(ctx context.Context, snapshot ContextSnapshot) (ModelContext, *models.RuntimeError) {
	var built ModelContext
	if err := guard("ContextBuilder", func() error {
		result, failure := a.def.contextBuilder.Build(ctx, snapshot)
		built = result
		return failure
	}); err != nil {
		return ModelContext{}, err
	}
	if built.SystemInstructions == "" {
		built.SystemInstructions = snapshot.SystemInstructions
	}
	if built.Messages == nil {
		built.Messages = []models.Message{}
	}
	return built, nil
}

// assembleTurn builds the request one Turn sends. The ContextBuilder decides
// what the Model sees now, and the ContextTransformer and MessageConverter
// Extensions shape that view further. Neither output is ever committed as the
// transcript: Session is what happened, Context is what the Model sees now.
// The request is laid out for prompt caching: static system and tools first,
// the append-only history last. A Turn and InspectContext both call it, so an
// inspection shows the bytes a Turn sends.
func (a *Session) assembleTurn(ctx context.Context, snapshot ContextSnapshot) (ModelContext, models.ModelRequest, string, *models.RuntimeError) {
	built, err := a.buildContext(ctx, snapshot)
	if err != nil {
		return ModelContext{}, models.ModelRequest{}, "", err
	}
	if !a.def.extensions.empty() {
		view := snapshot
		view.SystemInstructions = built.SystemInstructions
		view.Messages = built.Messages
		transformed, err := a.def.extensions.transformContext(ctx, view)
		if err != nil {
			return ModelContext{}, models.ModelRequest{}, "", err
		}
		built.Messages = transformed
	}
	request, _ := assembleRequest(built, a.tools.registry.visibleSpecs())
	request.LoadedTools, request.UnloadedTools = a.tools.registry.catalogView()
	prefix := prefixHash(request)
	request.Sampling = a.def.sampling
	request.CacheKey = a.def.cacheKey
	return built, request, prefix, nil
}

// ContextEstimate is an estimate, in tokens, of what each part of a request
// weighs. It uses the one rule the code already uses (the bytes of the JSON
// encoding, over 4, rounded up), so the parts add up to the estimate of the
// whole request within a few tokens of rounding.
type ContextEstimate struct {
	// System is the instruction.
	System int
	// ToolDefs is the tool definitions of the request.
	ToolDefs int
	// Segments is the Segment and Recap Messages, and the lines that stand
	// for the Tool calls a Segment closed over.
	Segments int
	// History is the user and assistant Messages, and Notices.
	History int
	// ToolResults is the Messages that carry a Tool Result.
	ToolResults int
}

// Total is the sum of the parts.
func (e ContextEstimate) Total() int {
	return e.System + e.ToolDefs + e.Segments + e.History + e.ToolResults
}

// estimateRequest estimates the parts of the request built from built and
// request: the instruction and the tools come from request, the Messages from
// built, sorted by what they are. A Message is sized as the model receives it
// (see ForModel).
func estimateRequest(built ModelContext, request models.ModelRequest) ContextEstimate {
	return estimateContext(built, ForModel(built.Messages), request)
}

// estimateContext is estimateRequest with sent, the Messages of built as
// ForModel reduces them: one for each Message of built that is not cut off, in
// the same order.
func estimateContext(built ModelContext, sent []models.Message, request models.ModelRequest) ContextEstimate {
	tools, _ := json.Marshal(request.Tools)
	est := ContextEstimate{
		System:   estimatedTokens(len(request.SystemInstructions)),
		ToolDefs: estimatedTokens(len(tools)),
	}
	// The array's two brackets count with the history; each Message counts
	// its own comma, which the newline Encode ends it with stands for.
	segments, history, results := 0, jsonBracketsBytes, 0
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	next := 0
	for i := range built.Messages {
		message := &built.Messages[i]
		if message.StopReason == models.StopReasonCutOff {
			continue
		}
		encoded.Reset()
		_ = encoder.Encode(&sent[next])
		next++
		size := encoded.Len()
		switch {
		case message.ToolResult != nil:
			results += size
		case isSegmentMessage(message):
			segments += size
		default:
			history += size
		}
	}
	est.Segments, est.History, est.ToolResults = estimatedTokens(segments), estimatedTokens(history), estimatedTokens(results)
	return est
}

// bytesPerToken is the bytes estimateRequest counts as one token.
const bytesPerToken = 4

// estimatedTokens is the tokens estimateRequest counts for n bytes, rounded up.
func estimatedTokens(n int) int {
	return (n + bytesPerToken - 1) / bytesPerToken
}

// isSegmentMessage reports whether a Message renders a Segment: it holds a
// Part of the segment, recap or tool_calls tag.
func isSegmentMessage(message *models.Message) bool {
	for _, part := range message.Parts {
		switch part.Metadata[MetaTag] {
		case TagSegment, TagRecap, TagToolCalls:
			return true
		}
	}
	return false
}

// turnBuild is the request of a Turn with what it was built from.
type turnBuild struct {
	snapshot ContextSnapshot
	built    ModelContext
	request  models.ModelRequest
	prefix   string
}

// buildTurn makes the request of this Turn from the Transcript as it
// stands. A TurnPreparer that rewrote the Transcript has it built again.
func (st *runState) buildTurn(turn models.TurnNumber) (turnBuild, *models.RuntimeError) {
	a := st.a
	messages, failure := a.history.messages()
	if failure != nil {
		return turnBuild{}, failure
	}
	snapshot := ContextSnapshot{
		SessionID:          a.def.id,
		RunID:              st.runID,
		Turn:               turn,
		SystemInstructions: a.def.instruction,
		Messages:           cloneMessages(messages),
	}
	built, request, prefix, err := a.assembleTurn(st.runCtx, snapshot)
	return turnBuild{snapshot: snapshot, built: built, request: request, prefix: prefix}, err
}

// contextBuilt is the ContextBuilt Event of the request, with header.
func (b *turnBuild) contextBuilt(header Header) ContextBuilt {
	contextBuilt := ContextBuilt{
		Header:           header,
		Strategy:         b.built.Metadata["strategy"],
		Messages:         len(b.request.Messages),
		SourceMessages:   len(b.snapshot.Messages),
		SelectedMessages: len(b.built.Messages),
		PrefixHash:       b.prefix,
		PrefixMessages:   max(len(b.request.Messages)-1, 0),
		SystemBytes:      len(b.request.SystemInstructions),
		Tools:            len(b.request.Tools),
	}
	// The request's Messages are the built ones as ForModel reduces them
	// (assembleRequest), so they are sized as they are.
	estimate := estimateContext(b.built, b.request.Messages, b.request)
	contextBuilt.EstimateSystemTokens = estimate.System
	contextBuilt.EstimateToolDefsTokens = estimate.ToolDefs
	contextBuilt.EstimateSegmentsTokens = estimate.Segments
	contextBuilt.EstimateHistoryTokens = estimate.History
	contextBuilt.EstimateToolResultsTokens = estimate.ToolResults
	// The builder's Metadata keeps its own key, so it can never replace
	// a count above with its string form.
	if len(b.built.Metadata) > 0 {
		contextBuilt.Metadata = maps.Clone(b.built.Metadata)
	}
	return contextBuilt
}
