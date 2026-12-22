package compaction

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

const (
	// DefaultPageBytes is the page size of a ReadBack that sets none: the most
	// one page holds, in bytes, about 8K tokens. It is the line past which a
	// Tool Result is spilled and the size of a page of read_result and
	// read_segment.
	DefaultPageBytes = 32 << 10
	// minPageBytes is the least a page may hold.
	minPageBytes = 256
	// decimalBase is the base page numbers are written in, so 9, 99 and 999 are
	// the most pages a number of one, two and three digits counts.
	decimalBase = 10
)

// ReadBack is the default core.ReadBack: it offers the two tools that read
// back what compaction and the spill moved out of the Context, and owns the
// page size they and the spill share. Install it with core.WithReadBack.
//
//	core.WithReadBack(compaction.ReadBack{Originals: compaction.OriginalsOf(rec, st)})
//
// The tools are fixed, since a Segment already written names them: read_result
// (ref.ReadResult) returns the original of a ref, a Tool Result or a Message,
// page by page, and read_segment (ref.ReadSegment) returns one Segment's
// Messages word for word. Their IDs, the paging, the escaping, the read Effect
// and the wording belong to ReadBack; where the originals are belongs to
// Originals.
type ReadBack struct {
	// Originals finds the originals. It is required.
	Originals Originals
	// PageSize is the most one page holds, in bytes, with the lines the tools
	// write around it: the spill threshold, the pages the preview counts and the
	// pages of both tools. Zero means DefaultPageBytes, and one below 256 is 256.
	PageSize int
	// Location is the time zone of the times read_segment shows; nil means UTC.
	Location *time.Location
	// ThroughCall says that the Session offers the two tools behind call
	// (core.WithPickSource) and does not declare them, so a page names the next
	// one by the call the model makes there. It only words the pages: where the
	// tools are is the host's to say.
	ThroughCall bool
}

// throughCall writes the call of a read tool that is behind call, as the model
// makes it: call {"name":"read_segment","parameters":{"segment":1}}. input is
// the tool's own input, so what a model copies always fits the tool's schema.
// Marshal writes the < of a tag as \u003c, which leaves nothing to escape when
// the text goes into a Segment or a request.
// [CONTRACT] a model runs an undeclared tool only through call, whose arguments are JSON; words like read_result(ref) name a tool its list does not have.
func throughCall(tool string, input any) string {
	parameters, _ := json.Marshal(input)
	return fmt.Sprintf(`%s {"name":%q,"parameters":%s}`, models.CallToolName, tool, parameters)
}

// PageBytes implements core.ReadBack: PageSize, the one page size of the
// spill and the read tools.
func (r ReadBack) PageBytes() int {
	if r.PageSize <= 0 {
		return DefaultPageBytes
	}
	return max(r.PageSize, minPageBytes)
}

// frame is what the read tools write around the lines of a page.
type frame struct {
	// name is what is read, as the last page and an error call it.
	name string
	// head is the text before the lines, up to its line break.
	head func(page, pages int) string
	// more is the call that reads the page next.
	more func(next int) string
}

// foot is the line after the lines of a page.
func (f frame) foot(page, pages int) string {
	if page < pages {
		return "More: " + f.more(page+1) + "."
	}
	return "End of " + f.name + "."
}

// room is what a page of limit bytes has left for its lines, each with its line
// break, while no page number is above most.
func (f frame) room(limit, most int) int {
	return limit - len(f.head(most, most)) - max(len(f.foot(most-1, most)), len(f.foot(most, most)))
}

// within is f, or f in fewer words where a long name or a small page would
// leave less than a quarter of the page for the lines: first without what the
// head says besides the page, then without the name.
func (f frame) within(limit int) frame {
	if f.room(limit, 1) < limit/4 {
		f.head = func(page, pages int) string { return fmt.Sprintf("Page %d of %d.\n", page, pages) }
	}
	if f.room(limit, 1) < limit/4 {
		f.name, f.more = "it", func(next int) string { return fmt.Sprintf("the same call with page %d", next) }
	}
	return f
}

// paginate cuts what split gives into the pages that f, within the page size,
// goes around. split returns lines of at most the bytes it is given.
// [CONTRACT] a page is within PageBytes with its frame: it goes back as a Tool Result, and the Session spills one a byte longer, whose ref leads the model to a page that is spilled again, without end.
func (r ReadBack) paginate(f frame, split func(most int) []string) (frame, [][]string) {
	limit := r.PageBytes()
	f = f.within(limit)
	// The numbers in a frame take room too, and more of them the more pages there are.
	for most := decimalBase - 1; ; most = most*decimalBase + decimalBase - 1 {
		room := f.room(limit, most)
		if pages := text.Paginate(split(room-len("\n")), room); len(pages) <= most {
			return f, pages
		}
	}
}

// page returns one page of what split gives, in f.
func (r ReadBack) page(f frame, page int, split func(most int) []string) (string, error) {
	page = max(page, 1)
	shown, pages := r.paginate(f, split)
	if page > len(pages) {
		return "", readErrorf("%s has %d pages; there is no page %d", f.name, len(pages), page)
	}
	return shown.head(page, len(pages)) + strings.Join(pages[page-1], "\n") + "\n" + shown.foot(page, len(pages)), nil
}

// Tools implements core.ToolSource. It always offers read_result and
// read_segment from the start, so the tool list does not change on the first
// spill or the first compaction and the provider's prompt cache stays intact.
func (r ReadBack) Tools(context.Context) ([]models.Tool, error) {
	if r.Originals == nil {
		return nil, models.ErrorOf(models.CodeInvalidArgument, "compaction: ReadBack has no Originals")
	}
	return []models.Tool{r.resultTool(), r.segmentTool()}, nil
}

// segments lists the Segments of the Context when Originals can.
func (r ReadBack) segments() (segments []core.Segment, listed bool) {
	lister, ok := r.Originals.(interface{ Segments() []core.Segment })
	if !ok {
		return nil, false
	}
	return lister.Segments(), true
}

// ReadBack implements this Extension, which the compiler checks here.
var _ core.ReadBack = ReadBack{}
