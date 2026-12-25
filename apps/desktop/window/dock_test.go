package window

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// lostFor are messages that were dropped for whys.
func lostFor(whys ...core.DropWhy) []timeline.Queued {
	lost := make([]timeline.Queued, len(whys))
	for i, why := range whys {
		lost[i].Why = why
	}
	return lost
}

// A dropped queued message says why in the person's words, and never by the
// runtime's reason code.
func TestDroppedTextSpeaksPlainly(t *testing.T) {
	for _, why := range []core.DropWhy{"run_ended", "commit_failed", "draining", "writer_failed", "writer_gone", "queue_full", "run_failed", "session_closed", "rewound", "forked"} {
		got, code := droppedText(lostFor(why)), string(why)
		if strings.Contains(got, code) || strings.Contains(got, strings.ReplaceAll(code, "_", " ")) {
			t.Errorf("droppedText(%q) = %q, which shows the code", why, got)
		}
		if !strings.HasPrefix(got, "A queued message was not sent: ") || !strings.HasSuffix(got, ".") {
			t.Errorf("droppedText(%q) = %q, want a sentence with its reason", why, got)
		}
	}
	for want, lost := range map[string][]timeline.Queued{
		"A queued message was not sent.":                              lostFor("something_new"),
		"3 queued messages were not sent: the task ended first.":      lostFor("run_ended", "run_ended", "run_ended"),
		"2 queued messages were not sent.":                            lostFor("run_ended", "queue_full"),
		"2 queued messages were not sent: the app was shutting down.": lostFor("draining", "draining"),
	} {
		if got := droppedText(lost); got != want {
			t.Errorf("%+v read %q, want %q", lost, got, want)
		}
	}
}

// Restore draft brings back every message that the end of a Run dropped, in
// the order they were sent and over what the person types.
func TestEveryDroppedMessageComesBack(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer, core.MessageSourceFollowUp, core.MessageSourceFollowUp)
	for _, id := range []models.MessageID{"q1", "q2", "q3"} {
		k.feed(core.MessageDropped{Header: k.head(), MessageID: id, Source: core.MessageSourceFollowUp, Why: "run_ended"})
	}
	k.rest()
	if !k.shows("3 queued messages were not sent: the task ended first.") {
		t.Fatalf("the window shows %q", k.tt.Texts())
	}
	k.tt.Type("more")
	k.clickNamed("Restore draft")
	k.rest()
	if got, want := k.app.draft.Peek(), "text of q1\n\ntext of q2\n\ntext of q3\n\nmore"; got != want {
		t.Errorf("the composer holds %q, want %q", got, want)
	}
	if k.shows("not sent") {
		t.Error("the line stays after the messages came back")
	}
}
