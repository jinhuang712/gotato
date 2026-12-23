package testkit_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestFakeToolUsesAreIsolated(t *testing.T) {
	tool := testkit.NewFakeTool("fake", "result")
	use := models.ToolUse{Arguments: []byte(`{"x":1}`)}
	if _, err := tool.Execute(context.Background(), use, nil); err != nil {
		t.Fatal(err)
	}
	uses := tool.Uses()
	uses[0].Arguments[0] = 'X'

	again := tool.Uses()
	if string(again[0].Arguments) != `{"x":1}` {
		t.Fatalf("arguments mutation reached the recording: %s", again[0].Arguments)
	}
}

// The code under test may change a ToolUse after the call; the recording keeps
// what was sent.
func TestFakeToolKeepsTheUseAsItWasSent(t *testing.T) {
	tool := testkit.NewFakeTool("fake", "result")
	use := models.ToolUse{Arguments: []byte(`{"x":1}`)}
	if _, err := tool.Execute(context.Background(), use, nil); err != nil {
		t.Fatal(err)
	}
	use.Arguments[0] = 'X'
	if got := string(tool.Uses()[0].Arguments); got != `{"x":1}` {
		t.Fatalf("recorded %s", got)
	}
}
