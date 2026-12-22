package window

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

func (cv *conversation) historyRevision() uint64 {
	cv.state()
	return cv.history.revision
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
