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
	breakdownNames = [partCount]string{"Instructions", "Tool definitions", "Segments", "Conversation", "Tool results", "Notices"}
	breakdownMarks = [partCount]*ui.SVG{
		iconToolRead,
		icon(`<path d="M13.2 6.7a3.9 3.9 0 0 1-4.8 2.2l-4.2 4.2a1.33 1.33 0 1 1-1.9-1.9L6.6 7A3.85 3.85 0 0 1 11 2l-2.4 2.4.4 2 2 .4 2.4-2.4a4 4 0 0 1-.2 2.3Z"/>`),
		menuLayers, iconChat, iconToolBash,
		icon(`<path d="M6.5 13.4a1.8 1.8 0 0 0 3 0M8 1v1m4.3 4.3a4.3 4.3 0 0 0-8.6 0c0 3.1-1.5 3.1-1.5 5h11.6c0-1.9-1.5-1.9-1.5-5Z"/>`),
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
			name := fmt.Sprintf("%s · %d tokens", breakdownNames[i], values[i])
			switch {
			case rows == nil:
				piece = ui.Box()
			case i == partNotices:
				piece = ui.Box().Tooltip(name)
			default:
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

// capacityLegend builds the line under the bar: the room that is left, and the
// name of each limit under its tick.
func (a *App) capacityLegend(n int, l contextLimits) {
	left := "Window size unavailable"
	if l.window > 0 {
		left = contextNumber(max(0, l.window-n)) + " available"
	}
	ticks, free := l.ticks(), textWidth(left, sizeCaption)+2*gapLoose
	row := ui.Row()
	size := row.Size()
	row.Children(func() {
		a.label(left).Style(s.Grow(1), s.MinWidth(0), s.TextColor(a.look.text2))
		for i, tick := range ticks {
			a.label(tick.name).Style(s.TextColor(a.look.text2), s.Position(s.Absolute), s.Top(0), s.Dynamic(func() s.Attr {
				return s.Left(tickSpots(ticks, free, size.Get().Width)[i])
			}))
		}
	})
}

// limitTick is a limit as the bar shows it: its name, how wide that is, and
// its share of the window.
type limitTick struct {
	name        string
	wide, share float32
}

func (l contextLimits) ticks() []limitTick {
	var out []limitTick
	for _, limit := range []struct {
		name   string
		tokens int
	}{{"Soft ", l.soft.tokens}, {"Hard ", l.hard.tokens}} {
		if limit.tokens <= 0 {
			continue
		}
		share := float32(1)
		if l.window > 0 {
			share = min(1, float32(limit.tokens)/float32(l.window))
		}
		name := limit.name + contextNumber(limit.tokens)
		out = append(out, limitTick{name, textWidth(name, sizeCaption), share})
	}
	return out
}

// tickSpots is where the names of the limits start: each centered under its
// tick, and moved as far as it takes to stand between from and width and to
// clear the others.
func tickSpots(ticks []limitTick, from, width float32) []float32 {
	out := make([]float32, len(ticks))
	end := width
	for i, tick := range slices.Backward(ticks) {
		out[i] = min(tick.share*width-tick.wide/2, end-tick.wide)
		end = out[i] - 2*gapLoose
	}
	for i, tick := range ticks {
		out[i] = max(out[i], from)
		from = out[i] + tick.wide + 2*gapLoose
	}
	return out
}

type requestPart struct {
	name   string
	tokens int
}

func partDetails(parts []core.ContextPart, index int) []requestPart {
	var out []requestPart
	for _, p := range parts {
		group, name := partConversation, p.Name
		switch p.Kind {
		case core.ContextPartKindInstruction:
			group = partInstructions
			if name == "" {
				name = "System instructions"
			}
		case core.ContextPartKindTools:
			group = partTools
		case core.ContextPartKindSegment:
			group = partSegments
			name = "Segment #" + strings.TrimPrefix(name, "#")
		case core.ContextPartKindToolResult:
			group = partResults
		case core.ContextPartKindReply:
			name = "Assistant replies"
		case core.ContextPartKindUser:
			name = "Your messages"
		case core.ContextPartKindNotice:
			continue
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
			for _, i := range heldParts(c) {
				a.breakdownRow(cv.history.parts, c, rows, i)
			}
		})
	})
}

func (a *App) breakdownRow(parts []core.ContextPart, c timeline.Context, rows *inspectionRows, i int) {
	label, tokens := breakdownNames[i], partTokens(c)[i]
	line := func() {
		a.mark(breakdownMarks[i], a.look.parts[i], contextMarkSize)
		inspectionName(label)
		a.cell(contextNumber(tokens), contextNumberWidth, a.look.text)
		a.cell(shareText(float64(tokens)/float64(c.TotalTokens)), contextShareWidth, a.look.text2)
	}
	// ContextBuilt records one estimate for all notices, with no subcategories.
	if i == partNotices {
		ui.Row().Style(s.Height(contextRowHeight), s.Gap(contextRowGap), s.Padding(0, iconSize+contextRowGap, 0, 0)).
			Tooltip(fmt.Sprintf("%s · %d tokens", label, tokens)).Children(line)
		return
	}
	a.inspectionRow("breakdown-"+strconv.Itoa(i), label, rows.row(label), line, func() {
		for _, part := range partDetails(parts, i) {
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
