package record_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// toolConversation builds: user, assistant(tool_call), tool_result, assistant,
// user, assistant — six Messages with a tool exchange in the middle.
func toolConversation() []models.Message {
	call := models.AssistantMessage("")
	call.ToolCalls = []models.ToolCall{{ID: "c1", ToolID: "t", Arguments: []byte(`{}`)}}
	call.StopReason = models.StopReasonToolCalls
	result := models.Message{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "r"}}}
	messages := []models.Message{
		models.UserMessage("u1"), call, result, models.AssistantMessage("a1"),
		models.UserMessage("u2"), models.AssistantMessage("a2"),
	}
	for i := range messages {
		messages[i].ID = models.MessageID("m" + string(rune('1'+i)))
	}
	return messages
}

func idMessage(id, role, text string) models.Message {
	message := models.UserMessage(text)
	if role == "assistant" {
		message = models.AssistantMessage(text)
	}
	message.ID = models.MessageID(id)
	return message
}

func rendered(number int, texts ...string) core.Segment {
	segment := core.Segment{Number: number, From: time.Date(2026, 10, 24, 9, 0, 0, 0, time.UTC), To: time.Date(2026, 10, 24, 10, 0, 0, 0, time.UTC)}
	for i, text := range texts {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		segment.Messages = append(segment.Messages, idMessage("seg"+string(rune('0'+number))+"-"+string(rune('a'+i)), role, text))
	}
	segment.Recap = "## What happened\n- " + texts[0]
	return segment
}

func segmentStores(t *testing.T) map[string]store.Records {
	t.Helper()
	files, err := store.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return map[string]store.Records{"memory": store.NewMemoryStore(), "file": files}
}

// throughJSON is rec written as a Document in JSON and read back.
func throughJSON(t *testing.T, rec *record.Record) *record.Record {
	t.Helper()
	data, err := json.Marshal(rec.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var doc record.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	back, err := record.FromDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	return back
}
