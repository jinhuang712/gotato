package harness

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
)

// The letter of a closed Segment names what there is, and there is none when
// nothing changed.
func TestTheLetterOfAClosedSegmentNamesWhatWentOutOfSight(t *testing.T) {
	if letter, ok := postoffice.SegmentClosed("s1", 3, nil, nil, nil); ok {
		t.Errorf("a Segment with nothing to say got %+v", letter)
	}
	files := make([]string, 42)
	for i := range files {
		files[i] = "a.go"
	}
	letter, ok := postoffice.SegmentClosed("s1", 3, files, []string{"deploy"}, []contract.TaskInfo{{ID: "t1", Command: "npm run dev", Log: "/tmp/t1.log"}})
	if !ok || letter.Kind != postoffice.NoticeSegmentClosed || strings.Count(letter.Text, "a.go") != 40 {
		t.Fatalf("letter = %+v, %v", letter, ok)
	}
	for _, want := range []string{"Segment 3 closed.", " and 2 more.", "not shown any more: deploy.", "t1 (npm run dev), output in /tmp/t1.log."} {
		if !strings.Contains(letter.Text, want) {
			t.Errorf("the letter lacks %q: %s", want, letter.Text)
		}
	}
}

// A Segment that closes with no Run going waits for the next Run, once; a
// merged one has no letter.
func TestASegmentClosedBetweenRunsWaitsForTheNext(t *testing.T) {
	h := &Harness{}
	source := core.SegmentSource{FromNumber: 1, ToNumber: 9}
	h.noteClosed("s1", core.Segment{Number: 1, Source: source})
	h.noteClosed("s1", core.Segment{Number: 2, Source: source, Merged: []core.MergedSegment{{Number: 1}}})
	if kept := h.takeClosed("s1"); len(kept) != 1 || kept[0].Number != 1 {
		t.Fatalf("kept = %+v, want Segment 1", kept)
	}
	if again := h.takeClosed("s1"); len(again) != 0 {
		t.Fatalf("kept %+v after they were taken", again)
	}
}

func TestWithinIsRelativeInsideTheWorkspace(t *testing.T) {
	ws := filepath.FromSlash("/w")
	for path, want := range map[string]string{"/w/a/b.go": "a/b.go", "/other/c.go": "/other/c.go", "/w/..d": "..d"} {
		if got := within(ws, filepath.FromSlash(path)); got != filepath.FromSlash(want) {
			t.Errorf("within(%q) = %q, want %q", path, got, want)
		}
	}
	if got := within("", "/w/a"); got != "/w/a" {
		t.Errorf("with no Workspace = %q", got)
	}
}
