package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// A Tool Result whose text is longer than one page is spilled: its full text
// is stored in the Record as a tool_result_spilled Entry of its own, and the
// Tool Result Message that goes in the Transcript, and so in every Context,
// holds a preview and a ref. The model reads the rest with read_result.
//
// A Session spills only with a ReadBack installed (WithReadBack), so every ref
// it writes has a reader; the ReadBack owns the page size, which the spill
// threshold, the pages the preview counts and the read tools all use. A host may
// put read_result behind call, with WithPickSource; the preview then shows the
// call the Model makes for it there.

// WithReadBack installs the ReadBack that gives the Session its read tools and
// its page size, and turns the spill of large Tool Results on. A later call
// replaces an earlier one. NewSession fails with CodeInvalidArgument when its
// PageBytes is below 1 or it panics. Its Tools are asked with every other
// ToolSource, so a Tool ID it shares with another fails the Session whole.
func WithReadBack(readBack ReadBack) SessionOption {
	return func(c *sessionConfig) error {
		if readBack == nil {
			return runtimeError(models.CodeInvalidArgument, "WithReadBack", "ReadBack is nil", nil)
		}
		c.readBack = readBack
		return nil
	}
}

// installReadBack adds the ReadBack to the ToolSources and returns the page
// size it owns, 0 when none is installed.
func (c *sessionConfig) installReadBack() (int, error) {
	if c.readBack == nil {
		return 0, nil
	}
	var page int
	if err := callHost("ReadBack.PageBytes", func() error { page = c.readBack.PageBytes(); return nil }); err != nil {
		return 0, runtimeError(models.CodeInvalidArgument, "WithReadBack", "ReadBack.PageBytes failed", err)
	}
	if page < 1 {
		return 0, runtimeError(models.CodeInvalidArgument, "WithReadBack", "ReadBack.PageBytes is below 1", nil)
	}
	c.toolSources = append(c.toolSources, c.readBack)
	return page, nil
}

