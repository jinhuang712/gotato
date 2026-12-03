package record_test

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// pendingAfter is whether a Session whose last reply answered a request of
// prompt, which the provider counted input tokens, is past the ceiling once a
// message of tail bytes came after the reply.
func pendingAfter(t *testing.T, ceiling int, prompt string, input uint64, tail int) bool {
	t.Helper()
	rec := record.New(record.WithID("rate"))
	question := models.UserMessage(prompt)
	question.ID = "m1"
	reply := models.AssistantMessage("ok")
	reply.ID, reply.Usage = "m2", models.Usage{InputTokens: input}
	after := models.UserMessage(strings.Repeat("y", tail))
	after.ID = "m3"
	for _, message := range []models.Message{question, reply, after} {
		if err := rec.Append(message); err != nil {
			t.Fatal(err)
		}
	}
	_, due := record.AutoCompact(rec, record.Compactor{CeilingTokens: ceiling, SoftCeilingTokens: -1}).PendingFor(models.ModelRequest{})
	return due
}

// What came after the last reply counts at the rate the provider counted the
// request the reply answered: 400 tokens for its 800 bytes make the 4,000
// bytes after it 2,000 tokens, where 4 bytes a token would make them 1,000.
func TestWhatCameAfterTheLastReplyCountsAtTheProvidersRate(t *testing.T) {
	if !pendingAfter(t, 2000, strings.Repeat("x", 800), 400, 4000) {
		t.Fatal("400 + 2,000 tokens is not past a ceiling of 2,000")
	}
	if pendingAfter(t, 2500, strings.Repeat("x", 800), 400, 4000) {
		t.Fatal("400 + 2,000 tokens is past a ceiling of 2,500")
	}
}

// A provider counts tokens of its own beside a small request, so its rate runs
// high; what came after counts at most a token a byte.
func TestWhatCameAfterASmallRequestCountsAtMostATokenAByte(t *testing.T) {
	if pendingAfter(t, 6000, "hi", 1000, 4000) {
		t.Fatal("1,000 tokens for 2 bytes made the 4,000 bytes after them past a ceiling of 6,000")
	}
}
