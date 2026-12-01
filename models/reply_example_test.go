package models_test

import (
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

// ExampleReplyBuilder reads one model call to its reply with nothing but models:
// the stream's text arrives as it is produced, and the reply comes out as one
// Message with its deltas merged.
func ExampleReplyBuilder() {
	stream := []models.ModelEvent{
		{Kind: models.ModelEventKindTextDelta, Text: "Hello, "},
		{Kind: models.ModelEventKindTextDelta, Text: "world."},
		{Kind: models.ModelEventKindDone, Usage: models.Usage{InputTokens: 3, OutputTokens: 2, TotalTokens: 5}},
	}
	reply := models.NewReplyBuilder(models.Message{}, 0)
	for _, event := range stream {
		if err := reply.Add(event); err != nil {
			fmt.Println(err)
			return
		}
		if event.Kind == models.ModelEventKindTextDelta {
			fmt.Printf("delta %q\n", event.Text)
		}
	}
	message := reply.Message()
	fmt.Println(reply.Done(), len(message.Parts), models.TextOf(message), message.StopReason, message.Usage.TotalTokens)
	// Output:
	// delta "Hello, "
	// delta "world."
	// true 1 Hello, world. end_turn 5
}
