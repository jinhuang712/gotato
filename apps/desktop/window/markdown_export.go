package window

import (
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// conversationMarkdown writes a conversation as Markdown, in order: each
// message of the person as a block quote, each reply as its own Markdown,
// and each tool call as one line in the words the window uses. The
// model's reasoning, notices and the rules between Runs are left out.
func conversationMarkdown(items []*timeline.Item) string {
	var blocks []string
	for _, it := range items {
		if block := itemMarkdown(it); block != "" {
			blocks = append(blocks, block)
		}
	}
	if len(blocks) == 0 {
		return ""
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

// itemMarkdown is the Markdown of one item, or "" for one left out.
func itemMarkdown(it *timeline.Item) string {
	switch it.Kind {
	case timeline.ItemUser:
		return quoteMarkdown(contract.PlainMarks(it.Text, it.Files))
	case timeline.ItemReply:
		return strings.TrimSpace(it.Text)
	case timeline.ItemTool:
		return toolMarkdown(it.Tool)
	}
	return ""
}

// progressMarkdown copies the whole plan, including steps outside the
// card. A Markdown checkbox conveys completion alone.
func progressMarkdown(steps []contract.Step) string {
	lines := make([]string, len(steps))
	for i, step := range steps {
		mark, suffix := " ", ""
		switch step.State {
		case contract.StepDone:
			mark = "x"
		case contract.StepInProgress:
			suffix = " (in progress)"
		case contract.StepBlocked:
			suffix = " (blocked)"
		}
		label := strings.Join(strings.Fields(step.Label), " ")
		lines[i] = "- [" + mark + "] " + label + suffix
	}
	return strings.Join(lines, "\n")
}

// quoteMarkdown writes text as a Markdown block quote.
func quoteMarkdown(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight("> "+line, " ")
	}
	return strings.Join(lines, "\n")
}

// toolMarkdown is the one line of a tool call: its verb, its target in a
// code span, and how it ended when it did not go well or lost its result.
func toolMarkdown(t *timeline.ToolCall) string {
	line := toolVerb(t)
	if t.Summary != "" {
		line += " " + codeSpan(t.Summary)
	}
	if word := endWord(t); word != "" {
		line += ", " + word
	}
	return line
}

// endWord says how a tool call that did not go well ended, or that the result
// of one that did was lost.
func endWord(t *timeline.ToolCall) string {
	switch t.State {
	case timeline.ToolOK:
		if t.Interrupted {
			return "result unavailable"
		}
	case timeline.ToolFailed:
		if t.Interrupted {
			return "interrupted"
		}
		return "failed"
	case timeline.ToolBlocked:
		return "blocked"
	case timeline.ToolCanceled:
		return "stopped"
	}
	return ""
}

// codeSpan writes text as a Markdown code span, fenced by one more
// backtick than the longest run of them inside it.
func codeSpan(text string) string {
	longest, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			longest = max(longest, run)
			continue
		}
		run = 0
	}
	fence := strings.Repeat("`", longest+1)
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		text = " " + text + " "
	}
	return fence + text + fence
}
