package window

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

type contextLimits struct {
	window     int
	soft, hard contextThreshold
}

type contextThreshold struct {
	tokens int
	known  bool
}

const (
	contextFigure     = 22
	contextShare      = 17
	contextTickOver   = 3
	contextTickWidth  = 1.5
	contextDetailBar  = 65
	contextShareWidth = 38
)

// The harness supplies model-specific soft limits. Its hard limit follows
// the runtime's window policy. Card warning colors are independent of both.
func (a *App) contextLimits() contextLimits {
	soft, known := a.sizeOf(a.model())
	window := a.windowTokens()
	policy := compaction.CompactPolicy{WindowTokens: window}
	return contextLimits{window, contextThreshold{soft.Tokens, known}, contextThreshold{policy.EffectiveCeilingTokens(), window > 0}}
}

var (
	breakdownNames = [partCount]string{"Instructions", "Tool definitions", "Segments", "Conversation", "Tool results"}
	breakdownMarks = [partCount]*ui.SVG{
		iconToolRead,
		icon(`<path d="M13.2 6.7a3.9 3.9 0 0 1-4.8 2.2l-4.2 4.2a1.33 1.33 0 1 1-1.9-1.9L6.6 7A3.85 3.85 0 0 1 11 2l-2.4 2.4.4 2 2 .4 2.4-2.4a4 4 0 0 1-.2 2.3Z"/>`),
		menuLayers, iconChat, iconToolBash,
	}
)

func contextNumber(n int) string {
	if n < thousand || n >= million {
		return thousands(n)
	}
	return strings.TrimSuffix(strconv.FormatFloat(float64(n)/thousand, 'f', 1, 64), ".0") + "k"
}

func (a *App) contextMeter(ctx timeline.Context, window int, height float32, rows *inspectionRows) ui.Element {
	return ui.Row().Style(s.Height(height), s.NoShrink(true), s.Gap(partsGap)).Children(func() {
		values := partTokens(ctx)
		for _, i := range heldParts(ctx) {
			var piece ui.Element
			if rows == nil {
				piece = ui.Box()
			} else {
				name := fmt.Sprintf("%s · %d tokens", breakdownNames[i], values[i])
				open := rows.row(breakdownNames[i])
				piece = ui.ButtonBase().Label(name).Tooltip(name).Expanded(open).OnClick(func() { open.Set(!open.Peek()) }).Style(s.Cursor(s.CursorPointer))
			}
			piece.Style(s.Height(s.Fill), s.Basis(0), s.Grow(float32(values[i])), s.Radius(partsRound), s.Background(a.look.parts[i]))
		}
		if spare := window - ctx.TotalTokens; spare > 0 || ctx.TotalTokens == 0 {
			ui.Box().Style(s.Height(s.Fill), s.Grow(float32(max(1, spare))), s.Radius(partsRound), s.Background(a.look.fill2))
		}
	})
}

func (a *App) capacity(ctx ui.Reader[timeline.Context], limits ui.Reader[contextLimits], rows *inspectionRows) {
	type reading struct {
		limits contextLimits
		ctx    timeline.Context
	}
	ui.DynamicOn(func() reading { return reading{limits.Get(), ctx.Get()} }, func(m reading) {
		n, l := m.ctx.TotalTokens, m.limits
		ui.Column().Style(s.Gap(cardPadY)).Children(func() {
			a.capacityHeadline(n, l.window)
			a.capacityBar(m.ctx, l, rows)
			a.capacityLegend(n, l)

		})
	})
}

func (a *App) capacityHeadline(n, window int) {
	ui.Row().Style(s.Gap(gapTight)).Children(func() {
		ui.Text(contextNumber(n)).Style(s.FontSize(contextFigure), s.FontWeight(weightMedium), s.FontFeatures("tnum"))
		unit := "tokens"
		if window > 0 {
			unit = "/ " + contextNumber(window) + " tokens"
		}
		ui.Text(unit).Style(s.FontSize(contextHeadingSize), s.TextColor(a.look.text2))
		ui.Spacer()
		if window > 0 {
			ui.Text(shareText(float64(n)/float64(window))).Style(s.FontSize(contextShare), s.FontWeight(weightMedium), s.TextColor(a.fullInk(float32(n)/float32(window), a.look.text)))
		}
	})
}

