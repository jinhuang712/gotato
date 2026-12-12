package window

import (
	"strings"
	"testing"
)

// A dropped queued message says why in the person's words, and never by the
// runtime's reason code.
func TestDroppedTextSpeaksPlainly(t *testing.T) {
	for _, why := range []string{"run_ended", "commit_failed", "draining", "writer_failed", "writer_gone", "queue_full", "too_large", "run_failed", "session_closed", "rewound", "forked", "withdrawn"} {
		got := droppedText(why)
		if strings.Contains(got, why) || strings.Contains(got, strings.ReplaceAll(why, "_", " ")) {
			t.Errorf("droppedText(%q) = %q, which shows the code", why, got)
		}
		if !strings.HasPrefix(got, "A queued message was not sent: ") || !strings.HasSuffix(got, ".") {
			t.Errorf("droppedText(%q) = %q, want a sentence with its reason", why, got)
		}
	}
	if got := droppedText("something_new"); got != "A queued message was not sent." {
		t.Errorf("an unknown reason gave %q, want the plain line", got)
	}
}
