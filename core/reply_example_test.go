package core_test

import (
	"fmt"

	"github.com/jinhuang712/gotato/core"
)

// ExampleReplyBuilder reads one model call to its reply with nothing but core:
// the stream's text arrives as it is produced, and the reply comes out as one
// Message with its deltas merged.
func ExampleReplyBuilder() {
	stream := []core.ModelEvent{
		{Kind: core.ModelEventKindTextDelta, Text: "Hello, "},
		{Kind: core.ModelEventKindTextDelta, Text: "world."},
		{Kind: core.ModelEventKindDone, Usage: core.Usage{InputTokens: 3, OutputTokens: 2, TotalTokens: 5}},
	}
	reply := core.NewReplyBuilder(core.Message{}, 0)
	for _, event := range stream {
		if err := reply.Add(event); err != nil {
			fmt.Println(err)
			return
		}
		if event.Kind == core.ModelEventKindTextDelta {
			fmt.Printf("delta %q\n", event.Text)
		}
	}
	message := reply.Message()
	fmt.Println(reply.Done(), len(message.Parts), core.TextOf(message), message.StopReason, message.Usage.TotalTokens)
	// Output:
	// delta "Hello, "
	// delta "world."
	// true 1 Hello, world. end_turn 5
}