// cutRunes returns the first n bytes of s, less a rune cut in half.
func cutRunes(s string, n int) string {
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// spillBody is the text of a result as the spill stores it: its text Parts,
// joined with a line break.
func spillBody(content []models.ContentPart) string {
	var texts []string
	for _, part := range content {
		if part.Kind == models.ContentKindText {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// spillPreview is what stays in the Context of a spilled result: the start of
// the body, at most preview bytes, and a line that says how much was cut and
// how to read the rest in pages pages, with firstPage, the call that reads the
// first. The same body gives the same preview on every Instance.
func spillPreview(body string, pages, preview int, firstPage string) string {
	var b strings.Builder
	b.WriteString(cutRunes(body, preview))
	if !strings.HasSuffix(b.String(), "\n") {
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "[Result cut: %s, %d pages. Read it page by page with %s; the preview is only the start of page 1.]", humanBytes(len(body)), pages, firstPage)
	return b.String()
}

// resultPages is how many pages read_result makes of body under the ref name.
// The read_result of compaction.ReadBack says it, since what it writes around a
// page takes room in it. For any other they are the pages of the ReadBack's
// page size.
func (a *Session) resultPages(name, body string) int {
	pages := 0
	if entry, ok := a.tools.registry.lookup(ref.ReadResult); ok {
		if pager, ok := entry.tool.(interface{ ResultPages(name, body string) int }); ok {
			// [LIVENESS] a Tool of the host that panics here costs the count, not the result.
			_ = callHost("ResultPages", func() error { pages = pager.ResultPages(name, body); return nil })
		}
	}
	if pages < 1 {
		page := a.def.spillPage
		pages = len(text.Paginate(text.SplitLines(body, page), page))
	}
	return pages
}

// firstPageCall writes the call that reads page 1 of name, as the Model makes it
// in this Session.
func (a *Session) firstPageCall(name string) string {
	if a.tools.registry.throughCall(ref.ReadResult) {
		return firstPageThroughCall(name)
	}
	return fmt.Sprintf("%s(ref=%q, page=1)", ref.ReadResult, name)
}

// firstPageThroughCall is firstPageCall of a read_result that is behind call.
func firstPageThroughCall(name string) string {
	// [CONTRACT] call takes JSON, and a call ID is the provider's own text: %q would escape some of it as Go does and not as JSON.
	quoted, _ := json.Marshal(name)
	return fmt.Sprintf(`%s {"name":%q,"parameters":{"ref":%s,"page":1}}`, models.CallToolName, ref.ReadResult, quoted)
}

// The sizes humanBytes writes a length in.
const (
	kibibyte = 1 << 10
	mebibyte = 1 << 20
)

func humanBytes(n int) string {
	switch {
	case n >= mebibyte:
		return fmt.Sprintf("%.1f MiB", float64(n)/mebibyte)
	case n >= kibibyte:
		return fmt.Sprintf("%d KiB", (n+kibibyte-1)/kibibyte)
	}
	return fmt.Sprintf("%d bytes", n)
}

// keepsSpilled reports whether the Session's Transcript keeps what the spill
// writes: a record.Record or store.Writer declares Capabilities.Spill; over
// any other Transcript a Tool Result is committed whole.
func (a *Session) keepsSpilled() (keeps bool, failure *models.RuntimeError) {
	caps, failure := a.history.capabilities()
	return caps.Spill && failure == nil, failure
}

// spill spills a result whose text is longer than one page (the ReadBack's
// PageBytes), before it is committed, so the Message it becomes is small. The full text is written as a
// ToolResultSpilled Entry first, so the Message can record its position. It
// returns the result as the Transcript holds it: a preview in place of the
// text, the Parts that are not text kept as they were, and Spilled set.
func (a *Session) spill(ctx context.Context, runID models.RunID, turn models.TurnNumber, toolID string, result models.ToolResult) (models.ToolResult, *models.RuntimeError) {
	if a.def.spillPage < 1 {
		// No ReadBack: nothing would read the body back.
		return result, nil
	}
	keeps, failure := a.keepsSpilled()
	if failure != nil {
		return result, failure
	}
	if !keeps {
		return result, nil
	}
	if textBytes(result.Content) <= a.def.spillPage {
		return result, nil
	}
	body := spillBody(result.Content)
	if err := a.flush(ctx); err != nil {
		return result, err
	}
	written, err := a.writeEvents(ctx, []Event{ToolResultSpilled{Header: NewHeader(a.def.id, runID, turn), CallID: result.CallID, ToolID: toolID, Bytes: len(body), Body: body}})
	if err != nil {
		return result, err
	}
	// The Journal may return Events it had queued before this one, such as a
	// metadata change: the Seq is the number of the spilled body's own Entry.
	seq := spilledSeq(written, result.CallID)
	if seq == 0 {
		return result, runtimeError(models.CodeStoreFailure, "spill", "the Journal did not return the spilled result it wrote", nil)
	}
	name := ref.Result(string(result.CallID)).String()
	preview := spillPreview(body, a.resultPages(name, body), min(int(a.def.limits.SpillPreviewBytes), a.def.spillPage), a.firstPageCall(name))
	result.Content = spilledContent(result.Content, preview)
	result.Spilled = &models.SpilledResult{Seq: seq, Bytes: len(body)}
	return result, nil
}

// textBytes is the length of the text of the text Parts of parts.
func textBytes(parts []models.ContentPart) int {
	size := 0
	for _, part := range parts {
		if part.Kind == models.ContentKindText {
			size += len(part.Text)
		}
	}
	return size
}

// spilledSeq is the number of the ToolResultSpilled Event of call among
// written, or 0 when it is not there.
func spilledSeq(written []Event, call models.ToolCallID) uint64 {
	var seq uint64
	for _, event := range written {
		if spilled, ok := event.(ToolResultSpilled); ok && spilled.CallID == call {
			seq = spilled.Head().Number
		}
	}
	return seq
}

// spilledContent is the content of a spilled result: the preview in place of
// the text, then the Parts of parts that are not text, as they were.
func spilledContent(parts []models.ContentPart, preview string) []models.ContentPart {
	content := []models.ContentPart{{Kind: models.ContentKindText, Text: preview}}
	for _, part := range parts {
		if part.Kind != models.ContentKindText {
			content = append(content, part)
		}
	}
	return content
}
