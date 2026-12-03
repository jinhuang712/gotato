package window

import (
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
	"github.com/jinhuang712/gotato/harness/contract"
)

// The card of changed files gives a file that only commands changed a word
// in place of line counts, and a deleted file says so.
func TestChangeFact(t *testing.T) {
	for _, c := range []struct {
		f    timeline.FileChange
		want string
	}{
		{timeline.FileChange{Added: 3, Removed: 1}, "+3 −1"},
		{timeline.FileChange{Added: 3, Created: true}, "+3 −0"},
		{timeline.FileChange{Created: true}, "new"},
		{timeline.FileChange{}, "changed"},
		{timeline.FileChange{Added: 3, Deleted: true}, "deleted"},
	} {
		if got := changeFact(c.f); got != c.want {
			t.Errorf("changeFact(%+v) = %q, want %q", c.f, got, c.want)
		}
	}
}

// A command's line counts the files it listed and those it only counted.
func TestChangedCount(t *testing.T) {
	meta := map[string]string{contract.MetaChanged: `[{"path":"/w/a"},{"path":"/w/b","created":true}]`, contract.MetaChangedMore: "5"}
	if got := changedCount(meta); got != 7 {
		t.Errorf("changedCount = %d, want 7", got)
	}
	if got := changedCount(map[string]string{contract.MetaExitCode: "0"}); got != 0 {
		t.Errorf("a command that changed nothing counts %d", got)
	}
}
