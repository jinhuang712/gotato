package window

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// A conversation is written as Markdown in order: the person's messages
// quoted, the replies as they are, a tool call as one line, and nothing of
// the reasoning or the notices.
func TestConversationMarkdown(t *testing.T) {
	items := []*timeline.Item{
		{Kind: timeline.ItemUser, Text: "Fix the tests.\n\nThen tell me."},
		{Kind: timeline.ItemThinking, Text: "hidden thoughts"},
		{Kind: timeline.ItemTool, Tool: &timeline.ToolCall{ToolID: contract.ToolRead, Summary: "a.go", State: timeline.ToolOK}},
		{Kind: timeline.ItemTool, Tool: &timeline.ToolCall{ToolID: contract.ToolBash, Summary: "echo `x`", State: timeline.ToolFailed}},
		{Kind: timeline.ItemTool, Tool: &timeline.ToolCall{ToolID: contract.ToolBash, Summary: "sleep 9", State: timeline.ToolFailed, Interrupted: true}},
		{Kind: timeline.ItemTool, Tool: &timeline.ToolCall{ToolID: contract.ToolRead, Summary: "b.go", State: timeline.ToolOK, Interrupted: true}},
		{Kind: timeline.ItemNotice, Text: "Back after a while"},
		{Kind: timeline.ItemReply, Text: "Done: **all green**.\n"},
	}
	want := "> Fix the tests.\n>\n> Then tell me.\n\n" +
		"Read `a.go`\n\n" +
		"Ran `` echo `x` ``, failed\n\n" +
		"Ran `sleep 9`, interrupted\n\n" +
		"Read `b.go`, result unavailable\n\n" +
		"Done: **all green**.\n"
	if got := conversationMarkdown(items); got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	if got := conversationMarkdown(nil); got != "" {
		t.Errorf("an empty conversation is %q", got)
	}
}

// The sample conversation reads as the person's message, the four tool
// lines and the reply.
func TestConversationMarkdownOfARun(t *testing.T) {
	_, cv := sampleConversation(t, nil)
	got := conversationMarkdown(cv.live.Peek().Items())
	for _, want := range []string{
		"> Split chat.go so the window only draws. Keep the tests green.\n\n",
		"Read `apps/desktop/window/chat.go`\n\n",
		"Edited `apps/desktop/window/chat.go`\n\n",
		"Ran `cd apps/desktop && go test",
		sampleReply,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the Markdown lacks %q:\n%s", want, got)
		}
	}
}

// Copy takes the marks of Markdown out of a reply.
func TestPlainText(t *testing.T) {
	md := "# Title\n\nSee **this** and [the docs](https://x.y) in `go.mod`.\n\n```go\nfunc f() {}\n```\n"
	want := "Title\n\nSee this and the docs in go.mod.\n\nfunc f() {}"
	if got := plainText(md); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
