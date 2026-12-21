package window

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/timeline"
)

func TestSessionDiffCoordinates(t *testing.T) {
	got := sessionDiff([]timeline.FileEdit{
		{Kind: timeline.FileEditCreate, After: "a\n"},
		{Kind: timeline.FileEditRewrite, Before: "a\n", After: "b\n"},
		{Kind: timeline.FileEditReplace, Before: "b", After: "c", ReplaceAll: true},
		{Kind: timeline.FileEditAppend, After: "tail"},
		{Kind: timeline.FileEditUnknown},
	})
	want := []diffRow{
		{kind: diffGap, text: "1  ·  New file"},
		{kind: diffAdded, new: 1, text: "a"},
		{kind: diffGap, text: "2  ·  Compared with previous write"},
		{kind: diffRemoved, old: 1, text: "a"},
		{kind: diffAdded, new: 1, text: "b"},
		{kind: diffGap, text: "3  ·  Replace all · excerpt"},
		{kind: diffRemoved, text: "b"},
		{kind: diffAdded, text: "c"},
		{kind: diffGap, text: "4  ·  Appended text"},
		{kind: diffAdded, text: "tail"},
		{kind: diffGap, text: "5  ·  No recorded diff for this change"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("session changes: %+v", got)
	}
}
