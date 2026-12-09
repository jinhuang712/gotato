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
	Ref  string `json:"ref" description:"a ref from the conversation: calls:3.2 for the tool calls made at one place of a segment; result:call_9a2 for one of them, or for a result that was cut; msg:<id> for a message"`
	Page int    `json:"page,omitempty" description:"the page to read, from 1; a long result is read page by page"`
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
		"Returns what a ref in this conversation stands for, page by page: calls:3.2 lists the tool calls a segment left out, each with the ref of its result; "+
			"result:call_9a2 returns one tool result, with its call when a segment left it out; msg:m12 returns one message whole.",
		r.readResult)
	if err != nil {
		panic(err)
	}
	return models.ToolWithEffect(tool, models.ToolEffectRead)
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
	return r.pageOf(kind, name, body, page, fmt.Sprintf("%s(ref=%q", ref.ReadResult, name))
}

// pageOf is readPage for a body that the call more, less its page, reads.
func (r ReadBack) pageOf(kind, name, body string, page int, more string) (string, error) {
	page = max(page, 1)
	limit := r.PageBytes()
	pages := text.Paginate(text.SplitLines(body, limit), limit)
	if page > len(pages) {
		return "", readErrorf("%s has %d pages; there is no page %d", name, len(pages), page)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s, %d bytes. Page %d of %d.\n", kind, name, len(body), page, len(pages))
	b.WriteString(strings.Join(pages[page-1], "\n"))
	if page < len(pages) {
		fmt.Fprintf(&b, "\nMore: %s, page=%d).", more, page+1)
	} else {
		fmt.Fprintf(&b, "\nEnd of %s.", name)
	}
	return b.String(), nil
}

// hintOf is the text an ErrNoOriginal adds for the model, or "".
func hintOf(err error) string {
	var hinted interface{ Hint() string }
	if errors.As(err, &hinted) && errors.Is(err, ErrNoOriginal) {
		return hinted.Hint()
	}
	return ""
}
