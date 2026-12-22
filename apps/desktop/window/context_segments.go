package window

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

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

func (cv *conversation) historyRevision() uint64 {
	cv.state()
	return cv.history.revision
}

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

func segmentRange(from, to time.Time) string {
	if from.IsZero() || to.IsZero() {
		return ""
	}
	from, to = from.Local(), to.Local()
	if from.Truncate(time.Minute).Equal(to.Truncate(time.Minute)) {
		return from.Format("15:04")
	}
	if from.Year() == to.Year() && from.YearDay() == to.YearDay() {
		return from.Format("15:04") + "–" + to.Format("15:04")
	}
	return from.Format("Jan 2, 15:04") + " – " + to.Format("Jan 2, 15:04")
}

func segmentTitle(recap string) string {
	for line := range strings.Lines(recap) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return plainText(strings.TrimLeft(line, "- *"))
		}
	}
	return "Segment"
}

func (a *App) recapText(body string) {
	if body == "" {
		a.label("No recap recorded")
		return
	}
	ui.Text(plainText(body)).Selectable().Style(s.TextColor(a.look.text2), s.FontSize(sizeUI), s.LineHeight(lineHeight))
}

func (a *App) segmentPanel(cv *conversation, ctx ui.Reader[timeline.Context], rows *inspectionRows) {
	budget := a.followBudget(cv)
	ui.Column().Children(func() {
		ui.DynamicOn(cv.historyRevision, func(_ uint64) {
			a.activeSegments(&cv.history, budget, rows)
			a.currentTail(&cv.history, ctx.Get(), rows)
		})
	})
}

func (a *App) activeSegments(h *contextHistory, budget ui.Reader[int], rows *inspectionRows) {
	used := 0
	for _, id := range h.active {
		used += h.segments[id].Tokens
	}
	contextHead("Segments", func() { a.segmentsHeld(used, budget) })
	for _, id := range h.active {
		a.segmentRow(h, id, rows)
	}
}

// noSegments says that nothing stands under the heading.
func (a *App) noSegments(h *contextHistory) {
	if len(h.active) == 0 {
		a.label("No segments yet").Style(s.Margin(gapTight, 0))
	}
}

// retainedTail builds the messages that the last compaction kept as they were.
func (a *App) retainedTail(h *contextHistory) {
	if len(h.active) == 0 && h.retained == 0 {
		a.noSegments(h)
		return
	}
	ui.Row().Style(s.Height(contextRowHeight), s.Gap(contextRowGap)).Children(func() {
		a.mark(iconNow, a.look.parts[partConversation], contextMarkSize)
		inspectionName("Current")
		a.label(plural(h.retained, "message") + " retained")
	})
}

func (a *App) currentTail(h *contextHistory, c timeline.Context, rows *inspectionRows) {
	if h.checkpoint {
		a.retainedTail(h)
		return
	}

	if c.TotalTokens == 0 {
		a.noSegments(h)
		return
	}
	open := rows.row("current")
	a.inspectionRow("context-current", "Current", open, func() {
		a.mark(iconNow, a.look.parts[partConversation], contextMarkSize)
		inspectionName("Current")
		a.label("Uncompressed")
		a.cell(contextNumber(c.HistoryTokens+c.ToolResultsTokens+c.NoticeTokens), contextNumberWidth, a.look.text2)
	}, func() {
		a.label("Last request")
		for _, idx := range heldParts(c) {
			if idx != partConversation && idx != partResults && idx != partNotices {
				continue
			}
			ui.Row().Children(func() {
				inspectionName(breakdownNames[idx])
				a.cell(contextNumber(partTokens(c)[idx]), contextNumberWidth, a.look.text2)
			})
		}
	})
}

func (a *App) segmentRow(h *contextHistory, id int, rows *inspectionRows) {
	seg := h.segments[id]
	number := "#" + strconv.Itoa(id)
	open := rows.row(number)
	a.inspectionRow("segment-"+number, "Segment "+number, open, func() {
		if len(seg.Merged) > 0 {
			a.mark(contextMerge, a.look.text2, contextMarkSize)
		} else {
			a.mark(iconTodo, a.look.muted, contextMarkSize)
		}
		a.label(number)
		title := segmentTitle(seg.Recap)
		inspectionName(title).Tooltip(title)
		if len(seg.Merged) > 0 {
			a.label(mergedLabel(seg.Merged))
		}
		if seg.Tokens > 0 {
			a.cell(contextNumber(seg.Tokens), contextNumberWidth, a.look.text2)
		}
	}, func() {
		if span := segmentRange(seg.From, seg.To); span != "" {
			a.label(span)
		}
		a.recapText(seg.Recap)
		for _, m := range seg.Merged {
			original := h.segments[m.Number]
			name := "Original #" + strconv.Itoa(m.Number)
			show := rows.row(number + name)
			a.messageToggle("segment-"+number+"-"+name, name, show).Style(s.Height(controlHeight)).Children(func() {
				a.messageChevron(show)
				a.label("#" + strconv.Itoa(m.Number))
				inspectionName(segmentTitle(original.Recap))
				a.label(segmentRange(m.From, m.To)).Style(s.MinWidth(0))
			})
			ui.Show(show.Get, func() { a.recapText(original.Recap) })
		}
	})
}

func mergedLabel(merged []core.MergedSegment) string {
	n := len(merged)
	first, last := merged[0].Number, merged[n-1].Number
	if n > 1 && last-first+1 == n {
		return fmt.Sprintf("Merged #%d–%d", first, last)
	}
	return plural(n, "segment") + " merged"
}
