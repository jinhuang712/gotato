package window

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

var (
	contextSoft  = icon(`<path d="M2 5h2m3 0h2m3 0h2M2 11h2m3 0h2m3 0h2M6 8h4"/>`)
	contextHard  = icon(`<path d="M2 5h12M2 11h12M6 8h4"/>`)
	contextClock = icon(`<path d="M2.5 6A5.8 5.8 0 1 1 3 11M2.2 2.8V6H5.5M8 4v4l2.5 1.5"/>`)
	contextMerge = icon(`<circle cx="4" cy="3.1" r="1.5"/><circle cx="4" cy="12.8" r="1.5"/><circle cx="12" cy="3.1" r="1.5"/><path d="M4 4.8v6.4M12 4.8C12 10 4 6.3 4 11"/>`)
)

func (p *contextPage) compactionPanel() {
	a, cv := p.a, p.cv
	open := p.rows.row("history")
	ui.Column().Children(func() {
		contextHead("Compaction", func() {
			ui.Show(func() bool { return cv.read.Get() && !p.busy() && cv.state().Context().TotalTokens > 0 }, func() {
				a.textButton("compact-context", "Compact now", iconCompaction, nil).Style(s.Margin(0, -padControl, 0, 0)).OnClick(func() { a.compact(cv) })
			})
		})
		a.lineBlock(ui.NewMemo(func() bannerLine { return bannerLine{cv.refusedCompaction.Get(), true} }))
		ui.DynamicOn(p.limits.Get, p.limitRows)
		// A compaction and going back both give the Context other contents.
		ui.DynamicOn(p.contents.Get, func(*timeline.Contents) {
			items := compactionItems(cv.live.Peek())
			if len(items) == 0 {
				return
			}
			a.inspectionRow("context-history", "History", open, func() {
				a.mark(contextClock, a.look.text2, contextMarkSize)
				inspectionName("History")
				a.label(plural(len(items), "event")).Style(s.TextColor(a.look.text2))
			}, func() {
				for _, it := range slices.Backward(items) {
					p.historyItem(it)
				}
			})
		})
	})
}

// limitRows builds the sizes past which the conversation is compacted. A model
// with no size of its own has the hard one alone.
func (p *contextPage) limitRows(l contextLimits) {
	if l.known {
		p.threshold(contextSoft, "Soft limit", "After a task", l.soft, "Off")
	}
	p.threshold(contextHard, "Hard limit", "Before a model call", l.hard, notKnown)
}

// threshold builds the row of a limit of n tokens, which none stands for while n
// is 0.
func (p *contextPage) threshold(mark *ui.SVG, title, when string, n int, none string) {
	a := p.a
	value := contextNumber(n)
	if n <= 0 {
		value, when = none, ""
	}
	ui.Row().Style(s.Height(contextRowHeight), s.Gap(contextRowGap), s.Padding(0, contextRowGap+iconSize, 0, 0)).Children(func() {
		a.mark(mark, a.look.text2, contextMarkSize)
		ui.Text(title).Style(s.FontSize(sizeUI), s.SingleLine(true), s.NoShrink(true))
		ui.Spacer()
		a.label(when).Style(s.MinWidth(0))
		a.cell(value, contextNumberWidth, a.look.text2)
	})
}

func compactionReason(why core.CompactionWhy) string {
	switch why {
	case core.CompactionWhyPastCeiling:
		return "Hard limit"
	case core.CompactionWhyPastSoftCeiling:
		return "Soft limit"
	case core.CompactionWhyPastBudget:
		return "Segment budget"
	case core.CompactionWhyOnDemand:
		return "Manual"
	case core.CompactionWhyBeforeCacheExpires:
		return "Cache expiry"
	case core.CompactionWhyBeforeUnload:
		return "Before unload"
	case core.CompactionWhyOverflow:
		return "Overflow"
	}
	return "Compaction"
}

func (p *contextPage) historyItem(it *timeline.Item) {
	a, rows := p.a, p.rows
	cp := it.Compaction
	counts := fmt.Sprintf("%s before, %s after", thousands(cp.TokensBefore), thousands(cp.TokensAfter))
	open := rows.row(it.ID)
	row := a.messageToggle(it.ID, counts, open).Style(s.Height(controlHeight), s.Padding(0, gapLoose/2)).Children(func() {
		if !cp.At.IsZero() {
			a.label(cp.At.Local().Format(minuteLayout))
		}
		inspectionName(compactionReason(it.Why))
		if cp.Segment > 0 {
			a.label("#" + strconv.Itoa(cp.Segment))
		}
		ui.Text(contextNumber(cp.TokensBefore)+" → "+contextNumber(cp.TokensAfter)).Style(s.FontSize(sizeCaption), s.FontFeatures("tnum"), s.TextColor(a.look.text2), s.SingleLine(true))
		a.messageChevron(open)
	})
	if rows.target == it.ID {
		rows.target = ""
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
	}
	ui.Show(open.Get, func() {
		if cp.ReplacedMessages > 0 {
			a.label(plural(cp.ReplacedMessages, "message"))
		}
		if cp.SuggestedBudgetTokens > 0 {
			a.label("Suggested budget · " + contextNumber(cp.SuggestedBudgetTokens))
		}
		p.recapText(it.Text)
	})
}

func (p *contextPage) recapText(body string) {
	a := p.a
	if body == "" {
		a.label("No recap recorded")
		return
	}
	ui.Text(plainText(body)).Selectable().Style(s.TextColor(a.look.text2), s.FontSize(sizeUI), s.LineHeight(lineHeight))
}

// compactionItems keeps the timeline IDs that link dividers to their rows.
func compactionItems(state *timeline.State) []*timeline.Item {
	var out []*timeline.Item
	for _, it := range state.Items() {
		if it.Kind == timeline.ItemCompaction && it.Compaction != nil {
			out = append(out, it)
		}
	}
	return out
}

// compact compacts the conversation's history now. A refusal shows over the
// composer, and in the compaction panel while the Context view covers that.
func (a *App) compact(cv *conversation) {
	if cv == nil {
		return
	}
	cv.clearRefusedCompaction()
	tell(a.daemon, func(daemon Backend, ctx context.Context) error {
		return daemon.Compact(ctx, cv.id)
	}, func(err error) {
		if err != nil {
			problem := problemOf("The conversation could not be compacted", err)
			cv.problem.Set(problem)
			cv.refusedCompaction.Set(problem)
			return
		}
		cv.clearRefusedCompaction()
	})
}

// clearRefusedCompaction takes the refusal of a compaction out of the Context
// view and from over the composer. Another problem stays over the composer.
func (cv *conversation) clearRefusedCompaction() {
	if cv.problem.Peek() == cv.refusedCompaction.Peek() {
		cv.problem.Set("")
	}
	cv.refusedCompaction.Set("")
}
