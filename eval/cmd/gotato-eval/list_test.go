package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A count that takes the name of a reading of every trial is refused, since
// their values would be read as one.
func TestACountMayNotTakeTheNameOfAReading(t *testing.T) {
	root := t.TempDir()
	stubTask(t, root, "a")
	spec := `{"id":"a","limit_seconds":1,"prompts":["go"],"counts":[{"name":"requests","tool":"bash"}]}`
	if err := os.WriteFile(filepath.Join(root, "a", "task.json"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := callEval(t, "list", "--tasks", root); err == nil || !strings.Contains(err.Error(), "requests") {
		t.Errorf("a count named for a reading gave %v", err)
	}
}
