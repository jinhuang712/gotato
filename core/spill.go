package core

import (
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// A Tool Result whose text is longer than one page is spilled: its full text is
// stored in the Record as a tool_result_spilled Entry of its own, and the Tool
// Result Message that goes in the Transcript, and so in every Context, holds a
// preview and a ref. The model reads the rest with read_result. JSON is text
// here, as it is for the model.
//
// A Session spills only with a ReadBack installed (WithReadBack), so every ref
// it writes has a reader; the ReadBack owns the page size, which the spill
// threshold, the pages the preview counts and the read tools all use. A host may
// put read_result behind call, with WithPickSource; the preview then shows the
// call the Model makes for it there.

// splitText splits a result into the body that a spill stores, its text and
// JSON Parts joined with a line break, and the Parts that stay as they are.
func splitText(content []models.ContentPart) (body string, rest []models.ContentPart) {
	var texts []string
	for _, part := range content {
		if part.Kind == models.ContentKindText || part.Kind == models.ContentKindJSON {
			texts = append(texts, part.Text)
		} else {
			rest = append(rest, part)
		}
	}
	return strings.Join(texts, "\n"), rest
}

// spillPreview is what stays in the Context of a spilled result: the start of
// the body, at most preview bytes, and after it the note, a line that says how
// much was cut and how to read the rest in pages pages, with firstPage, the call
// that reads the first. The same body gives the same preview on every Instance.
func spillPreview(body string, pages, preview int, firstPage string) (kept, note string) {
	kept = body[:text.Cut(body, preview)]
	note = fmt.Sprintf("[Result cut: %s, %d pages. Read it page by page with %s; the preview is only the start of page 1.]", humanBytes(len(body)), pages, firstPage)
	if !strings.HasSuffix(kept, "\n") {
		note = "\n" + note
	}
	return kept, note
}

// resultPages is how many pages read_result makes of body under the ref name.
// The read_result of compaction.ReadBack says it, since what it writes around a
// page takes room in it. For any other they are pages of page bytes.
func resultPages(tools *toolView, name, body string, page int) int {
	pages := 0
	if entry, ok := tools.names[ref.ReadResult]; ok {
		if pager, ok := entry.tool.(interface{ ResultPages(name, body string) int }); ok {
			// [LIVENESS] a Tool of the host that panics here costs the count, not the result.
			pages, _ = hostValue("ResultPages", func() int { return pager.ResultPages(name, body) })
		}
	}
	if pages < 1 {
		pages = len(text.Paginate(text.SplitLines(body, page), page))
	}
	return pages
}

// firstPageCall writes the call that reads page 1 of name, as the Model makes it
// in this Session.
func firstPageCall(tools *toolView, name string) string {
	if tools.names[ref.ReadResult].behindCall {
		return firstPageThroughCall(name)
	}
	return fmt.Sprintf("%s(ref=%q, page=1)", ref.ReadResult, name)
}

// firstPageThroughCall is firstPageCall of a read_result that is behind call.
func firstPageThroughCall(name string) string {
	return text.CallThrough(models.CallToolName, ref.ReadResult, struct {
		Ref  string `json:"ref"`
		Page int    `json:"page"`
	}{name, 1})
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
func (s *Session) keepsSpilled() (keeps bool, failure *models.RuntimeError) {
	caps, failure := s.history.capabilities()
	return caps.Spill && failure == nil, failure
}

// spill moves a result whose text is longer than one page (the ReadBack's
// PageBytes) out to the Record before it is committed, so the Message it becomes
// is small. The full text is written as a ToolResultSpilled Entry first, so the
// Message can record its position. It returns the result as the Transcript holds
// it: a preview in place of the text, the other Parts as they were, and Spilled
// set.
func (t *turn) spill(toolID string, result models.ToolResult) (models.ToolResult, *models.RuntimeError) {
	r, s := t.run, t.run.s
	body, rest := splitText(result.Content)
	// With no ReadBack nothing would read the body back.
	if s.def.spillPage < 1 || len(body) <= s.def.spillPage {
		return result, nil
	}
	if keeps, failure := s.keepsSpilled(); failure != nil || !keeps {
		return result, failure
	}
	// The Tool already ran: a canceled Run still stores its body.
	ctx, cancel := finalContext(r.ctx)
	defer cancel()
	if err := s.flush(ctx); err != nil {
		return result, err
	}
	written, err := s.writeEvents(ctx, []Event{ToolResultSpilled{Header: r.header(), CallID: result.CallID, ToolID: toolID, Bytes: len(body), Body: body}})
	if err != nil {
		return result, err
	}
	seq := numberOf(written, EventKindToolResultSpilled)
	if seq == 0 {
		return result, runtimeError(models.CodeStoreFailure, "spill", "the Journal did not return the spilled result it wrote", nil)
	}
	name := ref.Result(string(result.CallID)).String()
	tools := t.request.tools
	kept, note := spillPreview(body, resultPages(tools, name, body, s.def.spillPage), min(int(s.def.limits.SpillPreviewBytes), s.def.spillPage), firstPageCall(tools, name))
	result.Content = append(textContent(kept+note), rest...)
	result.Spilled = &models.SpilledResult{Seq: seq, Bytes: len(body), NoteBytes: len(note)}
	return result, nil
}
