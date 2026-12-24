package window

import (
	"context"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	messagesTitle       = "Next request preview"
	messagePreviewRunes = 160
)

// messagesHead identifies a snapshot within one conversation. State also
// distinguishes the start of a replacement Record with the same Head.
type messagesHead struct {
	state *timeline.State
	head  uint64
}

func messagesAt(state *timeline.State) messagesHead {
	return messagesHead{state, state.Head()}
}

// requestMessages is the inspection for one Head, ready to display.
type requestMessages struct {
	at               messagesHead
	rows             []contextMessage
	beforeCompaction bool
	err              error
}

// followMessages lives only while an idle conversation's preview is open.
// A Run can change the history on every event. Inspect once it settles.
func (p *contextPage) followMessages() {
	cv := p.cv
	result := ui.NewSignal[*requestMessages](nil)
	var reading asking
	ui.OnCleanup(reading.drop)
	load := func(at messagesHead) {
		reading.drop()
		if cached := cv.contextMessages; cached != nil && cached.at == at {
			result.Set(cached)
			return
		}
		result.Set(nil)
		p.loadMessages(reading.next(p.a.daemon), at, result)
	}
	ui.Watch(func() messagesHead { return messagesAt(cv.state()) }, func(at, _ messagesHead) { load(at) })
	ui.DynamicOn(result.Get, func(r *requestMessages) {
		contextMessageList(r, func() { load(messagesAt(cv.live.Peek())) })
	})
}

// loadMessages is an ask and no fetch: the pane has room for nothing but the
// preview, so it says why there is none.
func (p *contextPage) loadMessages(d *daemon, at messagesHead, shown *ui.Signal[*requestMessages]) {
	cv := p.cv
	rate := at.state.Contents().Rate
	ask(d, func(daemon Backend, ctx context.Context) (*requestMessages, error) {
		report, err := daemon.Context(ctx, cv.id)
		if err != nil {
			return nil, err
		}
		return &requestMessages{at: at, rows: contextMessageRows(report, rate), beforeCompaction: report.CompactionPending}, nil
	}, func(read *requestMessages, err error) {
		switch {
		case messagesAt(cv.live.Peek()) != at:
		case err != nil:
			shown.Set(&requestMessages{at: at, err: err})
		default:
			cv.contextMessages = read
			shown.Set(read)
		}
	})
}

func contextMessageList(result *requestMessages, retry func()) {
	switch {
	case result == nil:
		label("Loading")
	case result.err != nil:
		ui.Row().Style(s.Gap(gapTight)).Children(func() {
			ui.Text(problemOf("The next request could not be read", result.err)).Style(s.FontSize(sizeCaption), s.TextColor(colors.text2), s.Grow(1), s.MinWidth(0))
			textButton("retry-context-messages", "Retry", nil, nil).OnClick(retry)
		})
	case len(result.rows) == 0:
		label("Nothing to preview")
	default:
		ui.Column().Style(s.Gap(gapTight)).Children(func() {
			if result.beforeCompaction {
				label("This preview shows the request before compaction.")
			}
			for _, m := range result.rows {
				contextMessageRow(m)
			}
		})
	}
}

func contextMessageRow(m contextMessage) {
	c := ui.Current()
	open := ui.NewSignal(false)
	block().Style(s.Radius(radiusControl), s.Padding(gapTight), s.Gap(gapTight)).Children(func() {
		ui.Row().Style(s.Align(s.Start), s.Gap(gapTight)).Children(func() {
			foldButton("message-"+m.index, m.role+" "+m.index, open).
				Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Grow(1), s.MinWidth(0), s.Padding(0, gapTight, gapTight, gapTight)).Children(func() {
				contextMessageHead(m, open)
				ui.Show(func() bool { return !open.Get() }, func() {
					label(m.preview).Style(s.TextColor(colors.text2))
				})
			})
			textButton("copy-"+m.index, "Copy", nil, nil).Label("Copy " + m.role + " " + m.index).
				OnClick(func() { c.WriteClipboard(m.body) })
		})
		ui.Show(open.Get, func() {
			ui.Text(m.body).Selectable().Style(s.Font("monospace"), s.FontSize(sizeCode), s.TextColor(colors.text2), s.Padding(0, gapTight, gapTight, gapTight))
		})
	})
}

func contextMessageHead(m contextMessage, open *ui.Signal[bool]) {
	ui.Row().Style(s.Height(controlHeight), s.Gap(gapTight)).Children(func() {
		foldMark(open, iconSize)
		figures(m.role, colors.text2).Style(s.Padding(1, gapTight), s.Radius(radiusPick), s.Background(colors.fill2))
		ui.Text(m.index).Style(s.FontSize(sizeCaption), s.TextColor(colors.muted), s.FontFeatures("tnum"), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		figures("~"+thousands(m.tokens)+" tok", colors.muted)
	})
}

type contextMessage struct {
	role, index, body, preview string
	tokens                     int
}

// contextMessageRows are the pieces of the request that report describes, each
// sized at rate like the parts of the Context they are read beside.
func contextMessageRows(report record.Report, rate timeline.TokenRate) []contextMessage {
	request := report.Request
	rows := make([]contextMessage, 0, 2+len(request.Messages))
	if text := request.SystemInstructions; strings.TrimSpace(text) != "" {
		rows = append(rows, messageRow("System", "instructions", text))
	}
	if len(request.Tools) > 0 {
		rows = append(rows, toolDefinitionsRow(request.Tools, report.Parts))
	}
	for i, m := range request.Messages {
		body := messageBody(m)
		rows = append(rows, messageRow(messageRole(m.Role, body), "#"+strconv.Itoa(i+1), body))
	}
	for i := range rows {
		rows[i].tokens = rate.Tokens(rows[i].tokens)
	}
	return rows
}

// toolDefinitionsRow shows the tools offered in this preview. Unloaded
// catalog entries and results from previous calls are separate.
func toolDefinitionsRow(tools []models.ToolSpec, parts []core.ContextPart) contextMessage {
	names := make([]string, len(tools))
	var body strings.Builder
	for i, tool := range tools {
		names[i] = tool.ID
		if i > 0 {
			body.WriteString("\n\n")
		}
		body.WriteString(tool.ID)
		if tool.Description != "" {
			body.WriteByte('\n')
			body.WriteString(tool.Description)
		}
		if len(tool.InputSchema) > 0 {
			body.WriteByte('\n')
			body.Write(tool.InputSchema)
		}
	}
	var tokens int
	for _, part := range parts {
		if part.Kind == core.ContextPartKindTools {
			tokens += part.Tokens
		}
	}
	return contextMessage{
		role: "Tools", index: plural(len(tools), "definition"), body: body.String(),
		preview: messagePreview(strings.Join(names, ", ")), tokens: tokens,
	}
}

func messageRow(role, index, body string) contextMessage {
	return contextMessage{
		role: role, index: index, body: body, preview: messagePreview(body),
		tokens: contract.EstimateTokens(len(body)),
	}
}
