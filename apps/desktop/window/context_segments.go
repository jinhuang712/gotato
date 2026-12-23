package window

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/harness/timeline"
)

func segmentRange(from, to time.Time) string {
	if from.IsZero() || to.IsZero() {
		return ""
	}
	from, to = from.Local(), to.Local()
	if from.Truncate(time.Minute).Equal(to.Truncate(time.Minute)) {
		return from.Format(minuteLayout)
	}
	if from.Year() == to.Year() && from.YearDay() == to.YearDay() {
		return from.Format(minuteLayout) + "–" + to.Format(minuteLayout)
	}
	return from.Format(dayMinuteLayout) + " – " + to.Format(dayMinuteLayout)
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

func (p *contextPage) segmentPanel() {
	budget := p.followBudget()
	ui.Column().Children(func() {
		ui.DynamicOn(p.contents.Get, func(held *timeline.Contents) {
			p.activeSegments(held.Segments, budget)
			p.currentTail(held)
		})
	})
}

func (p *contextPage) activeSegments(segments []timeline.Segment, budget ui.Reader[int]) {
	used := 0
	for _, segment := range segments {
		used += segment.Tokens
	}
	contextHead("Segments", func() { p.segmentsHeld(used, budget) })
	for _, segment := range segments {
		p.segmentRow(segment)
	}
}

// noSegments says that nothing stands under the heading.
func (p *contextPage) noSegments() {
	p.a.label("No segments yet").Style(s.Margin(gapTight, 0))
}

// retainedTail builds the messages that the last compaction kept as they were.
func (p *contextPage) retainedTail(held *timeline.Contents) {
	a := p.a
	if len(held.Segments) == 0 && held.Retained == 0 {
		p.noSegments()
		return
	}
	ui.Row().Style(s.Height(contextRowHeight), s.Gap(contextRowGap)).Children(func() {
		a.mark(iconNow, a.look.parts[partConversation], contextMarkSize)
		inspectionName("Current")
		a.label(plural(held.Retained, "message") + " retained")
	})
}

func (p *contextPage) currentTail(held *timeline.Contents) {
	a, c := p.a, p.ctx.Get()
	if held.Checkpoint {
		p.retainedTail(held)
		return
	}
	if c.TotalTokens == 0 {
		if len(held.Segments) == 0 {
			p.noSegments()
		}
		return
	}
	open := p.rows.row("current")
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

func (p *contextPage) segmentRow(seg timeline.Segment) {
	a, rows := p.a, p.rows
	number := "#" + strconv.Itoa(seg.Number)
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
		p.recapText(seg.Recap)
		for _, m := range seg.Merged {
			name := "Original #" + strconv.Itoa(m.Number)
			show := rows.row(number + name)
			a.messageToggle("segment-"+number+"-"+name, name, show).Style(s.Height(controlHeight)).Children(func() {
				a.messageChevron(show)
				a.label("#" + strconv.Itoa(m.Number))
				inspectionName(segmentTitle(m.Recap))
				a.label(segmentRange(m.From, m.To)).Style(s.MinWidth(0))
			})
			ui.Show(show.Get, func() { p.recapText(m.Recap) })
		}
	})
}

func mergedLabel(merged []timeline.MergedSegment) string {
	n := len(merged)
	first, last := merged[0].Number, merged[n-1].Number
	if n > 1 && last-first+1 == n {
		return fmt.Sprintf("Merged #%d–%d", first, last)
	}
	return plural(n, "segment") + " merged"
}
