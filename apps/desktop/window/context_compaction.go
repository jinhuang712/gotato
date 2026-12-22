package window

import (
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

func (a *App) compactionPanel(cv *conversation, limits ui.Reader[contextLimits], rows *inspectionRows) {
	open := rows.row("history")
	ui.Column().Children(func() {
		contextHead("Compaction", func() {
			ui.Show(func() bool { return cv.read.Get() && !a.inspectionBusy(cv) && cv.state().Context().TotalTokens > 0 }, func() {
				a.textButton("compact-context", "Compact now", iconCompaction, nil).Style(s.Margin(0, -padControl, 0, 0)).OnClick(func() { a.compact(cv) })
			})
		})
		a.lineBlock(ui.NewMemo(func() bannerLine { return bannerLine{cv.refusedCompaction.Get(), true} }))
		ui.DynamicOn(limits.Get, func(l contextLimits) {
			a.limitRows(l)
		})
		ui.DynamicOn(cv.historyRevision, func(_ uint64) {
			items := compactionItems(cv.state())
			if len(items) == 0 {
				return
			}
			a.inspectionRow("context-history", "History", open, func() {
				a.mark(contextClock, a.look.text2, contextMarkSize)
				inspectionName("History")
				a.label(plural(len(items), "event")).Style(s.TextColor(a.look.text2))
			}, func() {
				for _, it := range slices.Backward(items) {
					a.historyItem(it, cv.history.reasons[it.Compaction], rows)
				}
			})
		})
	})
}

// limitRows builds the sizes past which the conversation is compacted. A model
// with no size of its own has the hard one alone.
func (a *App) limitRows(l contextLimits) {
	if l.soft.known || l.soft.tokens > 0 {
		a.threshold(contextSoft, "Soft limit", "After a task", l.soft)
	}
	a.threshold(contextHard, "Hard limit", "Before a model call", l.hard)
}

func (a *App) threshold(mark *ui.SVG, title, when string, limit contextThreshold) {
	n, known := limit.tokens, limit.known
	value := contextNumber(n)
	if n <= 0 {
		value = "—"
		if known {
			value = "Off"
		}
		when = ""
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

func (a *App) historyItem(it *timeline.Item, why core.CompactionWhy, rows *inspectionRows) {
	cp := it.Compaction
	counts := fmt.Sprintf("%s before, %s after", thousands(cp.TokensBefore), thousands(cp.TokensAfter))
	open := rows.row(it.ID)
	row := a.messageToggle(it.ID, counts, open).Style(s.Height(controlHeight), s.Padding(0, gapLoose/2)).Children(func() {
		if !cp.At.IsZero() {
			a.label(cp.At.Local().Format("15:04"))
		}
		inspectionName(compactionReason(why))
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
		a.recapText(it.Text)
	})
}

func (a *App) recapText(body string) {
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
	if a.cfg.Backend == nil || cv == nil {
		return
	}
	cv.clearRefusedCompaction()
	go func() {
		err := a.cfg.Backend.Compact(a.ctx, cv.id)
		a.cfg.Post(func() {
			if err != nil {
				problem := problemOf("The conversation could not be compacted", err)
				cv.problem.Set(problem)
				cv.refusedCompaction.Set(problem)
				return
			}
			cv.clearRefusedCompaction()
		})
	}()
}

// clearRefusedCompaction takes the refusal of a compaction out of the Context
// view and from over the composer. Another problem stays over the composer.
func (cv *conversation) clearRefusedCompaction() {
	if cv.problem.Peek() == cv.refusedCompaction.Peek() {
		cv.problem.Set("")
	}
	cv.refusedCompaction.Set("")
}