func (a *App) capacityBar(ctx timeline.Context, l contextLimits, rows *inspectionRows) {
	ui.Box().Style(s.Height(contextBar)).Children(func() {
		a.contextMeter(ctx, l.window, contextBar, rows).Style(s.Width(s.Fill))
		for _, v := range []int{l.soft.tokens, l.hard.tokens} {
			if v > 0 && v < l.window {
				ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(s.Percent(100*float32(v)/float32(l.window))), s.Top(-contextTickOver), s.Height(contextBar+2*contextTickOver), s.Width(contextTickWidth), s.Radius(1), s.Background(a.look.muted))
			}
		}
	})
}

func (a *App) capacityLegend(n int, l contextLimits) {
	ui.Row().Style(s.Gap(2 * gapLoose)).Children(func() {
		left := "Window size unavailable"
		if l.window > 0 {
			left = contextNumber(max(0, l.window-n)) + " available"
		}
		a.label(left).Style(s.Grow(1), s.MinWidth(0), s.TextColor(a.look.text2))
		if l.soft.tokens > 0 {
			a.label("Soft " + contextNumber(l.soft.tokens)).Style(s.TextColor(a.look.text2))
		}
		if l.hard.tokens > 0 {
			a.label("Hard " + contextNumber(l.hard.tokens)).Style(s.TextColor(a.look.text2))
		}
	})
}

type requestPart struct {
	name   string
	tokens int
}

func partDetails(parts []core.ContextPart, index int) []requestPart {
	var out []requestPart
	for _, p := range parts {
		group, name := 3, p.Name
		switch p.Kind {
		case core.ContextPartKindInstruction:
			group = 0
			if name == "" {
				name = "System instructions"
			}
		case core.ContextPartKindTools:
			group = 1
		case core.ContextPartKindSegment:
			group = 2
			name = "Segment #" + strings.TrimPrefix(name, "#")
		case core.ContextPartKindToolResult:
			group = 4
		case core.ContextPartKindReply:
			name = "Assistant replies"
		case core.ContextPartKindUser:
			name = "Your messages"
		case core.ContextPartKindNotice:
			name = "Notices"
		case core.ContextPartKindReasoning:
			name = "Reasoning"
		case core.ContextPartKindToolCall:
			name = "Tool call · " + name
		}
		if group == index && p.Tokens > 0 {
			out = append(out, requestPart{orDefault(name, breakdownNames[index]), p.Tokens})
		}
	}
	slices.SortStableFunc(out, func(a, b requestPart) int { return cmp.Compare(b.tokens, a.tokens) })
	return out
}

func (a *App) breakdown(cv *conversation, ctx ui.Reader[timeline.Context], rows *inspectionRows) {
	ui.Column().Children(func() {
		contextHead("Breakdown", func() {
			ui.Show(func() bool { return cv.state().Context().TotalTokens > 0 }, func() { a.label("Last request") })
		})
		ui.DynamicOn(cv.historyRevision, func(_ uint64) {
			c := ctx.Get()
			if c.TotalTokens == 0 {
				a.label("No request recorded")
				return
			}
			values := partTokens(c)
			for _, i := range heldParts(c) {
				label, tokens := breakdownNames[i], values[i]
				a.inspectionRow("breakdown-"+strconv.Itoa(i), label, rows.row(breakdownNames[i]), func() {
					a.mark(breakdownMarks[i], a.look.parts[i], contextMarkSize)
					inspectionName(label)
					a.cell(contextNumber(tokens), contextNumberWidth, a.look.text)
					a.cell(shareText(float64(tokens)/float64(c.TotalTokens)), contextShareWidth, a.look.text2)
				}, func() {
					for _, part := range partDetails(cv.history.parts, i) {
						ui.Row().Style(s.Height(cardRow), s.Gap(gapLoose)).Children(func() {
							inspectionName(part.name).Tooltip(part.name)
							ui.Box().Style(s.Width(contextDetailBar), s.Height(2*partsRound), s.Radius(partsRound), s.Background(a.look.fill2)).Children(func() {
								ui.Box().Style(s.Width(s.Percent(100*float32(part.tokens)/float32(tokens))), s.Height(s.Fill), s.Radius(partsRound), s.Background(a.look.parts[i]))
							})
							a.cell(contextNumber(part.tokens), contextNumberWidth, a.look.text2)
						})
					}
				})
			}
		})
	})
}
