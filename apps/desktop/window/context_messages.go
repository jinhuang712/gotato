package window

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	messagesTitle       = "Messages sent to the model"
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
	at   messagesHead
	rows []contextMessage
	err  error
}

// messagesSection adds a disclosure at the foot of the Context view. Its title
// stands at the column's edge, as the titles of the sections above it, and its
// chevron follows it.
func (a *App) messagesSection(cv *conversation) {
	open := ui.NewSignal(false)
	result, retry := a.followMessages(cv, open)
	ui.Column().Style(s.Gap(gapTight)).Children(func() {
		a.messageToggle("context-messages", messagesTitle, open).
			Style(s.Height(controlHeight), s.Padding(0, padControl), s.Margin(0, 0, 0, -padControl)).Children(func() {
			ui.Text(messagesTitle).Style(s.FontSize(sizeUI), s.SingleLine(true))
			a.messageChevron(open)
		})
		ui.Show(open.Get, func() { ui.DynamicOn(result.Get, func(r *requestMessages) { a.messageList(r, retry) }) })
	})
}

// followMessages inspects only on demand. A request can finish after the
// disclosure closes, so reopening at the same Head can use that result.
func (a *App) followMessages(cv *conversation, open *ui.Signal[bool]) (*ui.Signal[*requestMessages], func()) {
	result := ui.NewSignal[*requestMessages](nil)
	var asked messagesHead
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	load := func(at messagesHead) {
		cancel()
		asked = at
		if cached := cv.contextMessages; cached != nil && cached.at == at {
			result.Set(cached)
			return
		}
		result.Set(nil)
		ctx, stop := context.WithCancel(a.ctx)
		cancel = stop
		go a.loadMessages(ctx, cv, at, result)
	}
	ui.Watch(func() messagesHead {
		if open.Get() {
			return messagesAt(cv.state())
		}
		return messagesHead{}
	}, func(at, _ messagesHead) {
		if at.state != nil && at != asked {
			load(at)
		}
	})
	return result, func() { load(messagesAt(cv.live.Peek())) }
}

func (a *App) loadMessages(ctx context.Context, cv *conversation, at messagesHead, shown *ui.Signal[*requestMessages]) {
	result := &requestMessages{at: at}
	if a.cfg.Backend == nil {
		result.err = errors.New("the Daemon is unavailable")
	} else {
		report, err := a.cfg.Backend.Context(ctx, cv.id)
		result.err = err
		if err == nil {
			result.rows = contextMessageRows(report.Request)
		}
	}
	a.cfg.Post(func() {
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

func (a *App) messageList(result *requestMessages, retry func()) {
	switch {
	case result == nil:
		a.label("Loading")
	case result.err != nil:
		ui.Row().Style(s.Gap(gapTight)).Children(func() {
			ui.Text(result.err.Error()).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.Grow(1), s.MinWidth(0))
			a.textButton("retry-context-messages", "Retry", nil, nil).OnClick(retry)
		})
	case len(result.rows) == 0:
		a.label("No messages")
	default:
		ui.Column().Style(s.Gap(gapTight)).Children(func() {
			for _, m := range result.rows {
				a.contextMessageRow(m)
			}
		})
	}
}

func (a *App) messageToggle(key, label string, open *ui.Signal[bool]) ui.Element {
	return ui.ButtonBase().Key(key).Label(label).Expanded(open).
		Style(s.Justify(s.Start), s.Gap(gapTight), s.Radius(radiusControl), s.Cursor(s.CursorPointer), ground).
		OnClick(func() { open.Set(!open.Peek()) })
}

func (a *App) messageChevron(open *ui.Signal[bool]) {
	ui.Show(open.Get, func() { a.mark(iconDown, a.look.muted, iconSize) }, func() { a.mark(iconRight, a.look.muted, iconSize) })
}

func (a *App) contextMessageRow(m contextMessage) {
	c := ui.Current()
	open := ui.NewSignal(false)
	a.block().Style(s.Radius(radiusControl), s.Padding(gapTight), s.Gap(gapTight)).Children(func() {
		ui.Row().Style(s.Align(s.Start), s.Gap(gapTight)).Children(func() {
			a.messageToggle("message-"+m.index, m.role+" "+m.index, open).
				Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Grow(1), s.MinWidth(0), s.Padding(0, gapTight, gapTight, gapTight)).Children(func() {
				a.contextMessageHead(m, open)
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

func (a *App) contextMessageHead(m contextMessage, open *ui.Signal[bool]) {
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

func contextMessageRows(request models.ModelRequest) []contextMessage {
	rows := make([]contextMessage, 0, 1+len(request.Messages))
	if text := request.SystemInstructions; strings.TrimSpace(text) != "" {
		rows = append(rows, messageRow("System", "system_instructions", text))
	}
	for i, m := range request.Messages {
		body := messageBody(m)
		rows = append(rows, messageRow(messageRole(m.Role, body), "#"+strconv.Itoa(i+1), body))
	}
	return rows
}

func messageRow(role, index, body string) contextMessage {
	return contextMessage{
		role: role, index: index, body: body, preview: messagePreview(body),
		tokens: (len(body) + bytesPerToken - 1) / bytesPerToken,
	}
}

func messageRole(role models.Role, text string) string {
	switch role {
	case models.RoleUser:
		if strings.HasPrefix(text, "<segment ") || strings.HasPrefix(text, "<segment>") {
			return "Summary"
		}
		return "User"
	case models.RoleAssistant:
		return "Assistant"
	case models.RoleToolResult:
		return "Tool"
	case models.RoleNotice, "system", "developer":
		return "System"
	default:
		return "Message"
	}
}

func messageBody(m models.Message) string {
	var lines []string
	var safeError string
	parts := m.Parts
	if r := m.ToolResult; r != nil {
		lines = append(lines, fmt.Sprintf("Result %s · %s", r.CallID, r.Status))
		if len(parts) == 0 {
			parts = r.Content
		}
		safeError = r.SafeError
	}
	for _, p := range parts {
		lines = append(lines, messagePart(p))
		if p.Kind == models.ContentKindText && p.Text == safeError {
			safeError = ""
		}
	}
	if safeError != "" {
		lines = append(lines, safeError)
	}
	for _, call := range m.ToolCalls {
		lines = append(lines, fmt.Sprintf("Call %s(%s)", call.ToolID, call.Arguments))
	}
	return strings.Join(lines, "\n")
}

func messagePart(p models.ContentPart) string {
	switch p.Kind {
	case models.ContentKindReasoning:
		if p.Text == "" {
			return "[Reasoning artifact]"
		}
		return "Reasoning\n" + p.Text
	case models.ContentKindImage:
		return messageMedia("Image", p.MIMEType)
	case "file":
		return messageMedia("File", p.Metadata["name"])
	default:
		return p.Text
	}
}

func messageMedia(kind, detail string) string {
	if detail != "" {
		return "[" + kind + ": " + detail + "]"
	}
	return "[" + kind + "]"
}

func messagePreview(body string) string {
	n := 0
	for i := range body {
		if n == messagePreviewRunes {
			return strings.Join(strings.Fields(body[:i]), " ") + "…"
		}
		n++
	}
	return strings.Join(strings.Fields(body), " ")
}
