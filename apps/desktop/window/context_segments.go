package window

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// segmentSpan is when the stretch a Segment closed began and ended, and nothing
// when the Record does not say.
func (p *contextPage) segmentSpan(from, to time.Time) string {
	if from.IsZero() || to.IsZero() {
		return ""
	}
	return p.a.now.minutes(timeRange{from, to})
}

// segmentTitle is the first line of a Recap that is no heading, as the person
// reads it.
func segmentTitle(recap string) string {
	title := ""
	eachText(recap, func(_ string, words blockWords) {
		if title == "" && !words.heading {
			title, _, _ = strings.Cut(strings.TrimSpace(words.text()), "\n")
		}
	})
	return cmp.Or(title, "Segment")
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
	headingRow("Segments", func() { segmentsHeld(used, budget) })
	for _, segment := range segments {
		p.segmentRow(segment)
	}
}

// noSegments says that nothing stands under the heading.
func noSegments() {
	label("No segments yet").Style(s.Margin(gapTight, 0))
}

// retainedTail builds the messages that the last compaction kept as they were.
func retainedTail(held *timeline.Contents) {
	if len(held.Segments) == 0 && held.Retained == 0 {
		noSegments()
		return
	}
	ui.Row().Style(s.Height(contextRowHeight), s.Gap(contextRowGap)).Children(func() {
		iconIn(iconNow, partSigns[partConversation].ink, contextMarkSize)
		inspectionName("Current")
		label(plural(held.Retained, "message") + " retained")
	})
}

func (p *contextPage) currentTail(held *timeline.Contents) {
	c := p.ctx.Get()
	if held.Checkpoint {
		retainedTail(held)
		return
	}
	if c.TotalTokens == 0 {
		if len(held.Segments) == 0 {
			noSegments()
		}
		return
	}
	open := p.rows.row("current")
	inspectionRow("context-current", "Current", open, func() {
		iconIn(iconNow, partSigns[partConversation].ink, contextMarkSize)
		inspectionName("Current")
		label("Uncompressed")
		cell(fineThousands(c.HistoryTokens+c.ToolResultsTokens+c.NoticeTokens), contextNumberWidth, colors.text2)
	}, func() {
		label("Last request")
		for _, idx := range heldParts(c) {
			if idx != partConversation && idx != partResults && idx != partNotices {
				continue
			}
			ui.Row().Children(func() {
				inspectionName(partSigns[idx].name)
				cell(fineThousands(partTokens(c)[idx]), contextNumberWidth, colors.text2)
			})
		}
	})
}

func (p *contextPage) segmentRow(seg timeline.Segment) {
	rows := p.rows
	number := "#" + strconv.Itoa(seg.Number)
	open := rows.row(number)
	inspectionRow("segment-"+number, "Segment "+number, open, func() {
		if len(seg.Merged) > 0 {
			iconIn(iconMerge, colors.text2, contextMarkSize)
		} else {
			iconIn(iconTodo, colors.muted, contextMarkSize)
		}
		label(number)
		title := segmentTitle(seg.Recap)
		inspectionName(title).Tooltip(title)
		if len(seg.Merged) > 0 {
			label(mergedLabel(seg.Merged))
		}
		if seg.Tokens > 0 {
			cell(fineThousands(seg.Tokens), contextNumberWidth, colors.text2)
		}
	}, func() {
		if span := p.segmentSpan(seg.From, seg.To); span != "" {
			label(span)
		}
		recapText(seg.Recap)
		for _, m := range seg.Merged {
			name := "Original #" + strconv.Itoa(m.Number)
			show := rows.row(number + name)
			foldButton("segment-"+number+"-"+name, name, show).Style(s.Height(controlHeight)).Children(func() {
				foldMark(show, iconSize)
				label("#" + strconv.Itoa(m.Number))
				inspectionName(segmentTitle(m.Recap))
				label(p.segmentSpan(m.From, m.To)).Style(s.MinWidth(0))
			})
			ui.Show(show.Get, func() { recapText(m.Recap) })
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
