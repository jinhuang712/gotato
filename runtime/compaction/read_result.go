package compaction

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// readResultInput is the input of read_result.
type readResultInput struct {
	Ref  string `json:"ref" description:"Copy a ref from the conversation, e.g. calls:3.2, result:call_9a2 or msg:m12"`
	Page int    `json:"page,omitempty" description:"Page number, starting at 1"`
}

// resultTool returns the read_result tool. It reads the full text of a Tool
// Result or a Message by its ref, page by page, from the Originals, so a
// spilled result, one a Segment left out and a message a Segment kept are read
// the same way. It reads only its own Session's: a ref that names none of them
// fails as a Tool Result that says what the Originals offers to read. Its
// Effect is read, so every Effect cap keeps it.
//
// The pages are those of read_segment (text.Paginate), and the text carries
// no tag of its own: like any Tool Result it has the four tags escaped when it
// goes into a request.
func (r ReadBack) resultTool() models.Tool {
	tool, err := models.NewFuncTool(ref.ReadResult,
		"Read a message or tool result by ref. A calls ref lists the omitted calls and their result refs.",
		r.readResult)
	if err != nil {
		panic(err)
	}
	return resultPager{models.ToolWithEffect(tool, models.ToolEffectRead), r}
}

// resultPager is read_result, which also tells the core how many pages it makes
// of a spilled result, so the preview counts the pages the model will find.
type resultPager struct {
	models.Tool

	readBack ReadBack
}

// ResultPages is how many pages read_result makes of body under the ref name.
func (p resultPager) ResultPages(name, body string) int {
	_, pages := p.readBack.paginate(p.readBack.resultFrame("Result", name, body), linesOf(body))
	return len(pages)
}

func (r ReadBack) readResult(ctx context.Context, in readResultInput) (string, error) {
	parsed, ok := ref.Parse(in.Ref)
	if !ok {
		// The zero Ref asks the Originals what there is to read.
		_, err := r.Originals.Ref(ctx, ref.Ref{})
		return "", readErrorf("%q is not a ref; a ref looks like %s<call_id>, %s<message_id> or %s<segment>.<group>%s", in.Ref, ref.ResultPrefix, ref.MessagePrefix, ref.CallsPrefix, hintOf(err))
	}
	name := parsed.String()
	if parsed.Kind == ref.KindCalls {
		return r.readCalls(ctx, parsed, in.Page)
	}
	found, err := r.Originals.Ref(ctx, parsed)
	switch {
	case errors.Is(err, ErrRemoved):
		return fmt.Sprintf("%s was removed from the Record, so only what the conversation keeps of it is left.", name), nil
	case errors.Is(err, ErrNoOriginal):
		return "", readErrorf("there is nothing in this conversation with the ref %s%s", name, hintOf(err))
	case err != nil:
		return "", readErrorf("%s could not be read", name)
	}
	if found.ToolResult != nil {
		return r.readPage("Result", name, callText(found)+toolResultText(found), in.Page)
	}
	var parts []string
	for _, part := range found.Parts {
		if t := textOfPart(part); t != "" {
			parts = append(parts, t)
		}
	}
	return r.readPage("Message ("+string(found.Role)+")", name, strings.Join(parts, "\n"), in.Page)
}

// readCalls lists the Tool calls of a group, a line each with the ref of its
// result, from the Messages the Segment closed over.
func (r ReadBack) readCalls(ctx context.Context, calls ref.Ref, page int) (string, error) {
	number, group, _ := calls.Group()
	if _, err := r.findRef(number); err != nil {
		return "", err
	}
	messages, complete, err := r.readOriginals(ctx, number)
	if err != nil {
		return "", err
	}
	if !complete {
		// The groups are counted from the Segment's first Message.
		return fmt.Sprintf("%s was removed from the Record, at least in part, so only what the conversation keeps of it is left.", calls), nil
	}
	groups := callGroups(messages)
	if group < 1 || group > len(groups) {
		return "", readErrorf("segment %d has %d groups of tool calls; there is no %s", number, len(groups), calls)
	}
	lines := make([]string, len(groups[group-1]))
	for i, line := range groups[group-1] {
		lines[i] = strings.TrimPrefix(renderLine(line, time.UTC), noClock+" ")
	}
	return r.readPage("Tool calls", calls.String(), strings.Join(lines, "\n"), page)
}

// callText is the line of the Tool call a result answers, with its arguments
// whole, when the Originals gave it: the Context no longer holds that call.
func callText(result models.Message) string {
	if len(result.ToolCalls) == 0 {
		return ""
	}
	call := result.ToolCalls[0]
	return "[call " + toolLabel(call.ToolID, string(call.ID)) + "] " + cutArgsFull(call.Arguments) + "\n"
}

// readPage returns one page of the body a ref names, with the line that says
// which page it is and how to read the next.
func (r ReadBack) readPage(kind, name, body string, page int) (string, error) {
	return r.page(r.resultFrame(kind, name, body), page, linesOf(body))
}

// resultFrame is the frame of the pages of the body a ref names.
func (r ReadBack) resultFrame(kind, name, body string) frame {
	return frame{name: name, head: bodyHead(kind, name, body), more: func(next int) string {
		if r.ThroughCall {
			return throughCall(ref.ReadResult, readResultInput{Ref: name, Page: next})
		}
		return fmt.Sprintf("%s(ref=%q, page=%d)", ref.ReadResult, name, next)
	}}
}

// bodyHead is the head of the pages of body.
func bodyHead(kind, name, body string) func(page, pages int) string {
	return func(page, pages int) string {
		return fmt.Sprintf("%s %s, %d bytes. Page %d of %d.\n", kind, name, len(body), page, pages)
	}
}

// linesOf splits body for paginate.
func linesOf(body string) func(most int) []string {
	return func(most int) []string { return text.SplitLines(body, most) }
}

// hintOf is the text an ErrNoOriginal adds for the model, or "".
func hintOf(err error) string {
	var hinted interface{ Hint() string }
	if errors.As(err, &hinted) && errors.Is(err, ErrNoOriginal) {
		return hinted.Hint()
	}
	return ""
}
