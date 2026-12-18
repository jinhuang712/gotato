package core

import (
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
//   - The system part ends with TagsSentence in every request, so it stays the
//     same when a Message first holds a tagged Part.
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
	sorted := cloneToolSpecs(tools)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	return assembleRequestOrdered(built, sorted)
}

// assembleRequestOrdered lays out one ModelRequest keeping tools in the exact
// order given (base tools sorted by ID, then dynamic ToolSource tools, then
// loaded catalog tools in load order) so loading a tool never shifts the
// prefix of earlier tool definitions.
func assembleRequestOrdered(built ModelContext, tools []models.ToolSpec) (models.ModelRequest, string) {
	messages := ForModel(built.Messages)
	system := built.renderSystem()
	if system != "" {
		system += "\n\n"
	}
	// The sentence is there from the first request on: a provider binds
	// reasoning and its cache to the system part, so no later Message may
	// change it.
	system += TagsSentence
	request := models.ModelRequest{
		SystemInstructions: system,
		Messages:           messages,
		Tools:              cloneToolSpecs(tools),
	}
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
// bytes between Turns. A reply cut off mid-stream (StopReasonCutOff) is sent as
// far as it got when the notice of its cut follows it, so the Model reads what
// it had said and why it stops there; one with no such notice is left out
// (cutOffHidden).
//
// Text that imitates one of Gotato's four tags (see EscapeTags) is escaped in
// user and assistant text, json Parts (with the JSON escape for "<", so the
// value stays), Tool Result content and SafeError, so neither a
// user, outside data nor the model's own words can speak as the system. A Part
// marked MetaTag is Gotato's own tagged text and is left as it is.
func ForModel(messages []models.Message) []models.Message {
	out := make([]models.Message, 0, len(messages))
	for i, message := range messages {
		if cutOffHidden(messages, i) {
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
	parts := message.Parts
	if result := message.ToolResult; result != nil {
		// [CONTRACT] older Messages may store their output in ToolResult.Content alone.
		if len(parts) == 0 {
			parts = result.Content
		}
		m.ToolResult = toolResultForModel(result)
	}
	m.Parts = make([]models.ContentPart, 0, len(parts))
	for _, part := range parts {
		if _, tagged := part.Metadata[MetaTag]; !tagged {
			part.Text = escapePartText(part)
		}
		part.Metadata = nil
		part.Data = slices.Clone(part.Data)
		part.Signature = slices.Clone(part.Signature)
		m.Parts = append(m.Parts, part)
	}
	return m
}

// toolResultForModel is a copy of source reduced to the fields a provider
// needs, with its text escaped as ForModel says.
func toolResultForModel(source *models.ToolResult) *models.ToolResult {
	return &models.ToolResult{
		CallID:      source.CallID,
		Status:      source.Status,
		SafeError:   text.EscapeTags(source.SafeError),
		LoadedTools: slices.Clone(source.LoadedTools),
	}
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
	request, _ := assembleRequestOrdered(built, a.tools.registry.visibleSpecs())
	request.LoadedTools, request.UnloadedTools = a.tools.registry.catalogView()
	prefix := prefixHash(request)
	request.Sampling = a.def.sampling
	request.CacheKey = a.def.cacheKey
	return built, request, prefix, nil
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
	contextBuilt.Parts = contextParts(b.built, b.request)
	// The builder's Metadata keeps its own key, so it can never replace
	// a count above with its string form.
	if len(b.built.Metadata) > 0 {
		contextBuilt.Metadata = maps.Clone(b.built.Metadata)
	}
	return contextBuilt
}
