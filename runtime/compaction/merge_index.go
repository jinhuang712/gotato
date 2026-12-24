package compaction

import (
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// topic is one row of the index a merge opens with: what the originals it
// covers, count of them in a row, were about.
type topic struct {
	count int
	text  string
}

// segmentIndex keeps the earlier topics, grouping adjacent rows only as
// needed. A group gives a cue from each end of the stretch.
func segmentIndex(segments []core.Segment, room int) []models.ContentPart {
	if room == 0 {
		return nil
	}
	numbers := numbersOf(segments)
	var topics []topic
	for _, s := range segments {
		if saved := savedTopics(s); len(saved) > 0 {
			topics = append(topics, saved...)
		} else {
			topics = append(topics, topic{count: len(unmerged(s)), text: segmentTopic(s)})
		}
	}
	// The whole index fits, or fewer and wider rows do, down to one or none.
	var rows []models.ContentPart
	for width := 1; ; width *= 2 {
		rows = renderTopics(rows[:0], numbers, topics, width)
		if partsBytes(rows) <= room {
			return rows
		}
		if len(rows) <= 1 {
			return nil
		}
	}
}

// renderTopics assigns each group the corresponding slice of original numbers.
func renderTopics(rows []models.ContentPart, numbers []int, topics []topic, width int) []models.ContentPart {
	for group := range slices.Chunk(topics, width) {
		count := 0
		for _, entry := range group {
			count += entry.count
		}
		rows = append(rows, topicRow(numbers[:count], group))
		numbers = numbers[count:]
	}
	return rows
}

// savedTopics reads the index of a merged Segment back from its opening
// Message, where buildMerged puts it. A merged Segment without one contributes a
// single cue for its whole range.
func savedTopics(s core.Segment) []topic {
	if len(s.Merged) == 0 || len(s.Messages) == 0 {
		return nil
	}
	var topics []topic
	remaining := len(s.Merged)
	for _, p := range s.Messages[0].Parts {
		span := p.Metadata[metaTopic]
		if span == "" || p.Metadata[core.MetaTag] != core.TagSegment {
			continue
		}
		row := readTopic(p.Text, span)
		if row.count < 1 || row.count > remaining {
			return nil
		}
		topics = append(topics, row)
		remaining -= row.count
	}
	// [DATA-LOSS] an incomplete index could shift a topic to another original.
	if remaining != 0 {
		return nil
	}
	return topics
}

const topicPrefix = "Topic: "

func readTopic(rendered, span string) topic {
	count, err := strconv.Atoi(span)
	_, body, ok := strings.Cut(rendered, "\n"+topicPrefix)
	if err != nil || !ok {
		return topic{}
	}
	line, _, _ := strings.Cut(body, "\n")
	return topic{count: count, text: line}
}

func topicRow(numbers []int, group []topic) models.ContentPart {
	const topicBytes = 48
	subject := group[0].text
	if len(group) > 1 {
		const sep = " … "
		const half = (topicBytes - len(sep)) / 2
		first, _, _ := strings.Cut(subject, sep)
		last := group[len(group)-1].text
		if _, end, ok := strings.Cut(last, sep); ok {
			last = end
		}
		subject = topicStart(first, half) + sep + topicStart(last, half)
	} else if len(subject) > topicBytes {
		subject = topicStart(subject, topicBytes-len("…")) + "…"
	}
	part := taggedPart(core.TagSegment, [][2]string{{"n", rangeLabel(numbers)}}, topicPrefix+subject)
	return withMeta(part, metaTopic, strconv.Itoa(len(numbers)))
}

// topicStart prefers a word boundary so a range such as 9–19 cannot look
// like 9–1. A subject with no spaces still fits at a rune boundary.
func topicStart(subject string, limit int) string {
	cut := text.Prefix(subject, limit)
	if len(cut) < len(subject) && subject[len(cut)] != ' ' {
		if space := strings.LastIndexByte(cut, ' '); space > 0 {
			cut = cut[:space]
		}
	}
	return strings.TrimSpace(cut)
}

// segmentTopic takes the first bullet of What happened, falling back to the
// user's words or tool names when no model supplied a subject.
func segmentTopic(s core.Segment) string {
	var cue string
	inSummary := false
	for line := range strings.SplitSeq(s.Recap, "\n") {
		if name, ok := recapHeading(line); ok {
			inSummary = name == headingHappened
		} else if inSummary && strings.TrimSpace(line) != "" {
			cue = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "-"))
			break
		}
	}
	if cue == "" {
		if users := userTexts(s); len(users) > 0 {
			cue = users[0]
		} else {
			cue = toolCounts(s.ToolCalls)
		}
	}
	if cue == "" {
		return "See original messages"
	}
	return topicText(cue)
}

func topicText(s string) string {
	// [SECURITY] a cut can turn a longer word into a reserved tag prefix.
	return strings.ReplaceAll(oneLine(s), "<", "&lt;")
}
