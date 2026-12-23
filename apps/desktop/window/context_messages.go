package window

import (
	"context"
	"errors"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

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
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	load := func(at messagesHead) {
		cancel()
		if cached := cv.contextMessages; cached != nil && cached.at == at {
			result.Set(cached)
			return
		}
		result.Set(nil)
		ctx, stop := context.WithCancel(p.a.daemon.ctx)
		cancel = stop
		go p.loadMessages(ctx, at, result)
	}
	ui.Watch(func() messagesHead { return messagesAt(cv.state()) }, func(at, _ messagesHead) { load(at) })
	ui.DynamicOn(result.Get, func(r *requestMessages) {
		p.messageList(r, func() { load(messagesAt(cv.live.Peek())) })
	})
}

func (p *contextPage) loadMessages(ctx context.Context, at messagesHead, shown *ui.Signal[*requestMessages]) {
	a, cv := p.a, p.cv
	result := &requestMessages{at: at}
	if a.daemon.Backend == nil {
		result.err = errors.New("the Daemon is unavailable")
	} else {
		report, err := a.daemon.Context(ctx, cv.id)
		result.err = err
		if err == nil {
			result.rows = contextMessageRows(report)
			result.beforeCompaction = report.CompactionPending
		}
	}
	a.daemon.post(func() {
		// [DATA-LOSS] a superseded request cannot replace a newer preview.
		if ctx.Err() != nil || messagesAt(cv.live.Peek()) != at {
			return
		}
		if result.err == nil {
			cv.contextMessages = result
		}
		shown.Set(result)
	})
}

func (p *contextPage) messageList(result *requestMessages, retry func()) {
	a := p.a
	switch {
	case result == nil:
		a.label("Loading")
	case result.err != nil:
		ui.Row().Style(s.Gap(gapTight)).Children(func() {
			ui.Text(problemOf("The next request could not be read", result.err)).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.Grow(1), s.MinWidth(0))
			a.textButton("retry-context-messages", "Retry", nil, nil).OnClick(retry)
		})
	case len(result.rows) == 0:
		a.label("Nothing to preview")
	default:
		ui.Column().Style(s.Gap(gapTight)).Children(func() {
			if result.beforeCompaction {
				a.label("This preview shows the request before compaction.")
			}
			for _, m := range result.rows {
				p.contextMessageRow(m)
			}
		})
	}
}

func (p *contextPage) contextMessageRow(m contextMessage) {
	a, c := p.a, ui.Current()
	open := ui.NewSignal(false)
	a.block().Style(s.Radius(radiusControl), s.Padding(gapTight), s.Gap(gapTight)).Children(func() {
		ui.Row().Style(s.Align(s.Start), s.Gap(gapTight)).Children(func() {
			a.messageToggle("message-"+m.index, m.role+" "+m.index, open).
				Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Grow(1), s.MinWidth(0), s.Padding(0, gapTight, gapTight, gapTight)).Children(func() {
				p.contextMessageHead(m, open)
				ui.Show(func() bool { return !open.Get() }, func() {
					a.label(m.preview).Style(s.TextColor(a.look.text2))
				})
			})
			a.textButton("copy-"+m.index, "Copy", nil, nil).Label("Copy " + m.role + " " + m.index).
				OnClick(func() { c.WriteClipboard(m.body) })
		})
		ui.Show(open.Get, func() {
			ui.Text(m.body).Selectable().Style(s.Font("monospace"), s.FontSize(sizeCode), s.TextColor(a.look.text2), s.Padding(0, gapTight, gapTight, gapTight))
		})
	})
}

func (p *contextPage) contextMessageHead(m contextMessage, open *ui.Signal[bool]) {
	a := p.a
	ui.Row().Style(s.Height(controlHeight), s.Gap(gapTight)).Children(func() {
		a.messageChevron(open)
		a.figures(m.role, a.look.text2).Style(s.Padding(1, gapTight), s.Radius(radiusPick), s.Background(a.look.fill2))
		ui.Text(m.index).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.FontFeatures("tnum"), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		a.figures("~"+thousands(m.tokens)+" tok", a.look.muted)
	})
}

type contextMessage struct {
	role, index, body, preview string
	tokens                     int
}

func contextMessageRows(report record.Report) []contextMessage {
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
		tokens: estimatedTokens(len(body)),
	}
}
