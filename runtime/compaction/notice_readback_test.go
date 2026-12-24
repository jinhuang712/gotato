package compaction_test

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// A service's long notice is folded like a person's message: the line that says
// so stands beside its text, a search names it as read_segment does, and the
// ref both give reads it whole.
func TestAFoldedNoticeIsReadBackByItsRef(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.user("r1", "watch the build", 1)
	notice := compaction.NewNotice(models.NoticeSourceService, "build", strings.Repeat("a line of the log\n", 500)+"the needle\n"+strings.Repeat("a line of the log\n", 40))
	notice.ID, notice.RunID = "n1", "r1"
	f.commit(notice, 2)
	f.reply("r1", "it broke", 3)
	f.user("r2", "thanks", 4)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 1})

	shown := dump(f.rec.Segments()[0].Messages)
	expectAll(t, "the Segment", shown, "<system:build>\na line of the log", "</system:build>\n<segment n=\"1\">\n", `read_result("msg:n1") returns it whole`)
	if strings.Contains(shown, "&lt;segment") {
		t.Errorf("the line that says what is folded reads as the notice's own words:\n%s", shown)
	}
	expectAll(t, "a search", f.readWith(`{"find":"needle"}`), "segment 1 [system:build] msg:n1: the needle")
	expectAll(t, "msg:n1", f.readRef("msg:n1"), "Message (system:build) msg:n1", "the needle")

	f.user("r3", "more", 5)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 1})
	if merge := mustMerge(t, f.rec, mergeConfig{BudgetTokens: 100}); !merge.Merged {
		t.Fatalf("nothing was merged: %+v", merge)
	}
	if merged := dump(f.rec.Segments()[0].Messages); strings.Contains(merged, "folded here") {
		t.Errorf("a merge leaves the notice out and keeps the line about it:\n%s", merged)
	}
}
